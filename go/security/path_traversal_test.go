package security

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

func newToolkit(t *testing.T) (*tools.Toolkit, string) {
	t.Helper()
	workspace := t.TempDir()
	return &tools.Toolkit{Workspace: workspace, Config: &config.Config{}}, workspace
}

func requirePathEscape(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected path escape error, got nil")
	}
	var escape *tools.PathEscapeError
	if !errors.As(err, &escape) {
		t.Fatalf("expected *tools.PathEscapeError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "路径越界") {
		t.Fatalf("error does not report path escape: %v", err)
	}
}

func outsideRelativeEscape() string {
	return strings.Repeat(".."+string(os.PathSeparator), 40) + "agentnexus-outside-probe"
}

func outsideAbsolutePath(workspace, name string) string {
	root := filepath.VolumeName(workspace) + string(os.PathSeparator)
	return filepath.Join(root, "agentnexus-outside-probe", name)
}

func TestResolvePathNormalAndWorkspaceRoots(t *testing.T) {
	toolkit, workspace := newToolkit(t)

	resolved, err := toolkit.ResolvePath(".")
	if err != nil {
		t.Fatalf("resolve dot: %v", err)
	}
	expectedWorkspace := workspace
	if evaluated, err := filepath.EvalSymlinks(workspace); err == nil {
		expectedWorkspace = evaluated
	}
	if resolved != filepath.Clean(expectedWorkspace) {
		t.Fatalf("dot resolved to %q, want workspace %q", resolved, expectedWorkspace)
	}

	resolved, err = toolkit.ResolvePath("")
	if err != nil {
		t.Fatalf("resolve empty: %v", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		t.Fatalf("empty path should resolve to workspace dir: %v %v", resolved, err)
	}

	resolved, err = toolkit.ResolvePath(".")
	if err != nil || !strings.HasPrefix(resolved, filepath.Clean(expectedWorkspace)) {
		t.Fatalf("workspace root not allowed: %q %v", resolved, err)
	}
}

func TestResolvePathURLEncodedTraversalIsLiteral(t *testing.T) {
	toolkit, _ := newToolkit(t)

	resolved, err := toolkit.ResolvePath("%2e%2e%2fetc")
	if err != nil {
		t.Fatalf("encoded traversal should be a literal filename: %v", err)
	}
	if !strings.Contains(resolved, "%2e") {
		t.Fatalf("encoded component was decoded: %q", resolved)
	}
}

func TestResolvePathRejectsEscapes(t *testing.T) {
	toolkit, workspace := newToolkit(t)

	cases := map[string]string{
		"relative traversal": outsideRelativeEscape(),
		"nested traversal":   filepath.Join("a", "b", "c", outsideRelativeEscape(), "d"),
		"absolute outside":   outsideAbsolutePath(workspace, "secret.txt"),
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := toolkit.ResolvePath(path)
			requirePathEscape(t, err)
		})
	}
}

func TestResolvePathTripleDotStaysInsideWorkspace(t *testing.T) {
	toolkit, workspace := newToolkit(t)

	resolved, err := toolkit.ResolvePath("...")
	if err != nil {
		t.Fatalf("triple dot should not escape: %v", err)
	}
	cleanWorkspace := filepath.Clean(workspace)
	if evaluated, err := filepath.EvalSymlinks(workspace); err == nil {
		cleanWorkspace = filepath.Clean(evaluated)
	}
	if !strings.HasPrefix(filepath.Clean(resolved), cleanWorkspace) {
		t.Fatalf("triple dot escaped workspace: %q", resolved)
	}
}

func createSymlink(t *testing.T, target, link string) bool {
	t.Helper()
	if runtime.GOOS == "windows" && os.Getenv("AGENTNEXUS_TEST_SYMLINKS") != "1" {
		t.Log("symlink creation skipped on Windows without developer mode")
		return false
	}
	if err := os.Symlink(target, link); err != nil {
		t.Logf("symlink creation not supported on this system: %v", err)
		return false
	}
	return true
}

func TestSymlinkInsideWorkspaceIsAllowed(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	sub := filepath.Join(workspace, "subdir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sub, "target.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if !createSymlink(t, sub, filepath.Join(workspace, "good_link")) {
		t.Skip("symlink creation not supported on this system")
	}

	resolved, err := toolkit.ResolvePath("good_link/target.txt")
	if err != nil {
		t.Fatalf("inside symlink should resolve: %v", err)
	}
	if _, err := os.Stat(resolved); err != nil {
		t.Fatalf("resolved symlink target missing: %v", err)
	}
}

func TestSymlinkEscapeIsBlocked(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	outside := t.TempDir()
	if !createSymlink(t, outside, filepath.Join(workspace, "bad_link")) {
		t.Skip("symlink creation not supported on this system")
	}

	_, err := toolkit.ResolvePath("bad_link")
	requirePathEscape(t, err)
}

func TestSymlinkChainEscapeIsBlocked(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	outside := t.TempDir()
	mid := filepath.Join(workspace, "mid")
	chain := filepath.Join(workspace, "chain")
	if !createSymlink(t, outside, mid) {
		t.Skip("symlink creation not supported on this system")
	}
	if !createSymlink(t, mid, chain) {
		t.Skip("symlink chain creation not supported on this system")
	}

	_, err := toolkit.ResolvePath("chain")
	requirePathEscape(t, err)
}

func TestSymlinkedWorkspaceRootIsAllowed(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	link := filepath.Join(t.TempDir(), "workspace-link")
	if !createSymlink(t, workspace, link) {
		t.Skip("symlink creation not supported on this system")
	}
	if err := os.WriteFile(filepath.Join(workspace, "inside.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	toolkit.Workspace = link
	resolved, err := toolkit.ResolvePath("inside.txt")
	if err != nil {
		t.Fatalf("symlinked workspace root rejected: %v", err)
	}
	if data, err := os.ReadFile(resolved); err != nil || string(data) != "data" {
		t.Fatalf("resolved = %q err=%v", data, err)
	}
}
