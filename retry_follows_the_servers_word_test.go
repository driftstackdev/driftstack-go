package driftstack

import (
	"context"
	"testing"
	"time"
)

// The server marks some refusals with a boolean `retryable` (and often a
// `retry_after_seconds`). The TypeScript, Python and Go SDKs all take that
// word over their own per-type default, and all wait the time it asks for.

func TestIsRetryableTakesTheServersYesOnA503FeatureUnavailable(t *testing.T) {
	t.Parallel()
	// No machine could take the session just then; nothing was created.
	body := []byte(`{"type":"https://errors.driftstack.dev/feature-unavailable","title":"Feature unavailable","status":503,"code":"dispatch_no_live_node","retryable":true,"retry_after_seconds":30}`)
	err := errorFromResponse(503, body, "30")
	if _, ok := err.(*FeatureUnavailableError); !ok {
		t.Fatalf("expected *FeatureUnavailableError, got %T", err)
	}
	if !IsRetryable(err) {
		t.Error("the server said retryable: true")
	}
	if got := retryAfterFromErr(err); got != 30*time.Second {
		t.Errorf("retryAfterFromErr=%v, want 30s", got)
	}
}

func TestIsRetryableTakesTheServersNoOverTheTypeDefault(t *testing.T) {
	t.Parallel()
	body := []byte(`{"type":"https://errors.driftstack.dev/session-not-ready","title":"Session not ready","status":409,"retryable":false}`)
	err := errorFromResponse(409, body, "")
	if IsRetryable(err) {
		t.Error("the server said retryable: false")
	}
}

func TestIsRetryableWithoutTheFlagKeepsTheTypeDefault(t *testing.T) {
	t.Parallel()
	feature := errorFromResponse(503, []byte(`{"type":"https://errors.driftstack.dev/feature-unavailable","title":"Feature unavailable","status":503}`), "")
	if IsRetryable(feature) {
		t.Error("a feature-unavailable without the flag stays non-retryable")
	}
	rate := errorFromResponse(429, []byte(`{"type":"https://errors.driftstack.dev/rate-limited","title":"Too many requests","status":429}`), "")
	if !IsRetryable(rate) {
		t.Error("a rate limit without the flag stays retryable")
	}
}

func TestRetryAfterFromErrReadsEveryWaitTheServerSends(t *testing.T) {
	t.Parallel()
	notReady := errorFromResponse(409, []byte(`{"type":"https://errors.driftstack.dev/session-not-ready","title":"Session not ready","status":409,"retryable":true,"retry_after_seconds":5}`), "5")
	if got := retryAfterFromErr(notReady); got != 5*time.Second {
		t.Errorf("session-not-ready wait=%v, want 5s", got)
	}
	maint := errorFromResponse(503, []byte(`{"type":"https://errors.driftstack.dev/maintenance","title":"Maintenance","status":503,"retryable":true,"retry_after_seconds":1200}`), "1200")
	if got := retryAfterFromErr(maint); got != 1200*time.Second {
		t.Errorf("maintenance wait=%v, want 1200s", got)
	}
	none := errorFromResponse(500, []byte(`{"type":"https://errors.driftstack.dev/internal","title":"Internal","status":500}`), "")
	if got := retryAfterFromErr(none); got != 0 {
		t.Errorf("no wait asked, got %v", got)
	}
	huge := errorFromResponse(503, []byte(`{"type":"https://errors.driftstack.dev/feature-unavailable","title":"Feature unavailable","status":503,"retryable":true,"retry_after_seconds":1e300}`), "")
	if got := retryAfterFromErr(huge); got != 86400*time.Second {
		t.Errorf("an absurd wait is bounded to a day, got %v", got)
	}
}

func TestWithRetryRetriesARetryableFeatureUnavailable(t *testing.T) {
	t.Parallel()
	// The server's wait (30s) is capped at MaxDelay, so the test stays fast.
	cfg := RetryConfig{MaxRetries: 2, InitialDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond}
	body := []byte(`{"type":"https://errors.driftstack.dev/feature-unavailable","title":"Feature unavailable","status":503,"retryable":true,"retry_after_seconds":30}`)
	calls := 0
	err := withRetry(context.Background(), cfg, func() error {
		calls++
		if calls < 2 {
			return errorFromResponse(503, body, "30")
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("got err=%v calls=%d, want nil/2", err, calls)
	}
}

func TestWithRetryStopsAtTheServersNo(t *testing.T) {
	t.Parallel()
	cfg := RetryConfig{MaxRetries: 3, InitialDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond}
	body := []byte(`{"type":"https://errors.driftstack.dev/maintenance","title":"Maintenance","status":503,"retryable":false}`)
	calls := 0
	err := withRetry(context.Background(), cfg, func() error {
		calls++
		return errorFromResponse(503, body, "")
	})
	if err == nil || calls != 1 {
		t.Fatalf("got err=%v calls=%d, want an error after 1 call", err, calls)
	}
}
