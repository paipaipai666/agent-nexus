package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/rag"
)

const (
	smallFileLines      = 200
	largeFileLines      = 1000
	largeFilePreview    = 20
	previewMaxLines     = 120
	previewMaxChars     = 8000
	inlinePatchMaxLines = 400
	inlinePatchMaxChars = 32000
	diffSourceMaxBytes  = 512 * 1024
	maxFileReadBytes    = 10 * 1024 * 1024
)

type Toolkit struct {
	Config         *config.Config
	Workspace      string
	NonInteractive bool
	Todo           *TodoList
	Memory         *memory.Manager
	RAG            *rag.Service
	ExtraPaths     []string
}

func NewToolkit(cfg *config.Config, workspace string) *Toolkit {
	return &Toolkit{Config: cfg, Workspace: workspace}
}

type PathEscapeError struct {
	Path     string
	Resolved string
	Roots    []string
	Symlink  bool
}

func (e *PathEscapeError) Error() string {
	note := ""
	if e.Symlink {
		note = " (符号链接)"
	}
	return fmt.Sprintf("路径越界: '%s'%s 解析为 '%s'，不在允许的目录范围内。 允许的根目录: %s",
		e.Path, note, e.Resolved, strings.Join(e.Roots, ", "))
}

func (t *Toolkit) allowedRoots() []string {
	roots := []string{t.Workspace}
	if home, err := config.HomeDir(); err == nil {
		roots = append(roots, home)
	}
	roots = append(roots, t.Config.AllowedPaths...)
	roots = append(roots, t.ExtraPaths...)
	seen := map[string]struct{}{}
	out := []string{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		absolute, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		absolute = resolveExistingPath(absolute)
		key := strings.ToLower(absolute)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, absolute)
	}
	return out
}

func (t *Toolkit) ResolvePath(path string) (string, error) {
	roots := t.allowedRoots()
	candidate := path
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(t.Workspace, path)
	}
	normalized, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil {
		return "", err
	}
	normalized = resolveExistingPath(normalized)
	if !withinAny(normalized, roots) {
		return "", &PathEscapeError{Path: path, Resolved: normalized, Roots: roots}
	}
	resolved, err := filepath.EvalSymlinks(normalized)
	if err != nil {
		resolved = normalized
	}
	if !withinAny(resolved, roots) {
		return "", &PathEscapeError{Path: path, Resolved: resolved, Roots: roots, Symlink: true}
	}
	return resolved, nil
}

func resolveExistingPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolveExistingPath(parent), filepath.Base(path))
}

func withinAny(path string, roots []string) bool {
	for _, root := range roots {
		if within(path, root) {
			return true
		}
	}
	return false
}

func within(path, root string) bool {
	comparePath := path
	compareRoot := root
	if runtime.GOOS == "windows" {
		comparePath = strings.ToLower(comparePath)
		compareRoot = strings.ToLower(compareRoot)
	}
	if comparePath == compareRoot {
		return true
	}
	return strings.HasPrefix(comparePath, strings.TrimRight(compareRoot, string(os.PathSeparator))+string(os.PathSeparator))
}

