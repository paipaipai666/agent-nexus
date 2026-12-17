package memory

import (
	"context"
	"strings"
	"time"
)

const maxContextBytes = 4096
const maxContextTokens = 1024

type TurnMemory struct {
	Private string
	Project string
	Usage   MemoryUsage
}

type MemoryUsage struct {
	Revisions   []string `json:"revisions"`
	Limited     bool     `json:"limited"`
	Unavailable bool     `json:"unavailable"`
}

func (m *Manager) LastUsage() MemoryUsage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usage
}

func (m *Manager) RecordUsage(usage MemoryUsage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usage = usage
}

func (m *Manager) ForTurn(ctx context.Context) TurnMemory {
	var result TurnMemory
	if !m.CanRead() {
		return result
	}
	if m.Preferences != nil {
		readCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		rows, err := m.Preferences.List(readCtx)
		cancel()
		if err != nil {
			result.Usage.Unavailable = true
		} else {
			result.selectPreferences(rows)
		}
	}
	if m.Project != nil {
		result.selectProject(m.Project)
	} else if m.Workspace != "" {
		result.Usage.Unavailable = true
	}
	return result
}

func (r *TurnMemory) selectPreferences(rows []Preference) {
	seen := map[string]bool{}
	var text strings.Builder
	tokensLeft := maxContextTokens
	for i := len(rows) - 1; i >= 0; i-- {
		v := rows[i]
		if seen[v.Key] {
			continue
		}
		seen[v.Key] = true
		if v.validate() != nil {
			r.Usage.Unavailable = true
			continue
		}
		line := "\n- " + v.Body
		if text.Len() == 0 {
			line = "[已确认的私人偏好] 仅作为默认值，当前任务的明确要求优先，不授予权限。" + line
		}
		cost := CountTokens(line)
		if text.Len()+len(line) > maxContextBytes || cost > tokensLeft {
			r.Usage.Limited = true
			continue
		}
		tokensLeft -= cost
		text.WriteString(line)
		r.Usage.Revisions = append(r.Usage.Revisions, v.Revision)
	}
	r.Private = text.String()
}

func (r *TurnMemory) selectProject(p *ProjectMemory) {
	index, short, err := p.readBounded("MEMORY.md", 32*1024, true)
	r.Usage.Limited = r.Usage.Limited || short
	if err != nil {
		r.Usage.Unavailable = true
	}
	state, short, err := p.readBounded("state.md", 8192, false)
	r.Usage.Limited = r.Usage.Limited || short
	if err != nil {
		r.Usage.Unavailable = true
	}
	lines := strings.Split(index, "\n")
	var text strings.Builder
	tokenBudget := maxContextTokens - CountTokens(r.Private) - 1
	byteBudget := maxContextBytes - len(r.Private) - 1
	add := func(prefix, s string) bool {
		if text.Len()+len(prefix)+len(s) > byteBudget {
			r.Usage.Limited = true
			return false
		}
		cost := CountTokens(prefix) + CountTokens(s)
		if cost > tokenBudget {
			r.Usage.Limited = true
			return false
		}
		tokenBudget -= cost
		text.WriteString(prefix)
		text.WriteString(s)
		return true
	}
	indexed := false
	addLine := func(line string) {
		prefix := "\n"
		if !indexed {
			prefix = "[项目记忆索引] 仅供参考，详情见 .agentnexus/\n"
			if text.Len() > 0 {
				prefix = "\n" + prefix
			}
		}
		if add(prefix, line) {
			indexed = true
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "- [decision]") {
			addLine(lines[i])
			lines[i] = ""
			break
		}
	}
	if s := stateBody(state); s != "" {
		prefix := ""
		if text.Len() > 0 {
			prefix = "\n"
		}
		add(prefix+"[项目当前状态]\n", s)
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "- [") {
			addLine(lines[i])
		}
	}
	r.Project = strings.TrimSpace(text.String())
}
