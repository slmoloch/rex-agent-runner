package daemon

import (
	"sync"
	"testing"
	"time"
)

// Work under one key must not hold up work under another: this is what keeps
// a long turn in one topic from freezing every other conversation.
func TestSerialQueuesKeysDoNotBlockEachOther(t *testing.T) {
	var q serialQueues
	release := make(chan struct{})
	started := make(chan struct{})
	q.submit("topic:1", func() {
		close(started)
		<-release
	})
	<-started

	done := make(chan struct{})
	q.submit("topic:2", func() { close(done) })
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("topic:2 was blocked by a running job in topic:1")
	}
	close(release)
	q.wait()
}

// Messages in one conversation must still be handled one at a time, in the
// order they arrived.
func TestSerialQueuesSameKeyRunsInOrder(t *testing.T) {
	var q serialQueues
	var mu sync.Mutex
	var order []int
	active := 0
	for i := 0; i < 50; i++ {
		q.submit("main", func() {
			mu.Lock()
			active++
			if active != 1 {
				t.Errorf("%d jobs running at once under one key", active)
			}
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			order = append(order, i)
			active--
			mu.Unlock()
		})
	}
	q.wait()
	if len(order) != 50 {
		t.Fatalf("ran %d jobs, want 50", len(order))
	}
	for i, v := range order {
		if v != i {
			t.Fatalf("order[%d] = %d, jobs ran out of order: %v", i, v, order)
		}
	}
}

// A key whose worker has exited must start a fresh worker on the next submit.
func TestSerialQueuesRestartsAfterDrain(t *testing.T) {
	var q serialQueues
	ran := 0
	q.submit("main", func() { ran++ })
	q.wait()
	q.submit("main", func() { ran++ })
	q.wait()
	if ran != 2 {
		t.Fatalf("ran = %d, want 2", ran)
	}
}