func (t *Toolkit) FileRead(params map[string]any) (any, error) {
	path, _ := params["path"].(string)
	offset := intParam(params, "offset", 0)
	limit, hasLimit := optionalInt(params, "limit")
	resolved, err := t.ResolvePath(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Sprintf("错误: 文件不存在: %s", path), nil
		}
		return fmt.Sprintf("错误: 无法读取文件: %v", err), nil
	}
	if info.IsDir() {
		return fmt.Sprintf("错误: 路径不是文件: %s", path), nil
	}
	if info.Size() > maxFileReadBytes {
		return fmt.Sprintf("错误: 文件过大 (%.1fMB)，超过 10MB 读取上限", float64(info.Size())/1024/1024), nil
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Sprintf("错误: 无法读取文件: %v", err), nil
	}
	text := normalizeNewlines(strings.ToValidUTF8(string(raw), "\uFFFD"))
	lines := splitLines(text)
	total := len(lines)
	version := fingerprintFile(resolved)
	fileSize := info.Size()
	header := fmt.Sprintf("[文件] %s (%d 行, 共 %s 字节, version=%s)", path, total, formatComma(fileSize), version)

	if offset > 0 || hasLimit {
		maxLines := largeFileLines
		if hasLimit {
			maxLines = limit
		}
		if maxLines <= 0 || maxLines > largeFileLines {
			maxLines = largeFileLines
		}
		end := offset + maxLines
		if end > total {
			end = total
		}
		if offset > total {
			offset = total
		}
		parts := []string{header}
		for index := offset; index < end; index++ {
			parts = append(parts, fmt.Sprintf("%6d | %s", index+1, trimRightSpace(lines[index])))
		}
		if end < total {
			parts = append(parts, fmt.Sprintf("... (省略 %d 行，可用 offset=%d 继续读取)", total-end, end))
		}
		return strings.Join(parts, "\n"), nil
	}

	if total <= smallFileLines {
		parts := []string{header}
		for index, line := range lines {
			parts = append(parts, fmt.Sprintf("%6d | %s", index+1, trimRightSpace(line)))
		}
		return strings.Join(parts, "\n"), nil
	}
	if total <= largeFileLines {
		parts := []string{header}
		for index := 0; index < smallFileLines; index++ {
			parts = append(parts, fmt.Sprintf("%6d | %s", index+1, trimRightSpace(lines[index])))
		}
		parts = append(parts, fmt.Sprintf("... (省略 %d 行，可用 offset=%d 继续读取)", total-smallFileLines, smallFileLines))
		return strings.Join(parts, "\n"), nil
	}
	parts := []string{header}
	parts = append(parts, "[提示] 文件较大，请指定 offset 和 limit 参数读取具体内容。")
	parts = append(parts, fmt.Sprintf("示例: file_read(\"%s\", offset=0, limit=200)", path))
	parts = append(parts, "")
	parts = append(parts, fmt.Sprintf("--- 前 %d 行预览 ---", largeFilePreview))
	for index := 0; index < largeFilePreview && index < total; index++ {
		parts = append(parts, fmt.Sprintf("%6d | %s", index+1, trimRightSpace(lines[index])))
	}
	return strings.Join(parts, "\n"), nil
}

