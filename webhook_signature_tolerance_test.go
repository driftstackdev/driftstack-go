package driftstack

import (
	"strings"
	"testing"
	"time"
)

// madeUpSigningKey is a made-up key, built from words so it reads as no real one.
func madeUpSigningKey() string {
	return strings.Join([]string{"not", "a", "real", "signing", "key"}, "-")
}

// A negative Tolerance is a broken setting. It used to be read as "use the
// default" (5 minutes), while the TypeScript and Python SDKs fail every
// verification for it; now Go fails too. The zero value still means the
// default.
func TestVerifyWebhookSignature_NegativeToleranceFails(t *testing.T) {
	t.Parallel()
	body := []byte(`{"event":"session.completed"}`)
	secret := madeUpSigningKey()
	now := time.Unix(1_800_000_000, 0)
	fresh := sign(body, secret, now.Add(-10*time.Second).Unix())
	for _, tol := range []time.Duration{-time.Nanosecond, -time.Second, -5 * time.Minute} {
		if VerifyWebhookSignature(body, fresh, secret, VerifyWebhookOptions{Now: now, Tolerance: tol}) {
			t.Fatalf("Tolerance %v: a fresh delivery verified; want every verification to fail", tol)
		}
	}
}

func TestVerifyWebhookSignature_ZeroAndPositiveToleranceAsBefore(t *testing.T) {
	t.Parallel()
	body := []byte(`{"event":"session.completed"}`)
	secret := madeUpSigningKey()
	now := time.Unix(1_800_000_000, 0)
	fresh := sign(body, secret, now.Add(-10*time.Second).Unix())
	tenMinOld := sign(body, secret, now.Add(-10*time.Minute).Unix())
	if !VerifyWebhookSignature(body, fresh, secret, VerifyWebhookOptions{Now: now}) {
		t.Fatal("zero Tolerance (the default, 5m): a fresh delivery must verify")
	}
	if VerifyWebhookSignature(body, tenMinOld, secret, VerifyWebhookOptions{Now: now}) {
		t.Fatal("zero Tolerance (the default, 5m): a 10-minute-old delivery must fail")
	}
	if !VerifyWebhookSignature(body, tenMinOld, secret, VerifyWebhookOptions{Now: now, Tolerance: time.Hour}) {
		t.Fatal("Tolerance 1h: a 10-minute-old delivery must verify")
	}
	if VerifyWebhookSignature(body, fresh, secret, VerifyWebhookOptions{Now: now, Tolerance: 5 * time.Second}) {
		t.Fatal("Tolerance 5s: a 10-second-old delivery must fail")
	}
}
