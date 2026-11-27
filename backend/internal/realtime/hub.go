package realtime

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxConnections     = 500
	maxRoomConnections = 100
	visibilityInterval = 25 * time.Second
	lookupTimeout      = 2 * time.Second
)

type Lookup func(context.Context, []int64) (map[int64]string, error)

type Hub struct {
	lookup Lookup
	ctx    context.Context
	stop   context.CancelFunc
	wake   chan struct{}
	done   chan struct{}

	mu          sync.Mutex
	rooms       map[int64]*room
	connections int
	handlers    sync.WaitGroup
}

type room struct {
	id          int64
	dirty       bool
	subscribers map[*subscriber]struct{}
}

type subscriber struct {
	room     *room
	ctx      context.Context
	cancel   context.CancelFunc
	changed  chan struct{}
	terminal atomic.Bool
}

func New(lookup Lookup) *Hub {
	ctx, stop := context.WithCancel(context.Background())
	h := &Hub{
		lookup: lookup, ctx: ctx, stop: stop, wake: make(chan struct{}, 1),
		done: make(chan struct{}), rooms: make(map[int64]*room),
	}
	go h.run()
	return h
}

func (h *Hub) join(id int64) (*subscriber, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil || h.connections >= maxConnections {
		return nil, false
	}
	r := h.rooms[id]
	if r == nil {
		r = &room{id: id, subscribers: make(map[*subscriber]struct{})}
		h.rooms[id] = r
	}
	if len(r.subscribers) >= maxRoomConnections {
		return nil, false
	}
	ctx, cancel := context.WithCancel(h.ctx)
	s := &subscriber{room: r, ctx: ctx, cancel: cancel, changed: make(chan struct{}, 1)}
	r.subscribers[s] = struct{}{}
	h.connections++
	h.handlers.Add(1)
	return s, true
}

func (h *Hub) leave(s *subscriber) {
	s.cancel()
	h.mu.Lock()
	delete(s.room.subscribers, s)
	if len(s.room.subscribers) == 0 {
		delete(h.rooms, s.room.id)
	}
	h.connections--
	h.mu.Unlock()
	h.handlers.Done()
}

func (h *Hub) Notify(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.rooms[id]; r != nil && h.ctx.Err() == nil {
		r.dirty = true
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) Shutdown() {
	h.mu.Lock()
	h.stop()
	h.mu.Unlock()

	<-h.done
	h.handlers.Wait()
}

func (h *Hub) run() {
	defer close(h.done)
	ticker := time.NewTicker(visibilityInterval)
	defer ticker.Stop()

	for h.ctx.Err() == nil {
		select {
		case <-h.ctx.Done():
			return
		case <-h.wake:
			h.dispatch(false)
		case <-ticker.C:
			h.dispatch(true)
		}
	}
}

func (h *Hub) dispatch(sweep bool) {
	h.mu.Lock()
	type roomCheck struct {
		room  *room
		dirty bool
	}
	var selected []roomCheck
	var ids []int64
	for id, r := range h.rooms {
		if r.dirty || sweep {
			selected = append(selected, roomCheck{r, r.dirty})
			ids = append(ids, id)
			r.dirty = false
		}
	}
	h.mu.Unlock()
	if len(ids) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(h.ctx, lookupTimeout)
	states, err := h.lookup(ctx, ids)
	cancel()
	if err != nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, check := range selected {
		r := check.room
		if h.rooms[r.id] != r {
			continue
		}
		status, visible := states[r.id]
		for s := range r.subscribers {
			switch {
			case !visible:
				s.cancel()
			case check.dirty:
				if status != "active" {
					s.terminal.Store(true)
				}
				select {
				case s.changed <- struct{}{}:
				default:
				}
			case status != "active" && !r.dirty:
				s.cancel()
			}
		}
	}
}
