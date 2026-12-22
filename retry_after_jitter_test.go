package driftstack

import (
	"testing"
	"time"
)

// A Retry-After wait gets up to 100 ms of jitter on top, never less than asked, as in the
// TypeScript SDK and the MCP bridge: clients that got the same hint must not all wake in the
// same millisecond and hit the limit again together.
func TestRetryAfterWaitIsJitteredAndNeverShort(t *testing.T) {
	cfg := DefaultRetry()
	seen := map[time.Duration]bool{}
	for i := 0; i < 200; i++ {
		d := nextDelay(cfg, cfg.BackoffMultiplier, 0, 2*time.Second)
		if d < 2*time.Second || d >= 2*time.Second+100*time.Millisecond {
			t.Fatalf("delay %v outside [2s, 2.1s)", d)
		}
		seen[d] = true
	}
	if len(seen) < 2 {
		t.Fatalf("200 waits for the same hint were all %v: no jitter", 2*time.Second)
	}
	// The cap still holds the hint itself; the jitter rides on the capped value.
	for i := 0; i < 50; i++ {
		d := nextDelay(cfg, cfg.BackoffMultiplier, 0, time.Hour)
		if d < cfg.MaxDelay || d >= cfg.MaxDelay+100*time.Millisecond {
			t.Fatalf("capped delay %v outside [%v, %v+100ms)", d, cfg.MaxDelay, cfg.MaxDelay)
		}
	}
}
