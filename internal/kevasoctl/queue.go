package kevasoctl

import (
	"context"
	"sync"
	"time"

	"kevaso.com/core/api/informer"
)

// queue is a small level-triggered work queue: one entry per key however often it changed, a key
// changed while being worked on is worked on again, failures back off. (Kevaso's sdk/controller
// does the same; it lives in a module that pulls gRPC, so the POC keeps its own.)
type queue struct {
	mu       sync.Mutex
	cond     *sync.Cond
	keys     []informer.Key
	queued   map[informer.Key]bool
	active   map[informer.Key]bool
	dirty    map[informer.Key]bool
	failures map[informer.Key]int
	stopped  bool
}

type result struct{ RequeueAfter time.Duration }

func newQueue() *queue {
	q := &queue{queued: map[informer.Key]bool{}, active: map[informer.Key]bool{}, dirty: map[informer.Key]bool{}, failures: map[informer.Key]int{}}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue) add(k informer.Key) {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case q.stopped:
	case q.active[k]:
		q.dirty[k] = true
	case !q.queued[k]:
		q.queued[k] = true
		q.keys = append(q.keys, k)
		q.cond.Signal()
	}
}

func (q *queue) addAfter(ctx context.Context, k informer.Key, d time.Duration) {
	go func() {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			q.add(k)
		case <-ctx.Done():
		}
	}()
}

func (q *queue) next() (informer.Key, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.keys) == 0 && !q.stopped {
		q.cond.Wait()
	}
	if q.stopped {
		return informer.Key{}, false
	}
	k := q.keys[0]
	q.keys = q.keys[1:]
	delete(q.queued, k)
	q.active[k] = true
	return k, true
}

func (q *queue) done(ctx context.Context, k informer.Key, res result, err error) time.Duration {
	q.mu.Lock()
	delete(q.active, k)
	again := q.dirty[k]
	delete(q.dirty, k)
	var retry time.Duration
	if err != nil {
		q.failures[k]++
		retry = min(200*time.Millisecond<<min(q.failures[k]-1, 10), time.Minute)
	} else {
		delete(q.failures, k)
		retry = res.RequeueAfter
	}
	q.mu.Unlock()
	if again {
		q.add(k)
	} else if retry > 0 {
		q.addAfter(ctx, k, retry)
	}
	return retry
}

func (q *queue) stop() {
	q.mu.Lock()
	q.stopped = true
	q.cond.Broadcast()
	q.mu.Unlock()
}
