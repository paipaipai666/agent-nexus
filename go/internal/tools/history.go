package tools

import (
	"fmt"
	"sort"
	"strings"
)

func (t *Toolkit) HistorySearch(params map[string]any) (any, error) {
	query, _ := params["query"].(string)
	terms := strings.Fields(strings.ToLower(truncateRunesTo(query, 256)))
	if len(terms) == 0 {
		return "[history_search] 请提供搜索关键词", nil
	}
	if t.Memory != nil && !t.Memory.CanRead() {
		return "[history_search] 当前会话已暂停记忆读取", nil
	}
	if t.VisibleHistory == nil {
		return "[history_search] 当前会话历史不可用", nil
	}
	records, err := t.VisibleHistory()
	if err != nil {
		return nil, err
	}
	type match struct{ hits, pos int }
	var matches []match
	for i := len(records) - 1; i >= 0; i-- {
		text := strings.ToLower(records[i]["content"].(string))
		hits := 0
		for _, term := range terms {
			if strings.Contains(text, term) {
				hits++
			}
		}
		if hits > 0 {
			matches = append(matches, match{hits, i})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].hits > matches[j].hits })
	out := []string{"[history_search] 仅检查当前会话最近 100 条可见消息的前 2000 字"}
	if len(matches) == 0 {
		return out[0] + "，未找到匹配", nil
	}
	budget := 1900
	for _, m := range matches[:min(len(matches), max(1, min(20, intParam(params, "max_results", 5))))] {
		record := records[m.pos]
		line := fmt.Sprintf("[消息%s] %s: %s", record["id"], record["role"], record["content"])
		out = append(out, truncateRunesTo(line, budget))
		budget -= len([]rune(line)) + 1
		if budget < 40 {
			break
		}
	}
	return strings.Join(out, "\n"), nil
}
