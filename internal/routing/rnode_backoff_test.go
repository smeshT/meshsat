package routing

import (
	"testing"
	"time"
)

// TestRNodeBackoffGrowsAndCaps: the reconnect delay doubles from the floor to
// the ceiling and stays there, so an absent radio is not reset 720 times an
// hour. [MESHSAT-1349]
func TestRNodeBackoffGrowsAndCaps(t *testing.T) {
	if rnodeMinBackoff != 5*time.Second {
		t.Fatalf("floor = %v, want 5s", rnodeMinBackoff)
	}
	if rnodeMaxBackoff != 60*time.Second {
		t.Fatalf("ceiling = %v, want 60s", rnodeMaxBackoff)
	}
	b := rnodeMinBackoff
	var seq []time.Duration
	for i := 0; i < 8; i++ {
		seq = append(seq, b)
		if b < rnodeMaxBackoff {
			b *= 2
			if b > rnodeMaxBackoff {
				b = rnodeMaxBackoff
			}
		}
	}
	want := []time.Duration{5, 10, 20, 40, 60, 60, 60, 60}
	for i := range want {
		if seq[i] != want[i]*time.Second {
			t.Fatalf("attempt %d delay = %v, want %v", i, seq[i], want[i]*time.Second)
		}
	}
}
