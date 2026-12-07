package eval

import (
	"errors"
	"sync"
	"time"
)

type RateLimiter struct {
	Interval float64
	mu       sync.Mutex
	nextSlot time.Time
}

func NewRateLimiter(ratePerMinute float64) (*RateLimiter, error) {
	if ratePerMinute <= 0 {
		return nil, errors.New("rate_per_minute must be positive")
	}
	return &RateLimiter{Interval: 60.0 / ratePerMinute}, nil
}

func (l *RateLimiter) Acquire() {
	l.mu.Lock()
	now := time.Now()
	wait := time.Duration(0)
	if l.nextSlot.After(now) {
		wait = l.nextSlot.Sub(now)
		l.nextSlot = l.nextSlot.Add(time.Duration(l.Interval * float64(time.Second)))
	} else {
		l.nextSlot = now.Add(time.Duration(l.Interval * float64(time.Second)))
	}
	l.mu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
}

func CallWithRetry(fn func() (string, error), limiter *RateLimiter, maxRetries int, baseBackoff time.Duration, emptyIsFailure bool) string {
	if maxRetries < 0 {
		maxRetries = 0
	}
	for attempt := 0; ; attempt++ {
		limiter.Acquire()
		result, err := fn()
		if err == nil && (result != "" || !emptyIsFailure) {
			return result
		}
		if attempt >= maxRetries {
			return ""
		}
		backoff := baseBackoff
		for index := 0; index < attempt; index++ {
			backoff *= 2
		}
		time.Sleep(backoff)
	}
}
