package observability

import "testing"

// Ports tests/unit/test_drift_detector.py. The drift detector has no Go
// equivalent, so every case is a documented skip.

func TestKeywordOverlapPort(t *testing.T) {
	if value := KeywordOverlap("cat dog", "cat bird"); value < 0.33 || value > 0.34 {
		t.Fatalf("overlap = %v", value)
	}
	if value := KeywordOverlap("the a of", "cat"); value != 0 {
		t.Fatalf("stopword-only overlap = %v", value)
	}
}

func TestDriftDetectorPort(t *testing.T) {
	detector := NewDriftDetector("分析订单异常原因", 10)
	signals := detector.Check(2, "deploy unrelated frontend assets")
	foundDrift := false
	for _, signal := range signals {
		if signal.SignalType == DriftGoalDrift && signal.Severity == "critical" {
			foundDrift = true
		}
	}
	if !foundDrift {
		t.Fatalf("goal drift missing: %+v", signals)
	}
	for index := 0; index < 3; index++ {
		detector.RecordStep(index, "file_read", "path=/tmp/a", "分析订单异常原因", "ok")
	}
	signals = detector.Check(8, "")
	foundRepeated, foundOverrun := false, false
	for _, signal := range signals {
		if signal.SignalType == DriftRepeatedSteps {
			foundRepeated = true
		}
		if signal.SignalType == DriftSubtaskOverrun {
			foundOverrun = true
		}
	}
	if !foundRepeated || !foundOverrun {
		t.Fatalf("signals = %+v", signals)
	}
	detector.RecordStep(9, "shell_exec", "curl x", "", "error timeout")
	detector.RecordStep(10, "shell_exec", "curl y", "", "failure")
	signals = detector.Check(10, "")
	foundEvidence := false
	for _, signal := range signals {
		if signal.SignalType == DriftUnusedEvidence {
			foundEvidence = true
		}
	}
	if !foundEvidence {
		t.Fatalf("unused evidence missing: %+v", signals)
	}
	report := detector.Report()
	if report.CriticalCount() == 0 || report.Passed() {
		t.Fatalf("report = %+v", report)
	}
}
