package driftstack

// After a hand-over, Transcript reconnects to the new instance. That reconnect
// can be answered 429 with a Retry-After (a reader still replaying an old
// history, at a moment when many readers come back together). The reader waits
// as told and carries on from the last entry, within the same reconnect budget
// and deadline. The caller's own first call still returns the 429 as before.
// These tests replace the wait, so they do not run in parallel.

import (
	"errors"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"
)

const reconnectBusy = "busy"

// serveOrBusy answers call n with bodies[n] (the last body repeats); a body of
// reconnectBusy is a 429 with Retry-After 5. It records every Last-Event-ID.
func serveOrBusy(t *testing.T, bodies []string) (*Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var sent []string
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n := len(sent)
		sent = append(sent, r.Header.Get("Last-Event-ID"))
		mu.Unlock()
		if n >= len(bodies) {
			n = len(bodies) - 1
		}
		if bodies[n] == reconnectBusy {
			w.Header().Set("content-type", "application/problem+json")
			w.Header().Set("retry-after", "5")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"type":"https://errors.driftstack.dev/rate-limited","title":"Too Many Requests","status":429,"detail":"Transcript replays are busy."}`))
			return
		}
		w.Header().Set("content-type", "text/event-stream")
		_, _ = w.Write([]byte(bodies[n]))
	})
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}
}

func TestAReconnectToldToWaitWaitsAndCarriesOn(t *testing.T) {
	waits := noWait(t)
	client, sent := serveOrBusy(t, []string{handoverEntry(0) + handoverEntry(1) + handoverShutdown, reconnectBusy, handoverEntry(2)})
	seen, err := readAll(client, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []int{0, 1, 2}) {
		t.Errorf("seen=%v", seen)
	}
	if !reflect.DeepEqual(sent(), []string{"", "1", "1"}) {
		t.Errorf("Last-Event-ID sent=%v", sent())
	}
	if len(*waits) != 2 || (*waits)[1] != 5*time.Second {
		t.Errorf("waits=%v: want the hand-over wait, then 5s", *waits)
	}
}

func TestTheCallersOwnFirstCallAnswered429StillReturnsIt(t *testing.T) {
	noWait(t)
	client, sent := serveOrBusy(t, []string{reconnectBusy, handoverEntry(0)})
	seen, err := readAll(client, nil)
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("err=%v: want *RateLimitError", err)
	}
	if len(seen) != 0 || len(sent()) != 1 {
		t.Errorf("seen=%v sent=%v: want no entry and one request", seen, sent())
	}
}

func TestReconnectRefusalsThatKeepComingEndWithinTheBudget(t *testing.T) {
	noWait(t)
	client, sent := serveOrBusy(t, []string{handoverEntry(0) + handoverShutdown, reconnectBusy})
	seen, err := readAll(client, nil)
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("err=%v: want *RateLimitError", err)
	}
	if !reflect.DeepEqual(seen, []int{0}) {
		t.Errorf("seen=%v", seen)
	}
	if got := len(sent()); got != TranscriptHandoffMaxReconnects+1 {
		t.Errorf("requests=%d: want %d", got, TranscriptHandoffMaxReconnects+1)
	}
}

func TestAReconnectToldToWaitPastTheTimeoutReturnsTheRateLimitError(t *testing.T) {
	noWait(t)
	client, _ := serveOrBusy(t, []string{handoverEntry(0) + handoverShutdown, reconnectBusy, handoverEntry(1)})
	// 11s: the hand-over wait (at most 10s) always fits; the faked waits take
	// no time, so the 5s the reconnect is told also fits. 4s does not.
	seen, err := readAll(client, &TranscriptOptions{Timeout: 11 * time.Second})
	if err != nil || !reflect.DeepEqual(seen, []int{0, 1}) {
		t.Fatalf("seen=%v err=%v: want [0 1] and no error", seen, err)
	}
	client2, sent2 := serveOrBusy(t, []string{handoverEntry(0) + handoverShutdown, reconnectBusy, handoverEntry(1)})
	seen2, err2 := readAll(client2, &TranscriptOptions{Timeout: 4 * time.Second})
	var rl *RateLimitError
	// The hand-over wait itself may not fit in 4s (1 to 10s): then the
	// shutdown error ends it at the first request. Either way no wait passes
	// the limit, and the 5s refusal is never waited out.
	if errors.As(err2, &rl) {
		if len(sent2()) != 2 {
			t.Errorf("requests=%d: want 2", len(sent2()))
		}
	} else if err2 == nil || len(sent2()) != 1 {
		t.Errorf("err=%v requests=%d", err2, len(sent2()))
	}
	if !reflect.DeepEqual(seen2, []int{0}) {
		t.Errorf("seen=%v", seen2)
	}
}
