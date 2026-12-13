package main

import "sync"

// Hub is a tiny fan-out for the page. A save sends one "state" event to every
// open page, so the screen updates at once instead of waiting for the poll.
type Hub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: map[chan string]struct{}{}}
}

func (h *Hub) Subscribe() chan string {
	ch := make(chan string, 8)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan string) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

func (h *Hub) Publish(event string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	for ch := range h.subs {
		select {
		case ch <- event:
		default:
			// A slow page must not block a write. It still has the poll.
		}
	}
	h.mu.Unlock()
}
