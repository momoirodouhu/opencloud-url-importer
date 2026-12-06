package worker

import (
	"sync"

	"github.com/opencloud-url-importer/backend/internal/store"
)

// Broker fans out job updates to per-user SSE subscribers.
type Broker struct {
	mu   sync.RWMutex
	subs map[string]map[chan store.Job]struct{}
}

// NewBroker creates an SSE event broker.
func NewBroker() *Broker {
	return &Broker{
		subs: make(map[string]map[chan store.Job]struct{}),
	}
}

// Subscribe registers a channel for job updates belonging to userID.
func (b *Broker) Subscribe(userID string) (<-chan store.Job, func()) {
	ch := make(chan store.Job, 32)
	b.mu.Lock()
	if b.subs[userID] == nil {
		b.subs[userID] = make(map[chan store.Job]struct{})
	}
	b.subs[userID][ch] = struct{}{}
	b.mu.Unlock()

	unsubscribe := func() {
		b.mu.Lock()
		if set, ok := b.subs[userID]; ok {
			delete(set, ch)
			if len(set) == 0 {
				delete(b.subs, userID)
			}
		}
		b.mu.Unlock()
		close(ch)
	}
	return ch, unsubscribe
}

// Publish sends a job update to all active subscribers for that job's user.
func (b *Broker) Publish(job store.Job) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[job.UserID] {
		select {
		case ch <- job:
		default:
			// Drop if subscriber is too slow; client can always reconcile via GET /jobs.
		}
	}
}
