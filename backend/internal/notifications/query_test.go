package notifications

import (
	"net/url"
	"testing"
	"time"
)

func TestInboxPaginationQuery(t *testing.T) {
	defaults, err := parseListQuery("")
	if err != nil || defaults.limit != 20 || defaults.unread || defaults.before != nil {
		t.Fatalf("unexpected defaults: %+v %v", defaults, err)
	}

	at := time.Date(2026, 11, 27, 10, 0, 0, 123456000, time.UTC)
	want := cursor{createdAt: at, id: 9_007_199_254_740_993}
	query, err := parseListQuery("limit=50&unread=true&cursor=" + url.QueryEscape(want.encode()))
	if err != nil || query.limit != 50 || !query.unread || query.before == nil ||
		!query.before.createdAt.Equal(at) || query.before.id != want.id {
		t.Fatalf("unexpected cursor query: %+v %v", query, err)
	}

	for _, value := range []string{
		"limit=0", "limit=51", "limit=02", "limit=2&limit=3",
		"cursor=", "cursor=a", "cursor=%ZZ", "unread=1", "user_id=1",
	} {
		if _, err := parseListQuery(value); err == nil {
			t.Errorf("accepted invalid query %q", value)
		}
	}
}
