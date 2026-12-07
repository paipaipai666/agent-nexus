package memory

import (
	"errors"
	"math"
	"sync"
	"time"
)

type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

var ErrCircuitOpen = errors.New("circuit breaker open")

type CircuitBreaker struct {
	mu               sync.Mutex
	failureThreshold int
	recoverySeconds  float64
	exponential      bool
	backoffBase      float64
	backoffMax       float64
	state            CircuitState
	failureCount     int
	openedAt         time.Time
	probeInFlight    bool
}

func NewCircuitBreaker(failureThreshold int, recoverySeconds float64) *CircuitBreaker {
	if failureThreshold <= 0 {
		failureThreshold = 3
	}
	if recoverySeconds <= 0 {
		recoverySeconds = 20
	}
	return &CircuitBreaker{
		failureThreshold: failureThreshold, recoverySeconds: recoverySeconds,
		state: CircuitClosed,
	}
}

func NewExponentialCircuitBreaker(failureThreshold int, base, maximum float64) *CircuitBreaker {
	breaker := NewCircuitBreaker(failureThreshold, base)
	breaker.exponential = true
	breaker.backoffBase = base
	breaker.backoffMax = maximum
	return breaker
}

func (c *CircuitBreaker) State() CircuitState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *CircuitBreaker) FailureCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failureCount
}

func (c *CircuitBreaker) IsOpen() bool     { return c.State() == CircuitOpen }
func (c *CircuitBreaker) IsHalfOpen() bool { return c.State() == CircuitHalfOpen }
func (c *CircuitBreaker) IsClosed() bool   { return c.State() == CircuitClosed }

func (c *CircuitBreaker) backoffSeconds() float64 {
	if c.exponential {
		exponent := math.Min(float64(c.failureCount-c.failureThreshold), 2)
		return math.Min(c.backoffBase*math.Pow(2, exponent), c.backoffMax)
	}
	return c.recoverySeconds
}

func (c *CircuitBreaker) BackoffRemaining() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != CircuitOpen {
		return 0
	}
	remaining := c.backoffSeconds() - time.Since(c.openedAt).Seconds()
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (c *CircuitBreaker) admit() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.state {
	case CircuitClosed:
		return true
	case CircuitHalfOpen:
		if c.probeInFlight {
			return false
		}
		c.probeInFlight = true
		return true
	default:
		if c.backoffSeconds()-time.Since(c.openedAt).Seconds() <= 0 {
			c.state = CircuitHalfOpen
			c.probeInFlight = true
			return true
		}
		return false
	}
}

func (c *CircuitBreaker) ShouldAllow() bool { return c.admit() }

func (c *CircuitBreaker) RecordSuccess() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = CircuitClosed
	c.failureCount = 0
	c.probeInFlight = false
	c.openedAt = time.Time{}
}

func (c *CircuitBreaker) RecordFailure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == CircuitHalfOpen {
		c.state = CircuitOpen
		c.openedAt = time.Now()
		c.probeInFlight = false
		return
	}
	c.failureCount++
	if c.failureCount >= c.failureThreshold {
		c.state = CircuitOpen
		c.openedAt = time.Now()
		c.probeInFlight = false
	}
}

func (c *CircuitBreaker) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = CircuitClosed
	c.failureCount = 0
	c.probeInFlight = false
	c.openedAt = time.Time{}
}

func (c *CircuitBreaker) Protect(onOpen func()) (func(error), error) {
	if !c.ShouldAllow() {
		return nil, ErrCircuitOpen
	}
	settle := func(err error) {
		if err != nil {
			c.RecordFailure()
			if onOpen != nil {
				defer func() { _ = recover() }()
				onOpen()
			}
			return
		}
		c.RecordSuccess()
	}
	return settle, nil
}
