package driftstack

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The API can hold a start until the browser is up and ends any plain request
// after 60 seconds. A client that gave up at 30 turned a slow start into an
// error while the session opened all the same. So the four calls that start a
// browser may take 75 seconds, unless the customer set a limit: that one holds
// for a start too.

type timedCall func(context.Context, *Client) error

var callsThatStartABrowser = map[string]timedCall{
	"Sessions.Create": func(ctx context.Context, c *Client) error {
		_, err := c.Sessions.Create(ctx, nil)
		return err
	},
	"AgentSessions.Create": func(ctx context.Context, c *Client) error {
		_, err := c.AgentSessions.Create(ctx, nil, nil)
		return err
	},
	"AgentSessions.Reopen": func(ctx context.Context, c *Client) error {
		_, err := c.AgentSessions.Reopen(ctx, "agt_1", nil)
		return err
	},
	"Profiles.Launch": func(ctx context.Context, c *Client) error {
		_, err := c.Profiles.Launch(ctx, "prof_1", nil)
		return err
	},
}

// Neighbours of the four on the same routes: they start nothing.
var callsThatStartNone = map[string]timedCall{
	"Sessions.List": func(ctx context.Context, c *Client) error {
		_, err := c.Sessions.List(ctx, nil)
		return err
	},
	"AgentSessions.List": func(ctx context.Context, c *Client) error {
		_, err := c.AgentSessions.List(ctx, nil)
		return err
	},
	"AgentSessions.Resume": func(ctx context.Context, c *Client) error {
		_, err := c.AgentSessions.Resume(ctx, "agt_1", nil)
		return err
	},
	"Profiles.Create": func(ctx context.Context, c *Client) error {
		_, err := c.Profiles.Create(ctx, &CreateProfileRequest{Name: "Shop"})
		return err
	},
	"Profiles.Clone": func(ctx context.Context, c *Client) error {
		_, err := c.Profiles.Clone(ctx, "prof_1", &CloneProfileRequest{})
		return err
	},
}

// deadlineReader answers every request with {} and notes how long it was given;
// zero stands for no limit at all.
type deadlineReader struct{ given time.Duration }

func (d *deadlineReader) RoundTrip(r *http.Request) (*http.Response, error) {
	d.given = 0
	if at, ok := r.Context().Deadline(); ok {
		d.given = time.Until(at)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    r,
	}, nil
}

// timeGiven makes one call through a client of ours and returns the limit its
// request carried, to the next full five seconds (a slow test host eats some).
func timeGiven(t *testing.T, call timedCall, opts ...Option) time.Duration {
	t.Helper()
	seen := &deadlineReader{given: -1}
	client := New("ds_test_key", append([]Option{WithBaseURL("http://api.test")}, opts...)...)
	client.http.Transport = seen
	if err := call(context.Background(), client); err != nil {
		t.Fatal(err)
	}
	if seen.given <= 0 {
		return seen.given
	}
	return (seen.given + 5*time.Second - 1).Truncate(5 * time.Second)
}

func TestStartTimeout_ACallThatStartsABrowserMayTake75Seconds(t *testing.T) {
	t.Parallel()
	for name, call := range callsThatStartABrowser {
		if got := timeGiven(t, call); got != 75*time.Second {
			t.Errorf("%s was given %s, want 75s", name, got)
		}
	}
	for name, call := range callsThatStartNone {
		if got := timeGiven(t, call); got != DefaultTimeout {
			t.Errorf("%s was given %s, want %s", name, got, DefaultTimeout)
		}
	}
}

func TestStartTimeout_ALimitOfTheCustomerHoldsForAStartToo(t *testing.T) {
	t.Parallel()
	for name, call := range callsThatStartABrowser {
		// 30 seconds written by hand are the customer's own, though it is our default too.
		for _, own := range []time.Duration{5 * time.Second, DefaultTimeout, 2 * time.Minute} {
			if got := timeGiven(t, call, WithTimeout(own)); got != own {
				t.Errorf("%s with WithTimeout(%s) was given %s", name, own, got)
			}
		}
		if got := timeGiven(t, call, WithHTTPClient(&http.Client{})); got != 0 {
			t.Errorf("%s with a client of the customer's own was given %s, want no limit of ours", name, got)
		}
	}
}
