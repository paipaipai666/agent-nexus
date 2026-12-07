package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentnexus/internal/config"
)

// Ports tests/unit/test_memory_manager_concurrency.py,
// test_memory_manager_paths.py and test_background_memory_conclusion.py.

func TestMultipleManagersConcurrentAppendAndSavePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	const managers, appends, saves = 4, 50, 10
	instances := make([]*Manager, managers)
	for index := range managers {
		instances[index] = NewManager(&settings, "conc_s"+itoa(index), "", NewShortTerm(50, 0, ""), longTerm, nil)
	}
	errs := make(chan error, managers)
	var group sync.WaitGroup
	for index := range managers {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			for step := range appends {
				instances[index].Append("user", fmt.Sprintf("s%d 消息 %d", index, step), nil)
			}
			for step := range saves {
				if _, err := longTerm.SaveText(fmt.Sprintf("conc_s%d", index),
					fmt.Sprintf("s%d 的长期事实 %d", index, step), "fact", 0.8, nil); err != nil {
					errs <- err
					return
				}
			}
		}(index)
	}
	group.Wait()
	select {
	case err := <-errs:
		t.Fatalf("concurrent write: %v", err)
	default:
	}
	for index, manager := range instances {
		entries := manager.ShortTerm.All()
		matched := 0
		for _, entry := range entries {
			if strings.HasPrefix(entry.Content, fmt.Sprintf("s%d 消息", index)) {
				matched++
			} else if strings.Contains(entry.Content, "消息") {
				t.Fatalf("manager %d contains foreign message %q", index, entry.Content)
			}
		}
		if matched != appends {
			t.Fatalf("manager %d matched %d", index, matched)
		}
	}
	stats := longTerm.Stats()
	if stats["total"].(int) != managers*saves {
		t.Fatalf("rows %+v", stats)
	}
}

func TestConcurrentSearchDuringWritesPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	managers := []*Manager{
		NewManager(&settings, "rw_s0", "", NewShortTerm(50, 0, ""), longTerm, nil),
		NewManager(&settings, "rw_s1", "", NewShortTerm(50, 0, ""), longTerm, nil),
	}
	stop := make(chan struct{})
	errs := make(chan error, 4)
	var writers sync.WaitGroup
	for index, manager := range managers {
		writers.Add(1)
		go func(index int, manager *Manager) {
			defer writers.Done()
			for step := range 30 {
				if _, err := longTerm.SaveText("rw_s"+itoa(index),
					fmt.Sprintf("rw_s%d 事实 %d", index, step), "fact", 0.6, nil); err != nil {
					errs <- err
					return
				}
			}
		}(index, manager)
	}
	var readers sync.WaitGroup
	for range 2 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				rows, err := longTerm.ListRecent(10)
				if err != nil {
					errs <- err
					return
				}
				for _, row := range rows {
					if text, _ := row["content"].(string); text == "" {
						errs <- os.ErrInvalid
						return
					}
				}
			}
		}()
	}
	writers.Wait()
	close(stop)
	readers.Wait()
	select {
	case err := <-errs:
		t.Fatalf("concurrent read/write: %v", err)
	default:
	}
	if total := longTerm.Stats()["total"].(int); total != 60 {
		t.Fatalf("rows %d", total)
	}
}

func TestManagerConstructionPathsPort(t *testing.T) {
	settings := config.Default()
	workspace := t.TempDir()
	manager := NewManager(&settings, "s1", workspace, NewShortTerm(50, 0, ""), nil, nil)
	if manager.Project == nil {
		t.Fatalf("project memory not created for workspace")
	}
	if _, err := manager.Project.AddEntry("memo", "用 pnpm 而不是 npm", ""); err != nil {
		t.Fatalf("add entry: %v", err)
	}
	context := manager.InitSession("怎么构建")
	if !strings.Contains(context, "[项目记忆索引]") || !strings.Contains(context, "pnpm") {
		t.Fatalf("project context %q", context)
	}

	withoutWorkspace := NewManager(&settings, "s2", "", NewShortTerm(50, 0, ""), nil, nil)
	if withoutWorkspace.Project != nil {
		t.Fatalf("unexpected project for empty workspace")
	}
	if context := withoutWorkspace.InitSession("问题"); context != "" {
		t.Fatalf("context without project/ltm %q", context)
	}
}

