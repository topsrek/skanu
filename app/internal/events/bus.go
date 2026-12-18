// Package events is the in-process event distributor behind core.Bus and
// the SSE endpoints.
package events

import (
	"context"
	"sync"
	"time"

	"skanu/app/internal/core"
)

const (
	subBuffer = 512
	ringSize  = 500
)

// Bus implements core.Bus. Publish never blocks: a subscriber that does not
// keep up loses events instead of slowing the workflow down.
type Bus struct {
	mu   sync.Mutex
	seq  int64
	subs map[chan core.Event]struct{}
	ring []core.Event
}

func New() *Bus { return &Bus{subs: map[chan core.Event]struct{}{}} }

func (b *Bus) Publish(e core.Event) {
	b.mu.Lock()
	b.seq++
	e.Seq = b.seq
	if e.At.IsZero() {
		e.At = time.Now().UTC().Truncate(time.Millisecond)
	}
	b.ring = append(b.ring, e)
	if len(b.ring) > ringSize {
		b.ring = b.ring[len(b.ring)-ringSize:]
	}
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
	b.mu.Unlock()
}

func (b *Bus) Subscribe(ctx context.Context) <-chan core.Event {
	ch, _ := b.SubscribeFrom(ctx, -1)
	return ch
}

// SubscribeFrom subscribes and also returns the buffered events with a
// sequence number above after (after < 0: none). Used for Last-Event-ID.
func (b *Bus) SubscribeFrom(ctx context.Context, after int64) (<-chan core.Event, []core.Event) {
	ch := make(chan core.Event, subBuffer)
	b.mu.Lock()
	var missed []core.Event
	if after >= 0 {
		for _, e := range b.ring {
			if e.Seq > after {
				missed = append(missed, e)
			}
		}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	go func() {
		<-ctx.Done()
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
		close(ch)
	}()
	return ch, missed
}
