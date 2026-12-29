package driftstack

// A client of the caller's own, given with WithHTTPClient, follows no redirect, as the SDK's own client does not: Go carries
// the caller's AI key and the Idempotency-Key along to another host. The caller's own rule counts when there is one, and the
// caller's client itself is never changed. (SRV-59259)

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// elsewhere is an API that sends every call on to another host, and that host: it counts what comes to it.
type elsewhere struct {
	api      *httptest.Server
	arrived  atomic.Int32
	withKeys atomic.Int32
}

func sendsOn(t *testing.T) *elsewhere {
	t.Helper()
	e := &elsewhere{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.arrived.Add(1)
		if r.Header.Get("x-byok-anthropic-api-key") != "" || r.Header.Get("Idempotency-Key") != "" {
			e.withKeys.Add(1)
		}
		w.WriteHeader(http.StatusTeapot)
	}))
	t.Cleanup(other.Close)
	e.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(e.api.Close)
	return e
}

// message is a call that carries both keys. It ends in an error either way: a redirect is no answer, and neither is a teapot.
func message(t *testing.T, e *elsewhere, opts ...Option) {
	t.Helper()
	opts = append(opts, WithBaseURL(e.api.URL), WithRetry(RetryConfig{}))
	_, err := New("ds_test_key", opts...).AgentSessions.Message(context.Background(), "agt_1", "hello",
		&MessageOptions{ByokAPIKey: "made-up-key", IdempotencyKey: "made-up-once"})
	if err == nil {
		t.Fatal("no error")
	}
}

func TestAnOwnHTTPClientFollowsNoRedirect(t *testing.T) {
	t.Parallel()

	given := map[string]*http.Client{
		"a plain one":          {},
		"one with a transport": {Transport: &http.Transport{}},
	}
	for name, own := range given {
		e := sendsOn(t)
		message(t, e, WithHTTPClient(own))
		if got := e.arrived.Load(); got != 0 {
			t.Errorf("%s: %d calls came to the other host, %d with a key, want none", name, got, e.withKeys.Load())
		}
		if own.CheckRedirect != nil {
			t.Errorf("%s: the caller's own client was changed", name)
		}
	}
}

func TestTheRuleOfAnOwnHTTPClientCounts(t *testing.T) {
	t.Parallel()

	// CONTROL: a caller who says so is followed, and is asked.
	asked := 0
	own := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		asked++
		return nil
	}}
	e := sendsOn(t)
	message(t, e, WithHTTPClient(own))
	if got := e.arrived.Load(); got != 1 || asked != 1 {
		t.Errorf("%d calls arrived, the rule was asked %d times, want one and one", got, asked)
	}

	// CONTROL: without a client of the caller's nothing is followed, as before; nor with nil in its place.
	for name, opts := range map[string][]Option{"none": nil, "nil": {WithHTTPClient(nil)}} {
		e := sendsOn(t)
		message(t, e, opts...)
		if got := e.arrived.Load(); got != 0 {
			t.Errorf("%s: %d calls came to the other host, want none", name, got)
		}
	}
}
