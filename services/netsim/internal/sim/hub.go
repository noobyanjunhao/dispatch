package sim

import "sync"

// Hub fans ticks out to subscribers. A slow subscriber never blocks the simulation: when its
// buffer is full the tick is dropped for that subscriber only.
type Hub struct {
	mu      sync.Mutex
	subs    map[chan Tick]struct{}
	closed  bool
	dropped uint64
}

func NewHub() *Hub { return &Hub{subs: make(map[chan Tick]struct{})} }

func (h *Hub) Subscribe(buffer int) (<-chan Tick, func()) {
	ch := make(chan Tick, buffer)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	h.subs[ch] = struct{}{}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, ok := h.subs[ch]; ok {
				delete(h.subs, ch)
				close(ch)
			}
		})
	}
}

func (h *Hub) Publish(t Tick) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- t:
		default:
			h.dropped++
		}
	}
}

// Close ends every subscription.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for ch := range h.subs {
		close(ch)
		delete(h.subs, ch)
	}
}

func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
