package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

const portMaxImageBytes = 5 * 1024 * 1024

func portAttachment(path, mime string) map[string]any {
	return map[string]any{"path": path, "name": filepath.Base(path), "size": 1, "mime": mime}
}

func TestPortPrepareAttachmentsNormal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	images, paths, note, err := prepareAttachments([]map[string]any{portAttachment(path, "text/plain")}, false)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if len(images) != 0 {
		t.Fatalf("images = %+v, want none", images)
	}
	if len(paths) != 1 || paths[0] != path {
		t.Fatalf("paths = %+v", paths)
	}
	for _, fragment := range []string{"[附件]", path, "file_read"} {
		if !strings.Contains(note, fragment) {
			t.Fatalf("note %q missing %q", note, fragment)
		}
	}
}

func TestPortPrepareAttachmentsEmpty(t *testing.T) {
	images, paths, note, err := prepareAttachments(nil, false)
	if err != nil || images != nil || paths != nil || note != "" {
		t.Fatalf("empty attachments = %+v %+v %q %v", images, paths, note, err)
	}
}

func TestPortPrepareAttachmentsListsEveryMissingPath(t *testing.T) {
	dir := t.TempDir()
	missing1 := filepath.Join(dir, "gone1.txt")
	missing2 := filepath.Join(dir, "gone2.txt")
	_, _, _, err := prepareAttachments([]map[string]any{
		portAttachment(missing1, "text/plain"), portAttachment(missing2, "text/plain"),
	}, false)
	if err == nil {
		t.Fatal("missing attachments accepted")
	}
	for _, path := range []string{missing1, missing2} {
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q missing %q", err, path)
		}
	}
}

func TestPortPrepareAttachmentsCountLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ok.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	attachments := make([]map[string]any, 11)
	for index := range attachments {
		attachments[index] = portAttachment(path, "text/plain")
	}
	_, _, _, err := prepareAttachments(attachments, false)
	if err == nil || !strings.Contains(err.Error(), "最多 10 个") {
		t.Fatalf("error = %v, want count limit", err)
	}
}

func TestPortPrepareAttachmentsImageBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.png")
	exact := append([]byte{0x89, 'P', 'N', 'G'}, bytes.Repeat([]byte("0"), portMaxImageBytes-4)...)
	if err := os.WriteFile(path, exact, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := prepareAttachments([]map[string]any{portAttachment(path, "image/png")}, false); err != nil {
		t.Fatalf("exact 5MB image rejected: %v", err)
	}

	over := append([]byte{0x89, 'P', 'N', 'G'}, bytes.Repeat([]byte("0"), portMaxImageBytes)...)
	if err := os.WriteFile(path, over, 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := prepareAttachments([]map[string]any{portAttachment(path, "image/png")}, false)
	if err == nil || !strings.Contains(err.Error(), "超过 5MB") {
		t.Fatalf("error = %v, want oversize rejection", err)
	}
}

func TestPortPrepareAttachmentsDirectoryRejected(t *testing.T) {
	dir := t.TempDir()
	_, _, _, err := prepareAttachments([]map[string]any{portAttachment(dir, "text/plain")}, false)
	if err == nil || !strings.Contains(err.Error(), "附件不可用") {
		t.Fatalf("error = %v, want unavailable attachment", err)
	}
}

func TestPortPrepareAttachmentsVisionGating(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	payload := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte("0"), 32)...)
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	images, _, note, err := prepareAttachments([]map[string]any{portAttachment(path, "image/png")}, false)
	if err != nil {
		t.Fatalf("vision off: %v", err)
	}
	if len(images) != 0 {
		t.Fatalf("vision off images = %+v", images)
	}
	if !strings.Contains(note, "未启用视觉") {
		t.Fatalf("vision off note = %q", note)
	}

	images, _, note, err = prepareAttachments([]map[string]any{portAttachment(path, "image/png")}, true)
	if err != nil {
		t.Fatalf("vision on: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("vision on images = %+v", images)
	}
	dataURL, _ := images[0]["data_url"].(string)
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("data url = %q", dataURL)
	}
	if !strings.Contains(note, "已随本条消息") {
		t.Fatalf("vision on note = %q", note)
	}
}

func TestPortAttachmentRootsAllowlistExtendsFileRead(t *testing.T) {
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	workspace := t.TempDir()
	outside := t.TempDir()
	path := filepath.Join(outside, "outside_ws_note.txt")
	if err := os.WriteFile(path, []byte("attachment payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	toolkit := tools.NewToolkit(&config.Config{}, workspace)

	if _, err := toolkit.ResolvePath(path); err == nil || !strings.Contains(err.Error(), "路径越界") {
		t.Fatalf("outside path error = %v, want path escape", err)
	}

	toolkit.ExtraPaths = []string{path}
	resolved, err := toolkit.ResolvePath(path)
	if err != nil {
		t.Fatalf("registered attachment rejected: %v", err)
	}
	content, err := os.ReadFile(resolved)
	if err != nil || !strings.Contains(string(content), "attachment payload") {
		t.Fatalf("read registered attachment = %q, %v", content, err)
	}

	toolkit.ExtraPaths = nil
	if _, err := toolkit.ResolvePath(path); err == nil || !strings.Contains(err.Error(), "路径越界") {
		t.Fatalf("revoked path error = %v, want path escape", err)
	}
}