func TestManagerEstimateAndSnapshotPort(t *testing.T) {
	settings := config.Default()
	manager := NewManager(&settings, "s1", "", NewShortTerm(50, 0, ""), nil, nil)
	before := manager.EstimateSTMTokens()
	manager.Append("user", "这是一段比较长的中文内容用来测试token增长", nil)
	manager.Append("assistant", "world", nil)
	if manager.EstimateSTMTokens() <= before {
		t.Fatalf("token estimate did not grow: %d", manager.EstimateSTMTokens())
	}

	snapshot := manager.ExportSnapshot()
	manager.ShortTerm.Clear()
	if len(manager.ShortTerm.All()) != 0 {
		t.Fatalf("clear failed")
	}
	if !manager.RestoreSnapshot(snapshot) {
		t.Fatalf("restore failed")
	}
	entries := manager.ShortTerm.All()
	if len(entries) != 2 || entries[0].Content != "这是一段比较长的中文内容用来测试token增长" || entries[1].Role != "assistant" {
		t.Fatalf("restored %+v", entries)
	}
	if manager.RestoreSnapshot("not-json") {
		t.Fatalf("invalid snapshot accepted")
	}
}

func TestManagerAppendOffloadBoundaryPort(t *testing.T) {
	root := t.TempDir()
	settings := config.Default()
	settings.ChromaPersistDir = filepath.Join(root, "chroma")
	settings.OffloadEnabled = true
	settings.LargeResultThreshold = 1024
	manager := NewManager(&settings, "sess", "", NewShortTerm(50, 0, ""), nil, nil)

	atThreshold := strings.Repeat("x", settings.LargeResultThreshold)
	manager.Append("tool", atThreshold, nil)
	if manager.ShortTerm.All()[0].Content != atThreshold {
		t.Fatalf("content at threshold was offloaded")
	}
	if files, _ := filepath.Glob(filepath.Join(root, "offload", "*.txt")); len(files) != 0 {
		t.Fatalf("unexpected offload files %v", files)
	}
}

func TestManagerPathsPort(t *testing.T) {
	settings := config.Default()
	settings.SnipEnabled = true
	settings.TranscriptEnabled = true
	settings.TimeMicrocompactInterval = 1
	shortTerm := NewShortTerm(50, 0, "")
	manager := NewManager(&settings, "paths", "", shortTerm, nil, nil)
	manager.Engine.TranscriptDir = t.TempDir()
	path := filepath.Join(t.TempDir(), "read.txt")
	if err := os.WriteFile(path, []byte("preview"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager.BridgeRead(path, "preview")
	if len(manager.Engine.RecentReads) != 1 {
		t.Fatalf("recent reads = %v", manager.Engine.RecentReads)
	}
	shortTerm.Append("user", "hello", nil)
	manager.WriteTranscript()
	files, _ := filepath.Glob(filepath.Join(manager.Engine.TranscriptDir, "paths_compact_*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("transcripts = %v", files)
	}
	for index := 0; index < 7; index++ {
		shortTerm.Append("tool", "Action: read[/x]", nil)
	}
	manager.Engine.MarkAPICall()
	manager.Engine.LastAPICallTS -= 120
	if !manager.MicrocompactTimeBased(1) {
		t.Fatal("time microcompact did not run")
	}
	for index := 0; index < 20; index++ {
		shortTerm.Append("user", "message", nil)
	}
	if manager.Snip() == 0 {
		t.Fatal("snip did not run")
	}
}

type blockingPortCompleter struct {
	entered  chan struct{}
	release  chan struct{}
	response string
	calls    atomic.Int32
}

func (b *blockingPortCompleter) Complete(string) (string, error) {
	b.calls.Add(1)
	b.entered <- struct{}{}
	<-b.release
	return b.response, nil
}

func TestBackgroundConcludeReturnsBeforeExtractionPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	fake := &blockingPortCompleter{
		entered: make(chan struct{}, 1), release: make(chan struct{}),
		response: `{"preference":["用户喜欢蓝色主题"]}`,
	}
	manager := NewManager(&settings, "background", "", NewShortTerm(50, 0, ""), longTerm, fake)
	start := time.Now()
	manager.Conclude("记住我喜欢蓝色主题", "已记住蓝色偏好", true)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("conclude blocked for %v", elapsed)
	}
	select {
	case <-fake.entered:
	case <-time.After(2 * time.Second):
		t.Fatalf("extraction did not start")
	}
	close(fake.release)
	deadline := time.Now().Add(2 * time.Second)
	for longTerm.Stats()["total"].(int) != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("extraction did not save: %+v", longTerm.Stats())
		}
		time.Sleep(5 * time.Millisecond)
	}
	manager.Close()
}

