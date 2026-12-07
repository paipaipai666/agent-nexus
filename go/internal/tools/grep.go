package tools

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

func normalizeGlobPattern(pattern string) string {
	pattern = strings.TrimPrefix(pattern, "**/")
	pattern = strings.TrimSuffix(pattern, "/**")
	return pattern
}

func globToRegex(pattern string) *regexp.Regexp {
	var parts strings.Builder
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		switch ch {
		case '*':
			if i+1 < len(runes) && runes[i+1] == '*' {
				parts.WriteString(".*")
				i++
				if i+1 < len(runes) && runes[i+1] == '/' {
					i++
				}
			} else {
				parts.WriteString(".*")
			}
		case '?':
			parts.WriteString(".")
		case '[':
			j := i + 1
			if j < len(runes) && runes[j] == '!' {
				parts.WriteString("[^")
				j++
			} else {
				parts.WriteString("[")
			}
			for j < len(runes) && runes[j] != ']' {
				parts.WriteRune(runes[j])
				j++
			}
			if j < len(runes) {
				parts.WriteString("]")
				i = j
			} else {
				parts.WriteString(regexp.QuoteMeta(string(ch)))
			}
		default:
			parts.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	compiled, err := regexp.Compile("(?:.*/)?" + parts.String() + `\z`)
	if err != nil {
		return regexp.MustCompile(`(?s).*`)
	}
	return compiled
}

func (t *Toolkit) GrepSearch(params map[string]any) (any, error) {
	pattern, _ := params["pattern"].(string)
	path := "."
	if value, ok := params["path"].(string); ok && value != "" {
		path = value
	}
	if _, resolveErr := t.ResolvePath(path); resolveErr != nil {
		return nil, resolveErr
	}
	glob := "*"
	if value, ok := params["glob"].(string); ok && value != "" {
		glob = value
	}
	maxResults := intParam(params, "max_results", 10)
	if maxResults < 1 {
		maxResults = 1
	}
	if maxResults > 50 {
		maxResults = 50
	}
	literal := true
	if value, ok := params["literal"].(bool); ok {
		literal = value
	}
	if len([]rune(strings.TrimSpace(pattern))) < 2 {
		return "[grep_search] 搜索模式至少需要2个字符", nil
	}
	if _, err := exec.LookPath("rg"); err != nil {
		return t.pythonGrep(pattern, path, glob, maxResults, literal), nil
	}
	args := []string{
		"--no-heading", "--with-filename", "--line-number",
		"--max-count", strconv.Itoa(maxResults * 2), "--glob", glob,
	}
	if literal {
		args = append(args, "--fixed-strings")
	}
	args = append(args, "-e", pattern, path)
	command := exec.Command("rg", args...)
	command.Dir = t.Workspace
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	done := make(chan error, 1)
	go func() { done <- command.Run() }()
	select {
	case <-time.After(15 * time.Second):
		if command.Process != nil {
			_ = command.Process.Kill()
		}
		return t.pythonGrep(pattern, path, glob, maxResults, literal), nil
	case err := <-done:
		if err != nil {
			if _, ok := err.(*exec.ExitError); ok {
				return "[grep_search] 未找到匹配 '" + pattern + "' 的结果", nil
			}
			return t.pythonGrep(pattern, path, glob, maxResults, literal), nil
		}
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "[grep_search] 未找到匹配 '" + pattern + "' 的结果", nil
	}
	lines := strings.Split(text, "\n")
	output := []string{"grep 搜索结果 (模式: '" + pattern + "'):"}
	for _, line := range lines {
		if len(output)-1 >= maxResults {
			break
		}
		first := strings.Index(line, ":")
		if first == -1 {
			continue
		}
		second := strings.Index(line[first+1:], ":")
		if second == -1 {
			continue
		}
		second += first + 1
		fname := line[:first]
		lineno := line[first+1 : second]
		content := strings.TrimSpace(line[second+1:])
		output = append(output, "  "+fname+":"+lineno+"  "+content)
	}
	return strings.Join(output, "\n"), nil
}

func (t *Toolkit) pythonGrep(pattern, path, glob string, maxResults int, literal bool) string {
	root := path
	if !filepath.IsAbs(root) {
		root = filepath.Join(t.Workspace, root)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "[grep_search] 路径不存在: " + path
	}
	var matcher *regexp.Regexp
	if !literal {
		matcher, err = regexp.Compile(pattern)
		if err != nil {
			return "[grep_search] 无效的正则表达式: " + err.Error()
		}
	}
	output := []string{"grep 搜索结果 (模式: '" + pattern + "'):"}
	files := []string{}
	if info.IsDir() {
		_ = filepath.Walk(root, func(candidate string, fileInfo os.FileInfo, walkErr error) error {
			if walkErr != nil || fileInfo.IsDir() {
				return nil
			}
			files = append(files, candidate)
			return nil
		})
		sort.Strings(files)
	} else {
		files = append(files, root)
	}
	globRegex := globToRegex(normalizeGlobPattern(glob))
	for _, filePath := range files {
		rel := filePath
		if !info.IsDir() {
			rel = filepath.Base(filePath)
		} else if relative, relErr := filepath.Rel(root, filePath); relErr == nil {
			rel = filepath.ToSlash(relative)
		}
		if !globRegex.MatchString(rel) && !globRegex.MatchString(filepath.Base(filePath)) {
			continue
		}
		raw, readErr := os.ReadFile(filePath)
		if readErr != nil {
			continue
		}
		lines := strings.Split(strings.ToValidUTF8(string(raw), "\uFFFD"), "\n")
		for index, line := range lines {
			text := strings.TrimSuffix(line, "\r")
			matched := strings.Contains(text, pattern)
			if !literal {
				matched = matcher.MatchString(text)
			}
			if !matched {
				continue
			}
			output = append(output, "  "+rel+":"+strconv.Itoa(index+1)+"  "+strings.TrimSpace(text))
			if len(output)-1 >= maxResults {
				return strings.Join(output, "\n")
			}
		}
	}
	if len(output) == 1 {
		return "[grep_search] 未找到匹配 '" + pattern + "' 的结果"
	}
	return strings.Join(output, "\n")
}
