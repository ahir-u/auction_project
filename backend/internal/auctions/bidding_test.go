package auctions

import (
	"math"
	"testing"
)

func TestMinimumBidAtMoneyBoundary(t *testing.T) {
	previous := int64(999_999)
	const want = int64(1_000_000)
	if got := minimumBid(2500, 1, &previous); got == nil || *got != want {
		t.Fatalf("minimum at cap = %v, want %d", got, want)
	}
	for _, increment := range []int64{2, math.MaxInt64} {
		if got := minimumBid(2500, increment, &previous); got != nil {
			t.Fatalf("increment %d produced an unrepresentable minimum %d", increment, *got)
		}
	}
}
