package driftstack

// Transcript carries on across a server hand-over. While the service deploys it
// closes every open transcript stream with transcript.error code "shutdown"; the
// reader comes back to the new instance from the last entry it saw, so the
// caller sees one unbroken stream. These tests replace the wait, so they do not
// run in parallel.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"
)

func handoverEntry(i int) string {
	return fmt.Sprintf("id: %d\nevent: transcript.entry\ndata: {\"index\":%d,\"entry\":{\"role\":\"user\",\"body\":\"m%d\",\"at\":\"2026-12-06T00:00:00Z\"}}\n\n", i, i, i)
}

const (
	handoverShutdown = "retry: 3000\n\nevent: transcript.error\ndata: {\"code\":\"shutdown\"}\n\n"
	handoverStalled  = "event: transcript.error\ndata: {\"code\":\"stalled\",\"detail\":\"slow reader\"}\n\n"
)

// serveBodies answers call n with bodies[n] (the last body repeats) and records
// the Last-Event-ID of every call.
func serveBodies(t *testing.T, bodies []string) (*Client, func() []string) {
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
		w.Header().Set("content-type", "text/event-stream")
		_, _ = w.Write([]byte(bodies[n]))
	})
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}
}

func noWait(t *testing.T) *[]time.Duration {
	t.Helper()
	var waits []time.Duration
	old := transcriptHandoffWait
	transcriptHandoffWait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	t.Cleanup(func() { transcriptHandoffWait = old })
	return &waits
}

func readAll(client *Client, opts *TranscriptOptions) ([]int, error) {
	var seen []int
	err := client.AgentSessions.Transcript(context.Background(), "agt_1", opts, func(e AgentTranscriptEvent) (bool, error) {
		seen = append(seen, e.Index)
		return true, nil
	})
	return seen, err
}

func TestAShutdownCarriesOnFromTheLastIndexUnbroken(t *testing.T) {
	waits := noWait(t)
	client, sent := serveBodies(t, []string{handoverEntry(0) + handoverEntry(1) + handoverShutdown, handoverEntry(2) + handoverEntry(3)})
	seen, err := readAll(client, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []int{0, 1, 2, 3}) {
		t.Errorf("seen=%v", seen)
	}
	if !reflect.DeepEqual(sent(), []string{"", "1"}) {
		t.Errorf("Last-Event-ID sent=%v", sent())
	}
	if len(*waits) != 1 || (*waits)[0] < time.Second || (*waits)[0] > 10*time.Second {
		t.Errorf("waits=%v: want one wait of 1 to 10 seconds", *waits)
	}
}

func TestTheCallersOwnLastEventIDIsSentOnTheFirstCall(t *testing.T) {
	noWait(t)
	client, sent := serveBodies(t, []string{handoverEntry(5) + handoverShutdown, handoverEntry(6)})
	four := 4
	seen, err := readAll(client, &TranscriptOptions{LastEventID: &four})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, []int{5, 6}) || !reflect.DeepEqual(sent(), []string{"4", "5"}) {
		t.Errorf("seen=%v sent=%v", seen, sent())
	}
}

func TestAnyOtherTranscriptErrorStillEndsTheCall(t *testing.T) {
	noWait(t)
	client, sent := serveBodies(t, []string{handoverEntry(0) + handoverStalled, handoverEntry(1)})
	seen, err := readAll(client, nil)
	var transport *TransportError
	if !errors.As(err, &transport) {
		t.Fatalf("err=%v, want a *TransportError", err)
	}
	if !reflect.DeepEqual(seen, []int{0}) || len(sent()) != 1 {
		t.Errorf("seen=%v calls=%d", seen, len(sent()))
	}
}

func TestDisableShutdownReconnectReturnsTheShutdown(t *testing.T) {
	noWait(t)
	client, sent := serveBodies(t, []string{handoverEntry(0) + handoverShutdown, handoverEntry(1)})
	seen, err := readAll(client, &TranscriptOptions{DisableShutdownReconnect: true})
	var transport *TransportError
	if !errors.As(err, &transport) {
		t.Fatalf("err=%v, want a *TransportError", err)
	}
	if !reflect.DeepEqual(seen, []int{0}) || len(sent()) != 1 {
		t.Errorf("seen=%v calls=%d", seen, len(sent()))
	}
}

func TestHandoversThatKeepRepeatingEndWithTheErrorNotALoop(t *testing.T) {
	noWait(t)
	client, sent := serveBodies(t, []string{handoverShutdown})
	_, err := readAll(client, nil)
	var transport *TransportError
	if !errors.As(err, &transport) {
		t.Fatalf("err=%v, want a *TransportError", err)
	}
	if got := len(sent()); got != TranscriptHandoffMaxReconnects+1 {
		t.Errorf("calls=%d, want %d", got, TranscriptHandoffMaxReconnects+1)
	}
}

func TestTheCountStartsAgainWhenAnEntryArrivesBetweenHandovers(t *testing.T) {
	noWait(t)
	n := TranscriptHandoffMaxReconnects + 2
	var bodies []string
	want := make([]int, 0, n+1)
	for i := 0; i < n; i++ {
		bodies = append(bodies, handoverEntry(i)+handoverShutdown)
		want = append(want, i)
	}
	bodies = append(bodies, handoverEntry(n))
	want = append(want, n)
	client, _ := serveBodies(t, bodies)
	seen, err := readAll(client, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("seen=%v want %v", seen, want)
	}
}

func TestADeadlineTooNearForTheWaitEndsWithTheError(t *testing.T) {
	noWait(t)
	client, sent := serveBodies(t, []string{handoverEntry(0) + handoverShutdown, handoverEntry(1)})
	seen, err := readAll(client, &TranscriptOptions{Timeout: 500 * time.Millisecond})
	var transport *TransportError
	if !errors.As(err, &transport) {
		t.Fatalf("err=%v, want a *TransportError", err)
	}
	if !reflect.DeepEqual(seen, []int{0}) || len(sent()) != 1 {
		t.Errorf("seen=%v calls=%d", seen, len(sent()))
	}
}
