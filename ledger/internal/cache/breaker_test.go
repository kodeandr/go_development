package cache

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBreakerSingleProbe(t *testing.T) {
	var b breaker
	now := time.Now()
	first, ok := b.begin(now, true)
	if !ok {
		t.Fatal("first request blocked")
	}
	late, _ := b.begin(now, true)
	b.finish(first, now, true, false)
	b.finish(late, now, false, false)
	if _, ok := b.begin(now.Add(retryDelay-time.Nanosecond), true); ok {
		t.Fatal("early retry")
	}
	now = now.Add(retryDelay)
	if _, ok := b.begin(now, false); ok {
		t.Fatal("SET used as probe")
	}
	var probes atomic.Int32
	var generation atomic.Uint64
	var group sync.WaitGroup
	for range 64 {
		group.Add(1)
		go func() {
			defer group.Done()
			if gen, ok := b.begin(now, true); ok {
				probes.Add(1)
				generation.Store(gen)
			}
		}()
	}
	group.Wait()
	if probes.Load() != 1 {
		t.Fatalf("probes = %d", probes.Load())
	}
	b.finish(generation.Load(), now, true, false)
	if _, ok := b.begin(now, true); ok {
		t.Fatal("failed probe did not extend cooldown")
	}
	now = now.Add(retryDelay)
	gen, ok := b.begin(now, true)
	if !ok {
		t.Fatal("probe blocked")
	}
	b.finish(gen, now, true, true)
	gen, ok = b.begin(now, true)
	if !ok {
		t.Fatal("canceled probe left circuit blocked")
	}
	b.finish(gen, now, false, false)
	if _, ok := b.begin(now, false); !ok {
		t.Fatal("SET blocked after recovery")
	}
}
