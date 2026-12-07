package server

import (
	"errors"
	"sync"
	"time"
)

var ErrRateLimited = errors.New("Rate limit exceeded")

type RateLimiter struct {
	RPM      int
	mu       sync.Mutex
	requests map[string][]float64
}

func NewRateLimiter(requestsPerMinute int) *RateLimiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = 60
	}
	return &RateLimiter{RPM: requestsPerMinute, requests: map[string][]float64{}}
}

func (l *RateLimiter) Check(key string) error {
	now := float64(time.Now().UnixNano()) / 1e9
	cutoff := now - 60
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.requests[key][:0]
	for _, timestamp := range l.requests[key] {
		if timestamp > cutoff {
			recent = append(recent, timestamp)
		}
	}
	if len(recent) >= l.RPM {
		l.requests[key] = recent
		return ErrRateLimited
	}
	l.requests[key] = append(recent, now)
	return nil
}

var GlobalLimiter = NewRateLimiter(120)
var ChatLimiter = NewRateLimiter(30)
