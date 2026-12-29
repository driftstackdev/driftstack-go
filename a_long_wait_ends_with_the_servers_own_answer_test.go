package driftstack

// A long wait ends with the server's own answer. The deadline of a call lies round its whole retry loop, and a wait
// the server asked for is never cut below ten seconds: three of them always passed the default thirty seconds, so the
// caller got context.DeadlineExceeded and lost the *RateLimitError with the wait in it. (SRV-59258)

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAWaitPastTheDeadlineReturnsTheServersAnswerAtOnce(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]error{
		"429": &RateLimitError{RetryAfterSeconds: 42},
		"503": &MaintenanceError{RetryAfterSeconds: 42},
		"409": &SessionNotReadyError{RetryAfterSeconds: 42},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		calls := 0
		start := time.Now()
		err := withRetry(ctx, DefaultRetry(), func() error {
			calls++
			return answer
		})
		cancel()
		if err != answer {
			t.Errorf("%s: err=%v, want the server's own answer", name, err)
		}
		if calls != 1 {
			t.Errorf("%s: %d calls, want 1: no attempt fits behind the wait", name, calls)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s: returned after %v, want at once", name, took)
		}
	}
}

func TestTheClientsOwnLimitGivesTheRateLimitErrorToo(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Retry-After", "42")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"type":"https://errors.driftstack.dev/rate-limited","title":"Too many requests","status":429,"retry_after_seconds":42}`)
	}))
	defer server.Close()
	client := New("ds_test_key", WithBaseURL(server.URL), WithTimeout(3*time.Second))

	_, err := client.Profiles.Get(context.Background(), "prof_1")
	var limited *RateLimitError
	if !errors.As(err, &limited) {
		t.Fatalf("err=%v, want a *RateLimitError", err)
	}
	if limited.RetryAfterSeconds != 42 {
		t.Errorf("RetryAfterSeconds=%d, want 42", limited.RetryAfterSeconds)
	}
	if calls.Load() != 1 {
		t.Errorf("%d requests, want 1", calls.Load())
	}
}

func TestAWaitThatFitsIsStillWaited(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := 0
	cfg := RetryConfig{MaxRetries: 3, InitialDelay: time.Millisecond, MaxDelay: 20 * time.Millisecond}
	err := withRetry(ctx, cfg, func() error {
		calls++
		if calls < 3 {
			return &RateLimitError{RetryAfterSeconds: 1}
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Errorf("err=%v after %d calls, want none after 3", err, calls)
	}
}

func TestACancelOfTheCallersOwnStaysACancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	err := withRetry(ctx, DefaultRetry(), func() error { return &RateLimitError{RetryAfterSeconds: 42} })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err=%v, want context.Canceled", err)
	}
}

func TestADeadlineInsideTheAttemptStaysADeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := withRetry(ctx, DefaultRetry(), func() error {
		<-ctx.Done()
		return &TransportError{apiError: apiError{}}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err=%v, want context.DeadlineExceeded", err)
	}
}
