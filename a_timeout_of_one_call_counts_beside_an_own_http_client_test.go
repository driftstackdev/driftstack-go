package driftstack

// A Timeout given for one streamed call counts beside a caller's own http client too. WithHTTPClient steps the SDK's
// DEFAULT limits back; it used to drop the limit of the single call with them, so such a call had no end. (SRV-59258)

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

var errSeen = errors.New("seen")

// limits is an http client that sends nothing: it keeps how long the request was given.
type limits struct {
	left time.Duration
	any  bool
}

func (l *limits) RoundTrip(req *http.Request) (*http.Response, error) {
	deadline, ok := req.Context().Deadline()
	l.any, l.left = ok, time.Until(deadline)
	return nil, errSeen
}

func TestATimeoutOfOneCallCountsBesideAnOwnHTTPClient(t *testing.T) {
	t.Parallel()
	const given = 5 * time.Minute
	calls := map[string]func(*Client, time.Duration) error{
		"Message": func(c *Client, d time.Duration) error {
			_, err := c.AgentSessions.Message(context.Background(), "agt_1", "hello", &MessageOptions{Timeout: d})
			return err
		},
		"RunSteps": func(c *Client, d time.Duration) error {
			_, err := c.AgentSessions.RunSteps(context.Background(), "agt_1", []AgentIntent{{Kind: "extract", Selector: "h1"}}, &RunStepsOptions{Timeout: d})
			return err
		},
		"Transcript": func(c *Client, d time.Duration) error {
			return c.AgentSessions.Transcript(context.Background(), "agt_1", &TranscriptOptions{Timeout: d, DisableShutdownReconnect: true},
				func(AgentTranscriptEvent) (bool, error) { return true, nil })
		},
	}
	for name, call := range calls {
		own := &limits{}
		if err := call(New("ds_test_key", WithHTTPClient(&http.Client{Transport: own})), given); err == nil {
			t.Fatalf("%s: no error, the transport sends nothing", name)
		}
		if !own.any || own.left > given || own.left < given-time.Minute {
			t.Errorf("%s: a limit=%v of %v, want the %v given for the call", name, own.any, own.left, given)
		}

		// CONTROL: without one the caller's client owns its timeouts, as WithHTTPClient says.
		own = &limits{}
		if err := call(New("ds_test_key", WithHTTPClient(&http.Client{Transport: own})), 0); err == nil {
			t.Fatalf("%s: no error, the transport sends nothing", name)
		}
		if own.any {
			t.Errorf("%s: a limit of %v that nobody gave", name, own.left)
		}
	}
}
