package prompts

import (
	"reflect"
	"strings"
	"testing"
)

func contentsOf(messages []map[string]any) []string {
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		content, _ := message["content"].(string)
		out = append(out, content)
	}
	return out
}

func containsContent(messages []map[string]any, needle string) bool {
	for _, content := range contentsOf(messages) {
		if strings.Contains(content, needle) {
			return true
		}
	}
	return false
}

func TestBuildSectionsDropsEmptyBlocks(t *testing.T) {
	got := BuildSections(Sections{Memory: "M", Conversation: ""})
	want := map[string]string{"memory": "M"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sections = %v, want %v", got, want)
	}
}

func TestAssembleMessagesBasicStructure(t *testing.T) {
	messages := AssembleMessages("You are a helpful assistant.", "search, calculator", nil, "What is 2+2?", "", true)
	if len(messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(messages))
	}
	if messages[0]["role"] != "system" || messages[0]["content"] != "You are a helpful assistant." {
		t.Fatalf("first message = %v", messages[0])
	}
	if messages[1]["role"] != "system" || !strings.Contains(messages[1]["content"].(string), "search, calculator") {
		t.Fatalf("tools message = %v", messages[1])
	}
	if messages[2]["role"] != "user" || !strings.Contains(messages[2]["content"].(string), "What is 2+2?") {
		t.Fatalf("user message = %v", messages[2])
	}
}

func TestAssembleMessagesStablePrefixForCaching(t *testing.T) {
	first := AssembleMessages("Fixed rules here", "tool_a", nil, "question 1", "", true)
	second := AssembleMessages("Fixed rules here", "tool_b", nil, "question 2", "", true)
	if !reflect.DeepEqual(first[0], second[0]) {
		t.Fatalf("first message differs: %v vs %v", first[0], second[0])
	}
}

func TestAssembleMessagesMemoryAndConversationContexts(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		value  string
		length int
	}{
		{"memory", "memory", "remember this fact", 4},
		{"conversation", "conversation", "recent chat history", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			messages := AssembleMessages("rules", "tools", map[string]string{tc.key: tc.value}, "q", "", true)
			if len(messages) != tc.length {
				t.Fatalf("messages = %d, want %d", len(messages), tc.length)
			}
			if messages[1]["content"] != tc.value {
				t.Fatalf("context message = %v, want %q", messages[1]["content"], tc.value)
			}
		})
	}
}

func TestAssembleMessagesSkipsEmptyContexts(t *testing.T) {
	messages := AssembleMessages("rules", "tools", map[string]string{"memory": "", "conversation": ""}, "q", "", true)
	if len(messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(messages))
	}
}

func TestAssembleMessagesCompiledProfileAndTodo(t *testing.T) {
	sections := BuildSections(Sections{
		ProfileFragments: "custom fragment",
		ProfileGuidance:  "workflow guide",
		Todo:             "- [ ] task 1\n- [ ] task 2",
	})
	messages := AssembleMessages("rules", "tools", sections, "q", "", true)
	for _, needle := range []string{"custom fragment", "workflow guide", "task 1"} {
		if !containsContent(messages, needle) {
			t.Fatalf("messages missing %q: %v", needle, contentsOf(messages))
		}
	}
}

