package realtime

import (
	"context"
	"sync"
	"testing"
	"time"
)

func testHub(t *testing.T, status Lookup) *Hub {
	t.Helper()
	h := New(status)
	t.Cleanup(h.Shutdown)
	return h
}

func TestRoomBroadcastCoalescesAndIsolates(t *testing.T) {
	h := testHub(t, func(_ context.Context, ids []int64) (map[int64]string, error) {
		states := make(map[int64]string)
		for _, id := range ids {
			states[id] = "active"
		}
		return states, nil
	})
	first, _ := h.join(42)
	second, _ := h.join(42)
	other, _ := h.join(43)
	defer h.leave(other)
	defer h.leave(second)
	defer h.leave(first)

	for range 1000 {
		h.Notify(42)
	}
	awaitChange(t, first)
	awaitChange(t, second)
	if len(first.changed) > 1 || len(second.changed) > 1 || len(other.changed) != 0 {
		t.Fatal("a redundant notification overflowed its slot or crossed rooms")
	}
}

func awaitChange(t *testing.T, s *subscriber) {
	t.Helper()
	select {
	case <-s.changed:
	case <-time.After(time.Second):
		t.Fatal("missing auction change")
	}
}

func TestLimitsRemovalAndConcurrentShutdown(t *testing.T) {
	h := testHub(t, nil)
	var subscribers []*subscriber
	for id := int64(1); id <= int64(maxConnections/maxRoomConnections); id++ {
		for range maxRoomConnections {
			s, ok := h.join(id)
			if !ok {
				t.Fatal("connection rejected before limits were reached")
			}
			subscribers = append(subscribers, s)
		}
		if _, ok := h.join(id); ok {
			t.Fatal("exceeded room capacity")
		}
	}
	if _, ok := h.join(100); ok {
		t.Fatal("exceeded total capacity")
	}

	var group sync.WaitGroup
	for range 2 {
		group.Go(h.Shutdown)
	}
	for _, s := range subscribers {
		group.Go(func() {
			<-s.ctx.Done()
			h.leave(s)
		})
	}
	group.Wait()
	if len(h.rooms) != 0 {
		t.Fatal("empty rooms remain after shutdown")
	}
	if _, ok := h.join(100); ok {
		t.Fatal("accepted a subscription during shutdown")
	}
}

func TestConcurrentRegistrationAndRemoval(t *testing.T) {
	h := testHub(t, func(context.Context, []int64) (map[int64]string, error) {
		return map[int64]string{42: "active"}, nil
	})
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			for range 25 {
				s, ok := h.join(42)
				if !ok {
					t.Error("subscription unexpectedly refused")
					return
				}
				h.Notify(42)
				h.leave(s)
			}
		})
	}
	group.Wait()
	if len(h.rooms) != 0 || h.connections != 0 {
		t.Fatal("disconnected subscribers still consume capacity")
	}
}
