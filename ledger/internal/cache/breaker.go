package cache

import (
	"sync"
	"time"
)

const retryDelay = 2 * time.Second

// One circuit per Redis client. Only a GET may probe after the cooldown.
type breaker struct {
	mu         sync.Mutex
	retryAt    time.Time
	probing    bool
	generation uint64
}

func (b *breaker) begin(now time.Time, read bool) (uint64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.retryAt.IsZero() {
		if !read || b.probing || now.Before(b.retryAt) {
			return 0, false
		}
		b.probing = true
	}
	return b.generation, true
}

func (b *breaker) finish(generation uint64, now time.Time, failed, canceled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Ignore late completions from calls started before the failure.
	if generation != b.generation {
		return
	}
	switch {
	case canceled:
		b.probing = false
	case failed:
		b.retryAt = now.Add(retryDelay)
		b.probing = false
		b.generation++
	case b.probing:
		b.retryAt = time.Time{}
		b.probing = false
	}
}
