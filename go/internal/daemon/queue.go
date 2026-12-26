package daemon

import "sync"

// serialQueues runs submitted work on background goroutines: jobs that share
// a key run one at a time in the order they were submitted, jobs under
// different keys run concurrently.
//
// The Telegram poll loop uses it keyed by session target, so a long turn in
// one conversation delays only later messages in that same conversation. The
// poll loop itself never blocks on a turn, which keeps other topics, the main
// chat and /restart responsive.
//
// The zero value is ready to use.
type serialQueues struct {
	mu      sync.Mutex
	pending map[string][]func() // a key is present while its worker is alive
	wg      sync.WaitGroup
}

// submit queues fn behind any earlier work for key and returns immediately.
func (q *serialQueues) submit(key string, fn func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = make(map[string][]func())
	}
	jobs, running := q.pending[key]
	q.pending[key] = append(jobs, fn)
	if !running {
		q.wg.Add(1)
		go q.drain(key)
	}
}

// drain runs key's jobs in order and exits once none are left.
func (q *serialQueues) drain(key string) {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		jobs := q.pending[key]
		if len(jobs) == 0 {
			delete(q.pending, key)
			q.mu.Unlock()
			return
		}
		fn := jobs[0]
		q.pending[key] = jobs[1:]
		q.mu.Unlock()
		fn()
	}
}

// wait blocks until every queue has drained.
func (q *serialQueues) wait() { q.wg.Wait() }
