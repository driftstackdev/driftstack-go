package driftstack

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"time"
)

// RetryConfig tunes the exponential-backoff retry loop.
type RetryConfig struct {
	// MaxRetries is the number of additional attempts after the first
	// failure. 3 means up to 4 total tries.
	MaxRetries int
	// InitialDelay is the base for the exponential backoff. The actual
	// sleep is uniformly random in [0, InitialDelay * 2^attempt],
	// capped at MaxDelay.
	InitialDelay time.Duration
	// MaxDelay caps any single sleep — prevents pathological cases
	// from compounding past a sensible ceiling.
	MaxDelay time.Duration
	// BackoffMultiplier is the exponential-backoff base. Default 2.0.
	BackoffMultiplier float64
	// Disabled turns the retry loop off entirely.
	Disabled bool
}

// DefaultRetry returns the policy used when the caller doesn't pass
// one. Matches the TS + Python SDKs: 3 retries, 200ms-10s window.
func DefaultRetry() RetryConfig {
	return RetryConfig{
		MaxRetries:        3,
		InitialDelay:      200 * time.Millisecond,
		MaxDelay:          10 * time.Second,
		BackoffMultiplier: 2.0,
	}
}

// withRetry runs fn with retries per cfg, for every error IsRetryable accepts;
// every other typed Driftstack error propagates immediately. Honours Retry-After
// when the error is a RateLimitError. Any other wait the server asks for
// (SessionNotReadyError, MaintenanceError, a problem's `retry_after_seconds`)
// is honoured the same way; see retryAfterFromErr.
//
// ctx cancellation aborts the retry loop between attempts —
// long-running attempts are cancelled by the inner fn. A wait that would
// pass ctx's deadline is not begun: no attempt could follow it, so the last
// error is returned at once — the server's own answer, with the wait it asked
// for, not context.DeadlineExceeded. (Transcript keeps the same rule.)
func withRetry(ctx context.Context, cfg RetryConfig, fn func() error) error {
	if cfg.Disabled {
		return fn()
	}

	bm := cfg.BackoffMultiplier
	if bm <= 0 {
		bm = 2.0
	}

	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		if !isRetryable(err) {
			return err
		}
		if attempt >= cfg.MaxRetries {
			return err
		}

		// The deadline, or the caller's cancel, came during the attempt itself.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		sleep := nextDelay(cfg, bm, attempt, retryAfterFromErr(err))
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Add(sleep).Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(sleep):
		}
	}
}

// isRetryable returns true for transient errors that the loop should
// re-attempt. Delegates to the public IsRetryable so the built-in retry loop stays
// in lockstep with it (the problem's own `retryable` flag first, then TransportError,
// InternalError/5xx, RateLimitError, SessionNotReadyError, MaintenanceError). These
// had DRIFTED: the loop omitted InternalError, so 5xx were never retried — unlike the
// TypeScript SDK (and contrary to this SDK's own IsRetryable contract).
func isRetryable(err error) bool {
	return IsRetryable(err)
}

// retryAfterFromErr is the wait the server asked for before sending again, or
// 0 when it asked for none: a RateLimitError's, SessionNotReadyError's or
// MaintenanceError's RetryAfterSeconds, else any other problem's
// `retry_after_seconds` (a retryable 503 FeatureUnavailableError carries one).
// Matches the TypeScript and Python SDKs. nextDelay caps it at MaxDelay.
func retryAfterFromErr(err error) time.Duration {
	var r *RateLimitError
	if errors.As(err, &r) && r.RetryAfterSeconds > 0 {
		return time.Duration(r.RetryAfterSeconds) * time.Second
	}
	var notReady *SessionNotReadyError
	if errors.As(err, &notReady) && notReady.RetryAfterSeconds > 0 {
		return time.Duration(notReady.RetryAfterSeconds) * time.Second
	}
	var maintenance *MaintenanceError
	if errors.As(err, &maintenance) && maintenance.RetryAfterSeconds > 0 {
		return time.Duration(maintenance.RetryAfterSeconds) * time.Second
	}
	var pc problemCarrier
	if errors.As(err, &pc) {
		// JSON numbers decode as float64. A day is far past any MaxDelay;
		// bounding it first keeps the conversion in range.
		if seconds, ok := pc.problemDoc()["retry_after_seconds"].(float64); ok && seconds > 0 {
			if seconds > 86400 {
				seconds = 86400
			}
			return time.Duration(seconds * float64(time.Second))
		}
	}
	return 0
}

// retryAfterJitter is the most extra wait put on a server's Retry-After (the same window as
// sdk-typescript and sdk-python).
const retryAfterJitter = 100 * time.Millisecond

func nextDelay(cfg RetryConfig, bm float64, attempt int, retryAfter time.Duration) time.Duration {
	// A partial RetryConfig (e.g. WithRetry setting only MaxRetries) leaves
	// InitialDelay / MaxDelay / BackoffMultiplier at zero, which makes the backoff
	// below return 0 for every attempt — zero-delay retry hammering. Floor each to
	// the default so a partial config still backs off (audit 2026-09-08). cfg is by
	// value, so this never mutates the caller's policy.
	def := DefaultRetry()
	if cfg.InitialDelay <= 0 {
		cfg.InitialDelay = def.InitialDelay
	}
	if cfg.MaxDelay <= 0 {
		cfg.MaxDelay = def.MaxDelay
	}
	if bm <= 0 || math.IsNaN(bm) || math.IsInf(bm, 0) {
		bm = def.BackoffMultiplier
	}
	if retryAfter > 0 {
		if retryAfter > cfg.MaxDelay {
			retryAfter = cfg.MaxDelay
		}
		// Up to retryAfterJitter on top, never less than asked: clients that got the same
		// hint must not all wake in the same millisecond and hit the limit again together.
		// sdk-typescript and sdk-python add the same window.
		return retryAfter + time.Duration(rand.Int63n(int64(retryAfterJitter)))
	}
	// Exponential backoff with full jitter: rand(0, base * bm^attempt),
	// capped at MaxDelay. The cap is applied while the value is still a
	// float64: past the int64 range a float64 to Duration conversion is
	// implementation-defined (negative on amd64), which read as "no delay" and
	// retried with no backoff at all once the attempt count grew.
	maxDelay := float64(cfg.MaxDelay)
	capF := float64(cfg.InitialDelay)
	for i := 0; i < attempt && capF < maxDelay; i++ {
		capF *= bm
	}
	cap := cfg.MaxDelay
	if capF < maxDelay {
		cap = time.Duration(capF)
	}
	if cap > cfg.MaxDelay {
		cap = cfg.MaxDelay
	}
	if cap <= 0 {
		return 0
	}
	// Use rand.Int63n with crypto-safe-enough seed; jitter doesn't
	// need crypto-grade randomness.
	return time.Duration(rand.Int63n(int64(cap)))
}