func TestAssembleMessagesGroupOrder(t *testing.T) {
	sections := BuildSections(Sections{
		Memory:       "MEMORY",
		Conversation: "CONVERSATION",
		Skills:       "SKILLS",
		Project:      "PROJECT",
		Appendix:     "APPENDIX",
		Environment:  "ENV",
		Todo:         "TODO_V1",
	})
	messages := AssembleMessages("RULES", "TOOLS", sections, "Q", "", true)
	contents := contentsOf(messages)
	if len(contents) != 7 {
		t.Fatalf("messages = %d (%v), want 7", len(contents), contents)
	}
	if contents[0] != "RULES" || contents[1] != "MEMORY" || contents[2] != "CONVERSATION" {
		t.Fatalf("stable prefix = %v", contents[:3])
	}
	static := contents[3]
	if !strings.Contains(static, "SKILLS") || !strings.Contains(static, "PROJECT") || !strings.Contains(static, "APPENDIX") {
		t.Fatalf("static group = %q", static)
	}
	if strings.Index(static, "SKILLS") > strings.Index(static, "PROJECT") ||
		strings.Index(static, "PROJECT") > strings.Index(static, "APPENDIX") {
		t.Fatalf("static group order = %q", static)
	}
	if contents[4] != "== 可用工具 ==\nTOOLS" {
		t.Fatalf("tools group = %q", contents[4])
	}
	volatile := contents[5]
	if strings.Index(volatile, "ENV") > strings.Index(volatile, "TODO_V1") {
		t.Fatalf("volatile group order = %q", volatile)
	}
	if messages[len(messages)-1]["role"] != "user" {
		t.Fatalf("last role = %v, want user", messages[len(messages)-1]["role"])
	}
}

func TestAssembleMessagesUnchangedGroupsStayByteIdentical(t *testing.T) {
	sections := BuildSections(Sections{
		Memory:       "MEMORY",
		Conversation: "CONVERSATION",
		Skills:       "SKILLS",
		Project:      "PROJECT",
		Appendix:     "APPENDIX",
		Environment:  "ENV",
		Todo:         "TODO_V1",
	})
	first := AssembleMessages("RULES", "TOOLS", sections, "Q", "", true)
	next := map[string]string{}
	for key, value := range sections {
		next[key] = value
	}
	next["todo"] = "TODO_V2"
	second := AssembleMessages("RULES", "TOOLS", next, "Q", "", true)
	if len(first) != len(second) {
		t.Fatalf("message counts differ: %d vs %d", len(first), len(second))
	}
	changed := []int{}
	for index := range first {
		if !reflect.DeepEqual(first[index], second[index]) {
			changed = append(changed, index)
		}
	}
	if !reflect.DeepEqual(changed, []int{5}) {
		t.Fatalf("changed message indexes = %v, want [5]", changed)
	}
	if first[5]["content"] != "ENV\n\nTODO_V1" {
		t.Fatalf("first volatile = %q", first[5]["content"])
	}
	if second[5]["content"] != "ENV\n\nTODO_V2" {
		t.Fatalf("second volatile = %q", second[5]["content"])
	}
}

func TestAssembleMessagesCompactionIsolatesToChangedGroups(t *testing.T) {
	sections := BuildSections(Sections{
		Memory:       "MEMORY",
		Conversation: "CONVERSATION",
		Skills:       "SKILLS",
		Project:      "PROJECT",
		Appendix:     "APPENDIX",
		Environment:  "ENV",
		Todo:         "TODO_V1",
	})
	first := AssembleMessages("RULES", "TOOLS", sections, "Q", "", true)
	next := map[string]string{}
	for key, value := range sections {
		next[key] = value
	}
	next["memory"] = "MEMORY_AFTER_COMPACT"
	next["conversation"] = "CONVERSATION_AFTER_COMPACT"
	second := AssembleMessages("RULES", "TOOLS", next, "Q", "", true)
	for _, index := range []int{0, 3, 4} {
		if !reflect.DeepEqual(first[index], second[index]) {
			t.Fatalf("message %d changed: %v vs %v", index, first[index], second[index])
		}
	}
}

func TestAssembleMessagesUserFormat(t *testing.T) {
	messages := AssembleMessages("rules", "tools", nil, "What is the capital of France?", "", true)
	user := messages[len(messages)-1]
	if user["role"] != "user" {
		t.Fatalf("last role = %v, want user", user["role"])
	}
	content := user["content"].(string)
	if !strings.Contains(content, "== 当前任务 ==") || !strings.Contains(content, "What is the capital of France?") {
		t.Fatalf("user content = %q", content)
	}
}