func TestBackgroundConcludeAdmissionPort(t *testing.T) {
	cases := []struct {
		name        string
		allowMemory bool
		answer      string
		withLTM     bool
	}{
		{"memory disabled", false, "已记住蓝色偏好", true},
		{"empty answer", true, "", true},
		{"nil long term", true, "已记住蓝色偏好", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := config.Default()
			completer := &portCountingCompleter{response: "{}"}
			var longTerm *LongTerm
			if tc.withLTM {
				_, longTerm = openPortLongTerm(t)
			}
			manager := NewManager(&settings, "admission", "", NewShortTerm(50, 0, ""), longTerm, completer)
			manager.Conclude("记住我喜欢蓝色主题", tc.answer, tc.allowMemory)
			time.Sleep(50 * time.Millisecond)
			if completer.calls != 0 {
				t.Fatalf("llm calls %d", completer.calls)
			}
		})
	}
}

func TestBackgroundConcludeClosePreventsLateWritePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	fake := &blockingPortCompleter{
		entered: make(chan struct{}, 1), release: make(chan struct{}),
		response: `{"preference":["用户喜欢蓝色主题"]}`,
	}
	manager := NewManager(&settings, "closing", "", NewShortTerm(50, 0, ""), longTerm, fake)
	manager.Conclude("记住我喜欢蓝色主题", "已记住", true)
	select {
	case <-fake.entered:
	case <-time.After(2 * time.Second):
		t.Fatalf("extraction did not start")
	}
	manager.Close()
	manager.Close()
	close(fake.release)
	deadline := time.Now().Add(2 * time.Second)
	for fake.calls.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("extraction did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if total := longTerm.Stats()["total"].(int); total != 0 {
		t.Fatalf("late write after close: %d rows", total)
	}
}

func TestBackgroundExtractionQueuePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	settings.MemoryLLMGate = false
	completer := &countingCompleter{response: `{"preference":["用户喜欢简洁回答"]}`}
	manager := NewManager(&settings, "queue", "", NewShortTerm(50, 0, ""), longTerm, completer)
	defer manager.Close()
	futures := []*ExtractionFuture{}
	for index := 0; index < 3; index++ {
		futures = append(futures, manager.ConcludeAsync("我叫李雷，请记住这个偏好", "好的", true))
	}
	for _, future := range futures {
		select {
		case <-future.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("extraction future did not finish")
		}
	}
	if completer.max() != 1 {
		t.Fatalf("parallel extraction calls = %d", completer.max())
	}
	if completer.calls() < 3 {
		t.Fatalf("extraction calls = %d", completer.calls())
	}
	closedManager := NewManager(&settings, "closed", "", NewShortTerm(50, 0, ""), longTerm, completer)
	closedManager.Close()
	future := closedManager.ConcludeAsync("我叫李雷，请记住这个偏好", "好的", true)
	select {
	case <-future.Done():
	case <-time.After(time.Second):
		t.Fatal("closed future not settled")
	}
	if !future.Cancelled() {
		t.Fatal("closed future not cancelled")
	}
}

type countingCompleter struct {
	mu       sync.Mutex
	active   int
	maximum  int
	total    int
	response string
}

func (c *countingCompleter) Complete(string) (string, error) {
	c.mu.Lock()
	c.active++
	if c.active > c.maximum {
		c.maximum = c.active
	}
	c.total++
	c.mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	c.mu.Lock()
	c.active--
	c.mu.Unlock()
	return c.response, nil
}

func (c *countingCompleter) max() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maximum
}

func (c *countingCompleter) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total
}