func (t *Toolkit) FileList(params map[string]any) (any, error) {
	path := "."
	if value, ok := params["path"].(string); ok && value != "" {
		path = value
	}
	resolved, err := t.ResolvePath(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Sprintf("错误: 目录不存在: %s", path), nil
		}
		return fmt.Sprintf("错误: 目录不存在: %s", path), nil
	}
	if !info.IsDir() {
		return fmt.Sprintf("错误: 路径不是目录: %s", path), nil
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return fmt.Sprintf("错误: 无权限访问目录: %s", path), nil
	}
	type entryInfo struct {
		name  string
		isDir bool
	}
	items := make([]entryInfo, 0, len(entries))
	for _, entry := range entries {
		items = append(items, entryInfo{name: entry.Name(), isDir: entry.IsDir()})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].isDir != items[j].isDir {
			return items[i].isDir
		}
		return strings.ToLower(items[i].name) < strings.ToLower(items[j].name)
	})
	if pattern, ok := params["pattern"].(string); ok && pattern != "" {
		filtered := items[:0]
		for _, item := range items {
			if fnmatch(item.name, pattern) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	if len(items) == 0 {
		return fmt.Sprintf("[目录] %s: (空)", path), nil
	}
	parts := []string{fmt.Sprintf("[目录] %s (%d 项):", path, len(items))}
	for _, item := range items {
		full := filepath.Join(resolved, item.name)
		stat, statErr := os.Stat(full)
		size := int64(0)
		mtime := "?"
		if statErr == nil {
			size = stat.Size()
			mtime = stat.ModTime().Format("2006-01-02 15:04")
		}
		if item.isDir {
			parts = append(parts, fmt.Sprintf("  [DIR]  %s/", item.name))
		} else {
			parts = append(parts, fmt.Sprintf("  [FILE] %s  (%s, %s)", item.name, formatSize(size), mtime))
		}
	}
	return strings.Join(parts, "\n"), nil
}

func (t *Toolkit) FileWrite(params map[string]any) (any, error) {
	path, _ := params["path"].(string)
	content, _ := params["content"].(string)
	mode := "create"
	if value, ok := params["mode"].(string); ok && value != "" {
		mode = value
	}
	expectedVersion, hasExpected := params["expected_version"].(string)
	if mode != "create" && mode != "overwrite" && mode != "append" {
		return errorResult(path, mode, fmt.Sprintf("错误: 不支持的写入模式 '%s'，可选: create / overwrite / append", mode), "invalid_mode"), nil
	}
	resolved, err := t.ResolvePath(path)
	if err != nil {
		return nil, err
	}
	stat, statErr := os.Stat(resolved)
	exists := statErr == nil && stat.Mode().IsRegular()
	currentVersion := fingerprintFile(resolved)
	if hasExpected && expectedVersion != currentVersion {
		return errorResult(path, mode,
			fmt.Sprintf("错误: 文件版本冲突: %s。 期望版本=%s，当前版本=%s。 请先重新读取文件再决定是否覆盖。", path, expectedVersion, currentVersion),
			"version_conflict", map[string]any{"version_before": currentVersion}), nil
	}
	if mode == "create" && exists {
		return errorResult(path, mode, fmt.Sprintf("错误: 文件已存在: %s。使用 mode='overwrite' 覆盖，或 mode='append' 追加。", path), "file_exists"), nil
	}
	if mode == "append" && !exists {
		return errorResult(path, mode, fmt.Sprintf("错误: 文件不存在，无法追加: %s。使用 mode='create' 新建。", path), "file_missing"), nil
	}
	beforeBytes := int64(0)
	if exists {
		beforeBytes = stat.Size()
	}
	beforeText, beforeBinary := readTextIfPossible(resolved)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return errorResult(path, mode, fmt.Sprintf("错误: 无法创建父目录: %v", err), "mkdir_failed"), nil
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if mode == "append" {
		flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	}
	if runtime.GOOS == "windows" {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	}
	file, err := os.OpenFile(resolved, flags, 0o666)
	if err == nil {
		_, err = file.WriteString(content)
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return errorResult(path, mode, fmt.Sprintf("错误: 写入失败: %v", err), "write_failed"), nil
	}
	afterStat, err := os.Stat(resolved)
	if err != nil {
		return errorResult(path, mode, fmt.Sprintf("错误: 写入失败: %v", err), "write_failed"), nil
	}
	afterBytes := afterStat.Size()
	newVersion := fingerprintFile(resolved)
	afterText, afterBinary := readTextIfPossible(resolved)
	isBinary := beforeBinary || afterBinary

	changeType := "modified"
	if mode == "create" && !exists {
		changeType = "added"
	} else if mode == "append" {
		changeType = "appended"
	}
	notes := []string{}
	var patch any = nil
	var patchRef any = nil
	var stats map[string]any
	var preview map[string]any
	if isBinary {
		stats = map[string]any{"added_lines": 0, "removed_lines": 0, "hunks": 0, "before_bytes": beforeBytes, "after_bytes": afterBytes}
		preview = map[string]any{"format": "summary", "text": fmt.Sprintf("Binary file changed: %s (%d -> %d bytes)", path, beforeBytes, afterBytes), "truncated": false}
		notes = append(notes, "Binary file diff preview is not available.")
	} else if maxInt64(beforeBytes, afterBytes) > diffSourceMaxBytes {
		stats = map[string]any{"added_lines": 0, "removed_lines": 0, "hunks": 0, "before_bytes": beforeBytes, "after_bytes": afterBytes}
		preview = map[string]any{"format": "summary", "text": fmt.Sprintf("Diff preview omitted for large file: %s (%d -> %d bytes)", path, beforeBytes, afterBytes), "truncated": false}
		notes = append(notes, "Full diff omitted because file exceeds preview source size threshold.")
	} else {
		diffText := unifiedDiff(path, beforeText, afterText)
		added, removed, hunks := countDiffStats(diffText)
		stats = map[string]any{"added_lines": added, "removed_lines": removed, "hunks": hunks, "before_bytes": beforeBytes, "after_bytes": afterBytes}
		preview = truncateDiffPreview(diffText)
		if len(diffText) <= inlinePatchMaxChars && len(splitLines(diffText)) <= inlinePatchMaxLines {
			patch = diffText
		} else {
			ref, err := t.writePatchArtifact(diffText)
			if err != nil {
				return errorResult(path, mode, fmt.Sprintf("错误: 写入失败: %v", err), "write_failed"), nil
			}
			patchRef = ref
			notes = append(notes, "Full diff stored externally; use patch_ref to inspect complete patch.")
		}
	}
	action := map[string]string{"create": "已创建", "overwrite": "已覆盖", "append": "已追加"}[mode]
	message := fmt.Sprintf("[file_write] %s %s (+%d/-%d, version=%s)", action, path, stats["added_lines"], stats["removed_lines"], newVersion)
	return map[string]any{
		"status": "ok", "message": message, "path": path, "mode": mode,
		"change_type": changeType, "changed": true,
		"version_before": currentVersion, "version_after": newVersion,
		"stats": stats, "preview": preview, "patch": patch, "patch_ref": patchRef,
		"is_binary": isBinary, "notes": notes,
	}, nil
}

func errorResult(path, mode, message, code string, extra ...map[string]any) map[string]any {
	result := map[string]any{
		"status": "error", "message": message, "path": path, "mode": mode,
		"changed": false, "error_code": code,
	}
	for _, item := range extra {
		for key, value := range item {
			result[key] = value
		}
	}
	return result
}

func readTextIfPossible(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	if !utf8.Valid(raw) {
		return "", true
	}
	return normalizeNewlines(string(raw)), false
}

func fingerprintFile(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "missing"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func unifiedDiff(path, before, after string) string {
	diff, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        splitKeepEnds(before),
		B:        splitKeepEnds(after),
		FromFile: "a/" + path,
		ToFile:   "b/" + path,
		Context:  3,
	})
	if err != nil {
		return ""
	}
	return diff
}

