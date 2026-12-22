package driftstack

import (
	"math"
	"testing"
	"time"
)

// A long retry run must keep backing off. nextDelay grows InitialDelay by the
// multiplier once per attempt; past the int64 range, converting that float64 to
// a Duration is implementation-defined (negative on amd64), and a negative cap
// read as "no delay": every later retry fired at once. The cap is now applied
// while the value is still a float64, and a multiplier that is not a finite
// positive number reads as the default.

// sampleDelays draws n delays and fails on any outside [0, max); it reports
// whether any was above zero (a zero is a legal draw, fifty in a row is not).
func sampleDelays(t *testing.T, cfg RetryConfig, bm float64, attempt int) bool {
	t.Helper()
	positive := false
	for i := 0; i < 50; i++ {
		d := nextDelay(cfg, bm, attempt, 0)
		if d < 0 || d >= cfg.MaxDelay {
			t.Fatalf("bm %v attempt %d: delay %v is outside [0, %v)", bm, attempt, d, cfg.MaxDelay)
		}
		if d > 0 {
			positive = true
		}
	}
	return positive
}

func TestNextDelayKeepsBackingOff(t *testing.T) {
	t.Parallel()
	cfg := DefaultRetry()
	for _, attempt := range []int{10, 64, 200, 2000} {
		if !sampleDelays(t, cfg, 2.0, attempt) {
			t.Fatalf("attempt %d: fifty delays in a row were zero: no backoff at all", attempt)
		}
	}
}

func TestNextDelayBadMultiplier(t *testing.T) {
	t.Parallel()
	cfg := DefaultRetry()
	for _, bm := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e300} {
		if !sampleDelays(t, cfg, bm, 3) {
			t.Fatalf("bm %v: fifty delays in a row were zero: no backoff at all", bm)
		}
	}
}

func TestNextDelayHugeMaxDelay(t *testing.T) {
	t.Parallel()
	cfg := DefaultRetry()
	cfg.MaxDelay = time.Duration(math.MaxInt64)
	for _, attempt := range []int{70, 500} {
		if !sampleDelays(t, cfg, 2.0, attempt) {
			t.Fatalf("attempt %d: fifty delays in a row were zero: no backoff at all", attempt)
		}
	}
}

func TestNextDelayEarlyAttempts(t *testing.T) {
	t.Parallel()
	// NEGATIVE CONTROL: below the cap the backoff is unchanged: attempt 2 of the defaults draws
	// from [0, 200ms * 2^2) = [0, 800ms).
	cfg := DefaultRetry()
	for i := 0; i < 50; i++ {
		if d := nextDelay(cfg, 2.0, 2, 0); d < 0 || d >= 800*time.Millisecond {
			t.Fatalf("attempt 2: delay %v is outside [0, 800ms)", d)
		}
	}
}
