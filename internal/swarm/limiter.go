package swarm

import (
	"context"
	"sync"
)

// limiter caps the agents a swarm runs at once. Unlike a channel semaphore its limit can change
// while the swarm works (ZCode 3.14: adjust a running workflow's concurrency without stopping it).
type limiter struct {
	mu    sync.Mutex
	limit int
	used  int
	wake  chan struct{}
}

func newLimiter(n int) *limiter { return &limiter{limit: max(1, n), wake: make(chan struct{})} }

func (l *limiter) acquire(ctx context.Context) bool {
	for {
		l.mu.Lock()
		if l.used < l.limit {
			l.used++
			l.mu.Unlock()
			return true
		}
		w := l.wake
		l.mu.Unlock()
		select {
		case <-w:
		case <-ctx.Done():
			return false
		}
	}
}

func (l *limiter) broadcast() {
	close(l.wake)
	l.wake = make(chan struct{})
}

func (l *limiter) release() {
	l.mu.Lock()
	l.used--
	l.broadcast()
	l.mu.Unlock()
}

func (l *limiter) set(n int) {
	l.mu.Lock()
	l.limit = max(1, n)
	l.broadcast()
	l.mu.Unlock()
}