func countDiffStats(diffText string) (int, int, int) {
	added := 0
	removed := 0
	hunks := 0
	for _, line := range strings.Split(diffText, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			hunks++
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			added++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			removed++
		}
	}
	return added, removed, hunks
}

func truncateDiffPreview(diffText string) map[string]any {
	lines := strings.Split(diffText, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	outLines := []string{}
	chars := 0
	shownHunks := 0
	totalHunks := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			totalHunks++
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			shownHunks++
		}
		nextLength := chars + len([]rune(line)) + 1
		if len(outLines) >= previewMaxLines || nextLength > previewMaxChars {
			break
		}
		outLines = append(outLines, line)
		chars = nextLength
	}
	truncated := len(outLines) < len(lines)
	text := strings.Join(outLines, "\n")
	if truncated {
		remaining := totalHunks - shownHunks
		suffix := "\n... [diff truncated"
		if remaining > 0 {
			suffix += fmt.Sprintf(", remaining hunks=%d", remaining)
		}
		suffix += "]"
		text += suffix
	}
	return map[string]any{
		"format": "unified_diff", "text": text, "truncated": truncated,
		"max_lines": previewMaxLines, "max_chars": previewMaxChars,
		"shown_hunks": shownHunks, "total_hunks": totalHunks,
	}
}

func (t *Toolkit) writePatchArtifact(diffText string) (string, error) {
	dir := filepath.Join(t.Workspace, ".agentnexus", "tool_results")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("patch_%d.diff", time.Now().UnixMilli()))
	if err := os.WriteFile(path, []byte(diffText), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func normalizeNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func splitLines(text string) []string {
	if text == "" {
		return []string{}
	}
	parts := strings.SplitAfter(text, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func splitKeepEnds(text string) []string {
	if text == "" {
		return nil
	}
	return splitLines(text)
}

func trimRightSpace(text string) string {
	return strings.TrimRightFunc(text, unicode.IsSpace)
}

func formatComma(value int64) string {
	raw := strconv.FormatInt(value, 10)
	if len(raw) <= 3 {
		return raw
	}
	var out strings.Builder
	start := len(raw) % 3
	if start > 0 {
		out.WriteString(raw[:start])
	}
	for index := start; index < len(raw); index += 3 {
		if out.Len() > 0 {
			out.WriteString(",")
		}
		out.WriteString(raw[index : index+3])
	}
	return out.String()
}

func formatSize(size int64) string {
	if size >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(size)/1024/1024)
	}
	if size >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	return fmt.Sprintf("%d B", size)
}

func fnmatch(name, pattern string) bool {
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
		pattern = strings.ToLower(pattern)
	}
	pattern = strings.ReplaceAll(pattern, "[!", "[^")
	matched, err := filepath.Match(pattern, name)
	if err != nil {
		return false
	}
	return matched
}

func intParam(params map[string]any, name string, fallback int) int {
	if value, ok := optionalInt(params, name); ok {
		return value
	}
	return fallback
}

func optionalInt(params map[string]any, name string) (int, bool) {
	value, exists := params[name]
	if !exists {
		return 0, false
	}
	switch v := value.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	default:
		return 0, false
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
