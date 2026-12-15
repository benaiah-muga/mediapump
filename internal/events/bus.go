// Package events provides an in-process fan-out bus used for SSE updates.
package events

import (
	"sync"
	"sync/atomic"
	"time"
)

// Event is one realtime update delivered to connected browsers.
type Event struct {
	ID   uint64 `json:"id"`
	Type string `json:"type"`
	Data any    `json:"data"`
	Time string `json:"time"`
}

// Bus is a small non-blocking publish/subscribe hub. Slow subscribers drop
// updates; clients always recover full state with a REST request on reconnect.
type Bus struct {
	mu     sync.RWMutex
	subs   map[chan Event]struct{}
	nextID atomic.Uint64
}

func NewBus() *Bus {
	return &Bus{subs: make(map[chan Event]struct{})}
}

// Subscribe returns a channel and an unsubscribe function.
func (b *Bus) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 128)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}

// Publish emits an event. It never blocks.
func (b *Bus) Publish(typ string, data any) {
	ev := Event{ID: b.nextID.Add(1), Type: typ, Data: data, Time: time.Now().UTC().Format(time.RFC3339)}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
			// Drop this update for a slow subscriber; the SSE loop sends a
			// resync hint periodically so state converges.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- Event{ID: ev.ID, Type: "resync", Data: nil, Time: ev.Time}:
			default:
			}
		}
	}
}

// SubscriberCount is used by diagnostics.
func (b *Bus) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}
