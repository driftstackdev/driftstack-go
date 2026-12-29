package driftstack

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func sameComparable[T comparable](a, b T) bool { return a == b }

func TestAccountProxyTestResult_LatencyMeasured(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		raw          string
		wantMs       int
		wantMeasured bool
	}{
		{"positive number", `{"ok":true,"latency_ms":42}`, 42, true},
		{"zero number", `{"ok":true,"latency_ms":0}`, 0, true},
		{"explicit null", `{"ok":true,"latency_ms":null}`, 0, false},
		{"omitted", `{"ok":true}`, 0, false},
		{"failed without timing", `{"ok":false,"reason":"timeout"}`, 0, false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got AccountProxyTestResult
			if err := json.Unmarshal([]byte(tc.raw), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			var ms int = got.LatencyMs
			if ms != tc.wantMs || got.LatencyMeasured != tc.wantMeasured {
				t.Errorf("got latency=%d measured=%v, want %d %v",
					ms, got.LatencyMeasured, tc.wantMs, tc.wantMeasured)
			}
		})
	}

	// Reusing a struct must not keep a prior measured latency.
	reused := AccountProxyTestResult{Ok: true, LatencyMs: 42, LatencyMeasured: true}
	if err := json.Unmarshal([]byte(`{"ok":true,"latency_ms":null}`), &reused); err != nil {
		t.Fatalf("unmarshal reused: %v", err)
	}
	if reused.LatencyMs != 0 || reused.LatencyMeasured {
		t.Errorf("reused kept stale latency: ms=%d measured=%v", reused.LatencyMs, reused.LatencyMeasured)
	}

	// Top-level null is a no-op, matching encoding/json for structs.
	kept := AccountProxyTestResult{Ok: true, LatencyMs: 9, LatencyMeasured: true}
	if err := json.Unmarshal([]byte(`null`), &kept); err != nil {
		t.Fatalf("unmarshal null: %v", err)
	}
	if !kept.Ok || kept.LatencyMs != 9 || !kept.LatencyMeasured {
		t.Errorf("top-level null mutated value: %+v", kept)
	}

	for _, bad := range []string{
		`{"ok":true,"latency_ms":"42"}`,
		`{"ok":true,"latency_ms":false}`,
		`{"ok":true,"latency_ms":12.5}`,
	} {
		var got AccountProxyTestResult
		if err := json.Unmarshal([]byte(bad), &got); err == nil {
			t.Errorf("expected error for %s, got %+v", bad, got)
		}
	}
}

func TestAccountProxyTestResult_ReadingsAndFullCheckFields(t *testing.T) {
	t.Parallel()
	const body = `{
		"ok": true,
		"latency_ms": null,
		"quic_measured": "h2-only",
		"quic_measured_at": "2026-10-01T00:00:00Z",
		"quic_probe": false,
		"quic_probe_at": "2026-10-01T00:01:00Z",
		"udp_probe": true,
		"udp_probe_at": "2026-10-01T00:02:00Z",
		"reachable": true,
		"auth_ok": false,
		"can_route": true,
		"udp_associate": false,
		"h2_ok": true,
		"quic_ok": false,
		"h3_decision_ok": false,
		"udp_detail": "udp refused",
		"quic_detail": "",
		"h3_decision_detail": "fell back to h2",
		"exit_ip": "198.51.100.7"
	}`

	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/account/me/proxies/apx_1/test" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	got, err := client.Egress.TestProxy(context.Background(), "apx_1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ok || got.LatencyMs != 0 || got.LatencyMeasured {
		t.Fatalf("unexpected ok/latency: %+v", got)
	}

	assertStr := func(name string, ptr *string, want string) {
		t.Helper()
		if ptr == nil || *ptr != want {
			t.Errorf("%s=%v, want %q", name, ptr, want)
		}
	}
	assertBool := func(name string, ptr *bool, want bool) {
		t.Helper()
		if ptr == nil || *ptr != want {
			t.Errorf("%s=%v, want %v", name, ptr, want)
		}
	}

	assertStr("QuicMeasured", got.QuicMeasured, "h2-only")
	assertStr("QuicMeasuredAt", got.QuicMeasuredAt, "2026-10-01T00:00:00Z")
	assertBool("QuicProbe", got.QuicProbe, false)
	assertStr("QuicProbeAt", got.QuicProbeAt, "2026-10-01T00:01:00Z")
	assertBool("UDPProbe", got.UDPProbe, true)
	assertStr("UDPProbeAt", got.UDPProbeAt, "2026-10-01T00:02:00Z")
	assertBool("Reachable", got.Reachable, true)
	assertBool("AuthOk", got.AuthOk, false)
	assertBool("CanRoute", got.CanRoute, true)
	assertBool("UDPAssociate", got.UDPAssociate, false)
	assertBool("H2Ok", got.H2Ok, true)
	assertBool("QuicOk", got.QuicOk, false)
	assertBool("H3DecisionOk", got.H3DecisionOk, false)
	assertStr("UDPDetail", got.UDPDetail, "udp refused")
	assertStr("QuicDetail", got.QuicDetail, "")
	assertStr("H3DecisionDetail", got.H3DecisionDetail, "fell back to h2")
	assertStr("ExitIP", got.ExitIP, "198.51.100.7")

	// Omitted and explicit-null readings stay nil rather than defaulting to false.
	for _, raw := range []string{
		`{"ok":true}`,
		`{"ok":true,"quic_measured":null,"quic_measured_at":null,"quic_probe":null,"quic_probe_at":null,` +
			`"udp_probe":null,"udp_probe_at":null,"reachable":null,"auth_ok":null,"can_route":null,` +
			`"udp_associate":null,"h2_ok":null,"quic_ok":null,"h3_decision_ok":null,"udp_detail":null,` +
			`"quic_detail":null,"h3_decision_detail":null,"exit_ip":null}`,
	} {
		var empty AccountProxyTestResult
		if err := json.Unmarshal([]byte(raw), &empty); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if empty.QuicMeasured != nil || empty.QuicMeasuredAt != nil ||
			empty.QuicProbe != nil || empty.QuicProbeAt != nil ||
			empty.UDPProbe != nil || empty.UDPProbeAt != nil ||
			empty.Reachable != nil || empty.AuthOk != nil || empty.CanRoute != nil ||
			empty.UDPAssociate != nil || empty.H2Ok != nil || empty.QuicOk != nil ||
			empty.H3DecisionOk != nil || empty.UDPDetail != nil || empty.QuicDetail != nil ||
			empty.H3DecisionDetail != nil || empty.ExitIP != nil {
			t.Errorf("unmeasured readings must be nil: %+v", empty)
		}
	}
}

