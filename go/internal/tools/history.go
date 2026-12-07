package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type historyRecord struct {
	Index   int    `json:"i"`
	Role    string `json:"role"`
	Content string `json:"content"`
	Session string `json:"session"`
}

func (t *Toolkit) HistorySearch(params map[string]any) (any, error) {
	query, _ := params["query"].(string)
	terms := []string{}
	for _, term := range strings.Fields(strings.ToLower(query)) {
		if term != "" {
			terms = append(terms, term)
		}
	}
	if len(terms) == 0 {
		return "[history_search] 请提供搜索关键词，如: history_search(query=\"错误码 F_IC\")", nil
	}
	maxResults := intParam(params, "max_results", 5)
	if maxResults < 1 {
		maxResults = 1
	}
	if maxResults > 20 {
		maxResults = 20
	}
	base := filepath.Dir(t.Config.ChromaPersistDir)
	historyDir := filepath.Join(base, "history")
	entries, err := os.ReadDir(historyDir)
	if err != nil {
		return "[history_search] 暂无归档历史（本会话还没有折叠过早期内容）", nil
	}
	records := []historyRecord{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		session := strings.TrimSuffix(entry.Name(), ".jsonl")
		raw, err := os.ReadFile(filepath.Join(historyDir, entry.Name()))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var record historyRecord
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				continue
			}
			record.Session = session
			records = append(records, record)
		}
	}
	if len(records) == 0 {
		return "[history_search] 暂无归档历史（本会话还没有折叠过早期内容）", nil
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Session != records[j].Session {
			return records[i].Session < records[j].Session
		}
		return records[i].Index < records[j].Index
	})
	type scored struct {
		hits int
		pos  int
	}
	matches := []scored{}
	for pos, record := range records {
		content := strings.ToLower(record.Content)
		hits := 0
		for _, term := range terms {
			if strings.Contains(content, term) {
				hits++
			}
		}
		if hits > 0 {
			matches = append(matches, scored{hits: hits, pos: pos})
		}
	}
	if len(matches) == 0 {
		return fmt.Sprintf("[history_search] 归档历史中未找到: %s", strings.Join(terms, " ")), nil
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].hits != matches[j].hits {
			return matches[i].hits > matches[j].hits
		}
		return matches[i].pos < matches[j].pos
	})
	picked := map[int]struct{}{}
	limit := maxResults
	if limit > len(matches) {
		limit = len(matches)
	}
	for _, match := range matches[:limit] {
		for _, pos := range []int{match.pos - 1, match.pos, match.pos + 1} {
			if pos >= 0 && pos < len(records) && records[pos].Session == records[match.pos].Session {
				picked[pos] = struct{}{}
			}
		}
	}
	positions := make([]int, 0, len(picked))
	for pos := range picked {
		positions = append(positions, pos)
	}
	sort.Ints(positions)
	lines := []string{}
	total := 0
	for _, pos := range positions {
		record := records[pos]
		line := fmt.Sprintf("[%s · 消息%d] %s: %s", record.Session, record.Index, record.Role, record.Content)
		if total+len([]rune(line)) > 2000 {
			lines = append(lines, "...[结果截断，可用更精确的关键词缩小范围]")
			break
		}
		lines = append(lines, line)
		total += len([]rune(line))
	}
	return strings.Join(lines, "\n"), nil
}
