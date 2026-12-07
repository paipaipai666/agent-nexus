package memory

import (
	"testing"
	"time"
)

func TestCircuitBreakerTransitions(t *testing.T) {
	breaker := NewCircuitBreaker(2, 0.05)
	if !breaker.ShouldAllow() {
		t.Fatal("closed circuit rejected")
	}
	breaker.RecordFailure()
	if breaker.State() != CircuitClosed {
		t.Fatalf("state: %s", breaker.State())
	}
	breaker.RecordFailure()
	if breaker.State() != CircuitOpen || breaker.ShouldAllow() {
		t.Fatalf("open circuit: %s", breaker.State())
	}
	if breaker.BackoffRemaining() <= 0 {
		t.Fatal("missing backoff")
	}
	time.Sleep(70 * time.Millisecond)
	if !breaker.ShouldAllow() || breaker.State() != CircuitHalfOpen {
		t.Fatalf("half-open probe missing: %s", breaker.State())
	}
	if breaker.ShouldAllow() {
		t.Fatal("second half-open probe admitted")
	}
	breaker.RecordFailure()
	if breaker.State() != CircuitOpen {
		t.Fatalf("half-open failure state: %s", breaker.State())
	}
	time.Sleep(70 * time.Millisecond)
	if !breaker.ShouldAllow() {
		t.Fatal("probe after reopen rejected")
	}
	breaker.RecordSuccess()
	if breaker.State() != CircuitClosed || breaker.FailureCount() != 0 {
		t.Fatalf("success reset: %s %d", breaker.State(), breaker.FailureCount())
	}
}
