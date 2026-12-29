package driftstack

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// Refused trims arrive as HTTP 200 "unavailable" with blocked:true; callers
// must distinguish them from a benign "nothing to clear" without breaking
// existing wire output or == comparability.
func TestProfiles_Trim_BlockedRefusal(t *testing.T) {
	t.Parallel()
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/profiles/prof_src/trim" || r.Method != "POST" {
			t.Errorf("unexpected: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"status":"unavailable","reason":"profile is in use","blocked":true}`))
	})
	got, err := client.Profiles.Trim(context.Background(), "prof_src")
	if err != nil {
		t.Fatal(err)
	}
	want := TrimProfileResponse{
		Status:  "unavailable",
		Reason:  "profile is in use",
		Blocked: true,
	}
	if *got != want {
		t.Errorf("got %+v, want %+v", *got, want)
	}
}

func TestProfiles_Trim_UnavailableWithoutBlocked(t *testing.T) {
	t.Parallel()
	const wire = `{"status":"unavailable","reason":"nothing to clear"}`
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(wire))
	})
	got, err := client.Profiles.Trim(context.Background(), "prof_src")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "unavailable" || got.Reason != "nothing to clear" || got.Blocked {
		t.Errorf("got %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != wire {
		t.Errorf("re-encoded=%s, want %s", raw, wire)
	}
}

func TestProfiles_Trim_OkUnchangedAndOmitsBlocked(t *testing.T) {
	t.Parallel()
	const wire = `{"status":"ok","size_bytes":4000,"bytes_reclaimed":6000}`
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(wire))
	})
	got, err := client.Profiles.Trim(context.Background(), "prof_src")
	if err != nil {
		t.Fatal(err)
	}
	want := TrimProfileResponse{
		Status:         "ok",
		SizeBytes:      4000,
		BytesReclaimed: 6000,
	}
	if *got != want {
		t.Errorf("got %+v, want %+v", *got, want)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != wire {
		t.Errorf("re-encoded=%s, want %s", raw, wire)
	}
}