func TestAccountProxyTestResult_KeepsComparabilityAndMarshalFormat(t *testing.T) {
	t.Parallel()
	a := AccountProxyTestResult{Ok: true, LatencyMs: 42, LatencyMeasured: true}
	b := AccountProxyTestResult{Ok: true, LatencyMs: 42, LatencyMeasured: true}
	if !sameComparable(a, b) || a != b {
		t.Fatalf("expected equal values: %+v vs %+v", a, b)
	}

	mf := "phone"
	mb := "phone"
	cr := "full"
	fpAt := "2026-10-01T00:00:00Z"
	fpUnavail := "not_captured"
	country := "US"
	tz := "America/New_York"
	obsAt := "2026-10-01T00:00:00Z"
	fullExisting := AccountProxyTestResult{
		Ok:               true,
		LatencyMs:        42,
		LatencyMeasured:  true,
		Reason:           "note",
		NotRun:           "live_session",
		InconclusiveKind: "no_answer",
		MeasuredFrom:     &mf,
		MeasuredBy:       &mb,
		CheckRan:         &cr,
		OsFingerprint: &AccountProxyOsFingerprint{
			OS:                 "linux",
			Confidence:         "high",
			Reason:             "syn",
			ObservedIP:         "198.51.100.1",
			ObservedVia:        "proxy_host",
			SingleHostVantage:  true,
			WebPortVantage:     true,
			DirectReading:      true,
			WebsiteLikeReading: true,
		},
		OsFingerprintAt:          &fpAt,
		OsFingerprintUnavailable: &fpUnavail,
		ExitObserved: &AccountProxyExitObserved{
			IP:          "198.51.100.1",
			Country:     &country,
			Timezone:    &tz,
			ObservedVia: "probe",
			ObservedAt:  &obsAt,
		},
	}

	got, err := json.Marshal(fullExisting)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	const wantExisting = `{"ok":true,"latency_ms":42,"reason":"note","not_run":"live_session",` +
		`"inconclusive_kind":"no_answer","measured_from":"phone","measured_by":"phone","check_ran":"full",` +
		`"os_fingerprint":{"os":"linux","confidence":"high","reason":"syn","observed_ip":"198.51.100.1",` +
		`"observed_via":"proxy_host","single_host_vantage":true,"web_port_vantage":true,` +
		`"direct_reading":true,"website_like_reading":true},"os_fingerprint_at":"2026-10-01T00:00:00Z",` +
		`"os_fingerprint_unavailable":"not_captured","exit_observed":{"ip":"198.51.100.1","country":"US",` +
		`"timezone":"America/New_York","observed_via":"probe","observed_at":"2026-10-01T00:00:00Z"}}`
	if string(got) != wantExisting {
		t.Errorf("marshal changed existing shape:\ngot:  %s\nwant: %s", got, wantExisting)
	}

	// LatencyMeasured never goes on the wire, even when LatencyMs is 0.
	zeroMeasured, err := json.Marshal(AccountProxyTestResult{Ok: true, LatencyMs: 0, LatencyMeasured: true})
	if err != nil {
		t.Fatalf("marshal zero: %v", err)
	}
	if string(zeroMeasured) != `{"ok":true}` {
		t.Errorf("zero measured marshalled as %s, want %s", zeroMeasured, `{"ok":true}`)
	}

	authFalse := false
	emptyDetail := ""
	withNew, err := json.Marshal(AccountProxyTestResult{
		Ok:         true,
		AuthOk:     &authFalse,
		QuicDetail: &emptyDetail,
	})
	if err != nil {
		t.Fatalf("marshal with new fields: %v", err)
	}
	if string(withNew) != `{"ok":true,"auth_ok":false,"quic_detail":""}` {
		t.Errorf("withNew marshalled as %s", withNew)
	}
}
