package driftstack

import "testing"

// isRetrySafe is the gate that decides whether a request may be transparently
// re-attempted. It is the property that duplicates a customer's resource when
// it breaks: a transient 5xx on a create is ambiguous — the request may already
// have been applied and only the response lost — so retrying an unkeyed POST
// mints a second session, a second device slot, and a second charge from one
// call the customer made once.
//
// retry_test.go covers withRetry: which ERRORS are retried. This file covers
// which REQUESTS may be retried at all. The gate is the same as the TypeScript
// and Python SDKs: idempotent methods; a POST only on the routes whose server
// handler dedupes a keyed repeat, with one usable key; never PATCH; never a
// secrets path.

// keyedCreate is a route on the keyed-POST allow-list.
const keyedCreate = "/v1/agent-sessions"

func TestIsRetrySafeIdempotentMethods(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "OPTIONS", "TRACE"} {
		if !isRetrySafe(method, "/v1/profiles/p1", nil) {
			t.Fatalf("%s is idempotent and must be retry-safe without a key", method)
		}
	}
}

func TestIsRetrySafeMethodCaseInsensitive(t *testing.T) {
	t.Parallel()
	// Callers may pass a lowercase verb; RFC 7231 method names are matched
	// case-sensitively on the wire but the SDK normalises before comparing, and
	// treating "get" as non-idempotent would suppress retries for a read.
	if !isRetrySafe("get", "/v1/profiles", nil) {
		t.Fatal(`lowercase "get" must be recognised as idempotent`)
	}
	if !isRetrySafe("post", keyedCreate, map[string]string{"Idempotency-Key": "idem-abc123"}) {
		t.Fatal(`lowercase "post" on a keyed create must be recognised`)
	}
}

func TestIsRetrySafeRejectsUnkeyedMutations(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"POST", "PATCH"} {
		if isRetrySafe(method, keyedCreate, nil) {
			t.Fatalf("%s without an Idempotency-Key must NOT be retry-safe", method)
		}
		if isRetrySafe(method, keyedCreate, map[string]string{"content-type": "application/json"}) {
			t.Fatalf("%s with unrelated headers must NOT be retry-safe", method)
		}
	}
}

func TestIsRetrySafeKeyedCreates(t *testing.T) {
	t.Parallel()
	// The differential arm. Without it, every refusal below is satisfied by a
	// gate that refuses everything — which would disable retries entirely and
	// turn each transient blip into a customer-visible failure.
	for _, path := range []string{
		"/v1/agent-sessions",
		"/v1/agent-sessions/as_123/reopen",
		"/v1/account/me/proxies",
		"/v1/profiles",
	} {
		if !isRetrySafe("POST", path, map[string]string{"Idempotency-Key": "idem-abc123"}) {
			t.Fatalf("a keyed POST %s must be retry-safe", path)
		}
	}
}

func TestIsRetrySafeKeyedOffList(t *testing.T) {
	t.Parallel()
	// A key is not enough: on a route whose handler keeps no key, or does not
	// dedupe a concurrent repeat, a resent POST does its work twice.
	for _, path := range []string{
		"/v1/support/conversations",
		"/v1/agent-sessions/as_123/message",
		"/v1/agent-sessions/as_123/steps",
		"/v1/webhooks",
		"/v1/agent-sessions/as_123",
		"/v1/agent-sessions/../reopen",
	} {
		if isRetrySafe("POST", path, map[string]string{"Idempotency-Key": "idem-abc123"}) {
			t.Fatalf("a keyed POST %s must NOT be retry-safe", path)
		}
	}
}

func TestIsRetrySafeNeverPatch(t *testing.T) {
	t.Parallel()
	// Patch bodies are commonly relative rather than absolute, so a replayed
	// PATCH can apply an increment twice, key or no key.
	if isRetrySafe("PATCH", "/v1/profiles/p1", map[string]string{"Idempotency-Key": "idem-abc123"}) {
		t.Fatal("a keyed PATCH must NOT be retry-safe")
	}
}

func TestIsRetrySafeNeverSecrets(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"GET", "DELETE", "POST"} {
		for _, path := range []string{
			"/v1/agent-sessions/as_123/secrets",
			"/v1/agent-sessions/as_123/secrets/h1",
			"/v1/agent-sessions/as_123/SECRETS?x=1",
		} {
			if isRetrySafe(method, path, map[string]string{"Idempotency-Key": "idem-abc123"}) {
				t.Fatalf("%s %s must NOT be retry-safe", method, path)
			}
		}
	}
	// NEGATIVE CONTROL: a segment that only contains the word is not a secrets path.
	if !isRetrySafe("GET", "/v1/account/secretsmanager", nil) {
		t.Fatal("only a whole secrets segment refuses the retry")
	}
}

func TestIsRetrySafeHeaderNameCaseInsensitive(t *testing.T) {
	t.Parallel()
	// HTTP header names are case-insensitive, so retry safety must not depend on
	// how the caller capitalised the key.
	for _, spelling := range []string{"idempotency-key", "IDEMPOTENCY-KEY", "Idempotency-Key"} {
		if !isRetrySafe("POST", keyedCreate, map[string]string{spelling: "idem-abc123"}) {
			t.Fatalf("header spelling %q must be recognised", spelling)
		}
	}
	// Two spellings at once are ambiguous: which one the server reads is not
	// known, so neither switches the retry on.
	two := map[string]string{"idempotency-key": "idem-a", "Idempotency-Key": "idem-b"}
	if isRetrySafe("POST", keyedCreate, two) {
		t.Fatal("two Idempotency-Key spellings must NOT be retry-safe")
	}
}

func TestIsRetrySafeRejectsBlankKey(t *testing.T) {
	t.Parallel()
	// The server treats an empty / whitespace-only Idempotency-Key as ABSENT: it
	// stores no dedup record and replays nothing. A blank key is therefore the
	// worst case — no server-side protection, but a header-name-only check read
	// it as licence to retry, so an unset variable reaching the map as "" turned
	// a single POST into an auto-retried one that could mint duplicates.
	for _, blank := range []string{"", " ", "\t", "\n", "   "} {
		if isRetrySafe("POST", keyedCreate, map[string]string{"Idempotency-Key": blank}) {
			t.Fatalf("POST with a blank Idempotency-Key %q must NOT be retry-safe", blank)
		}
	}
	// A key with surrounding whitespace but real content is still usable: the
	// server trims before keying on it.
	if !isRetrySafe("POST", keyedCreate, map[string]string{"Idempotency-Key": "  idem-1  "}) {
		t.Fatal("a padded but non-blank Idempotency-Key must remain retry-safe")
	}
}

func TestIsRetrySafeRefusedKey(t *testing.T) {
	t.Parallel()
	// The server answers 400 to a key it cannot use (over 255 characters, or
	// with a space or control character inside), so it keeps no dedup record.
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'k'
	}
	for _, bad := range []string{string(long), "idem abc", "idem\x01abc", "idem-é"} {
		if isRetrySafe("POST", keyedCreate, map[string]string{"Idempotency-Key": bad}) {
			t.Fatalf("POST with an unusable Idempotency-Key %q must NOT be retry-safe", bad)
		}
	}
}
