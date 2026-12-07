package memory

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Ports tests/unit/test_circuit_breaker.py to the Go CircuitBreaker methods.
// Python's protect() context manager has no Go equivalent; admission and
// recording are exercised directly.

func TestCircuitBreakerDefaultsAndAdmissionPort(t *testing.T) {
	breaker := NewCircuitBreaker(0, 0)
	if breaker.State() != CircuitClosed || !breaker.ShouldAllow() {
		t.Fatalf("default state %s", breaker.State())
	}
	breaker.RecordFailure()
	breaker.RecordFailure()
	if breaker.State() != CircuitClosed || breaker.FailureCount() != 2 {
		t.Fatalf("after two failures: %s %d", breaker.State(), breaker.FailureCount())
	}
	breaker.RecordFailure()
	if breaker.State() != CircuitOpen || breaker.ShouldAllow() {
		t.Fatalf("after threshold: %s", breaker.State())
	}
	if remaining := breaker.BackoffRemaining(); remaining <= 0 || remaining > 20.1 {
		t.Fatalf("default backoff %v", remaining)
	}
}

func TestCircuitBreakerRejectionDoesNotRecordFailurePort(t *testing.T) {
	breaker := NewCircuitBreaker(1, 60)
	breaker.RecordFailure()
	for range 3 {
		if breaker.ShouldAllow() {
			t.Fatalf("open circuit admitted a call")
		}
	}
	if breaker.FailureCount() != 1 {
		t.Fatalf("rejection changed failure count to %d", breaker.FailureCount())
	}
}

func TestCircuitBreakerHalfOpenSingleFlightPort(t *testing.T) {
	breaker := NewCircuitBreaker(1, 0.01)
	breaker.RecordFailure()
	time.Sleep(20 * time.Millisecond)
	if !breaker.ShouldAllow() {
		t.Fatalf("first probe rejected")
	}
	if breaker.State() != CircuitHalfOpen {
		t.Fatalf("state after probe %s", breaker.State())
	}
	if breaker.ShouldAllow() {
		t.Fatalf("second probe admitted while in flight")
	}
	if breaker.FailureCount() != 1 {
		t.Fatalf("in-flight rejection changed count %d", breaker.FailureCount())
	}
	breaker.RecordSuccess()
	if breaker.State() != CircuitClosed || breaker.FailureCount() != 0 || !breaker.ShouldAllow() {
		t.Fatalf("success reset: %s %d", breaker.State(), breaker.FailureCount())
	}
}

func TestCircuitBreakerConcurrentProbePort(t *testing.T) {
	breaker := NewCircuitBreaker(1, 0.01)
	breaker.RecordFailure()
	time.Sleep(20 * time.Millisecond)
	var admitted atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			if breaker.ShouldAllow() {
				admitted.Add(1)
			}
		}()
	}
	group.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("admitted %d probes", admitted.Load())
	}
	if breaker.State() != CircuitHalfOpen {
		t.Fatalf("state %s", breaker.State())
	}
}

func TestCircuitBreakerFailureInHalfOpenReopensPort(t *testing.T) {
	breaker := NewCircuitBreaker(1, 0.01)
	breaker.RecordFailure()
	time.Sleep(20 * time.Millisecond)
	if !breaker.ShouldAllow() {
		t.Fatalf("probe rejected")
	}
	breaker.RecordFailure()
	if breaker.State() != CircuitOpen || breaker.FailureCount() != 1 {
		t.Fatalf("half-open failure: %s %d", breaker.State(), breaker.FailureCount())
	}
	if breaker.ShouldAllow() {
		t.Fatalf("probe admitted immediately after reopen")
	}
}

func TestCircuitBreakerResetPort(t *testing.T) {
	breaker := NewCircuitBreaker(2, 60)
	breaker.RecordFailure()
	breaker.RecordFailure()
	breaker.Reset()
	if breaker.State() != CircuitClosed || breaker.FailureCount() != 0 || !breaker.ShouldAllow() {
		t.Fatalf("reset: %s %d", breaker.State(), breaker.FailureCount())
	}
	if breaker.BackoffRemaining() != 0 {
		t.Fatalf("backoff after reset %v", breaker.BackoffRemaining())
	}
}

func TestCircuitBreakerExponentialBackoffPort(t *testing.T) {
	breaker := NewExponentialCircuitBreaker(2, 10, 25)
	breaker.RecordFailure()
	breaker.RecordFailure()
	if remaining := breaker.BackoffRemaining(); remaining < 9.5 || remaining > 10.1 {
		t.Fatalf("base backoff %v", remaining)
	}
	breaker.RecordFailure()
	if remaining := breaker.BackoffRemaining(); remaining < 19 || remaining > 20.1 {
		t.Fatalf("doubled backoff %v", remaining)
	}
	breaker.RecordFailure()
	if remaining := breaker.BackoffRemaining(); remaining < 24 || remaining > 25.1 {
		t.Fatalf("capped backoff %v", remaining)
	}
}

func TestCircuitBreakerProtectPort(t *testing.T) {
	breaker := NewCircuitBreaker(1, 10)
	opened := 0
	settle, err := breaker.Protect(func() { opened++ })
	if err != nil {
		t.Fatalf("protect: %v", err)
	}
	settle(nil)
	if !breaker.IsClosed() {
		t.Fatal("success did not close")
	}
	settle, _ = breaker.Protect(func() { opened++ })
	settle(errors.New("boom"))
	if !breaker.IsOpen() || opened != 1 {
		t.Fatalf("state=%s opened=%d", breaker.State(), opened)
	}
	if _, err := breaker.Protect(nil); err != ErrCircuitOpen {
		t.Fatalf("open protect err = %v", err)
	}
	breaker.Reset()
	if _, err := breaker.Protect(nil); err != nil {
		t.Fatalf("reset protect: %v", err)
	}
}
