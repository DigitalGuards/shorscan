package cache

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestInvalidateRemovesExactKeysAndPrefixes(t *testing.T) {
	c := New()
	for _, k := range []string{"latestblock", "blocks:1:5", "blocks:2:5", "txs:1:10", "richlist"} {
		k := k
		if _, err := c.GetOrCompute(k, time.Minute, func() (interface{}, error) { return k, nil }); err != nil {
			t.Fatal(err)
		}
	}
	removed := c.Invalidate([]string{"latestblock", "missing"}, []string{"blocks:"})
	if removed != 3 {
		t.Fatalf("removed %d entries, want 3", removed)
	}
	for _, k := range []string{"latestblock", "blocks:1:5", "blocks:2:5"} {
		if _, ok := c.get(k); ok {
			t.Fatalf("%s still cached after invalidation", k)
		}
	}
	for _, k := range []string{"txs:1:10", "richlist"} {
		if _, ok := c.get(k); !ok {
			t.Fatalf("%s was removed but matched no key or prefix", k)
		}
	}
}

// A computation that read the data before a change must not put its answer
// back into the cache after the change was announced.
func TestInvalidateDuringComputeDoesNotStoreStaleValue(t *testing.T) {
	c := New()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan interface{})
	go func() {
		v, _ := c.GetOrCompute("latestblock", time.Minute, func() (interface{}, error) {
			close(started)
			<-release
			return "before", nil
		})
		done <- v
	}()
	<-started
	c.Invalidate([]string{"latestblock"}, nil)
	close(release)
	if v := <-done; v != "before" {
		t.Fatalf("in-flight caller got %v, want its own computed value", v)
	}
	if _, ok := c.get("latestblock"); ok {
		t.Fatal("value computed before the invalidation was stored")
	}
	v, err := c.GetOrCompute("latestblock", time.Minute, func() (interface{}, error) { return "after", nil })
	if err != nil || v != "after" {
		t.Fatalf("next caller got %v, %v; want a fresh computation", v, err)
	}
}

// A caller that arrives after an invalidation must not join a computation
// that started before it, or it would receive the old answer.
func TestCallerAfterInvalidateDoesNotJoinOlderFlight(t *testing.T) {
	c := New()
	started := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = c.GetOrCompute("blocks:1:5", time.Minute, func() (interface{}, error) {
			close(started)
			<-release
			return "old", nil
		})
	}()
	<-started
	c.Invalidate(nil, []string{"blocks:"})

	var freshCalls int32
	v, err := c.GetOrCompute("blocks:1:5", time.Minute, func() (interface{}, error) {
		atomic.AddInt32(&freshCalls, 1)
		return "new", nil
	})
	close(release)
	wg.Wait()
	if err != nil || v != "new" {
		t.Fatalf("caller after invalidation got %v, %v; want new", v, err)
	}
	if atomic.LoadInt32(&freshCalls) != 1 {
		t.Fatalf("fresh computation ran %d times, want 1", freshCalls)
	}
	if got, ok := c.get("blocks:1:5"); !ok || got != "new" {
		t.Fatalf("cache holds %v (present %v), want new", got, ok)
	}
}

// Callers that arrive together after an invalidation still share one
// computation, so a block announcement cannot stampede the database.
func TestCallersAfterInvalidateShareOneComputation(t *testing.T) {
	c := New()
	c.Invalidate([]string{"overview"}, nil)
	var calls int32
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.GetOrCompute("overview", time.Minute, func() (interface{}, error) {
				atomic.AddInt32(&calls, 1)
				<-gate
				return "v", nil
			})
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("computation ran %d times for 20 concurrent callers, want 1", n)
	}
}
