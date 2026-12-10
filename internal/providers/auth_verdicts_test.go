package providers

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
)

// Invariant: a stored sign-in verdict replaces only the declared native CLI fallback and is served
// only for the provider config and auth home it was checked against. Owner: AuthVerdicts.
func TestAuthVerdicts(t *testing.T) {
	t.Parallel()

	provider := compozyconfig.ProviderConfig{
		Command:       "acme acp",
		AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
		AuthStatusCmd: "acme auth status",
	}
	authenticated := Classification{State: ProviderAuthStateAuthenticated}
	fallback := Classification{
		State:      ProviderAuthStateUnknown,
		Code:       diagcontract.CodeProviderClassificationUnknown,
		Unverified: true,
	}

	t.Run("Should replace only the unverified fallback", func(t *testing.T) {
		t.Parallel()

		env := []string{"HOME=/daemon"}
		verdicts := NewAuthVerdicts()
		verdicts.Record("acme", provider, env, authenticated, time.Now())

		got, checkedAt := verdicts.Apply("acme", provider, env, fallback)
		if got.State != ProviderAuthStateAuthenticated || checkedAt.IsZero() {
			t.Fatalf("Apply(fallback) = %q at %v, want the stored verdict with its time", got.State, checkedAt)
		}
		resolverErr := unknownClassification(errors.New("permission denied"))
		got, checkedAt = verdicts.Apply("acme", provider, env, resolverErr)
		if got != resolverErr || !checkedAt.IsZero() {
			t.Fatalf("Apply(resolver error) = %#v at %v, want the declared error without a time", got, checkedAt)
		}
	})

	t.Run("Should serve a verdict only for the auth home it was checked against", func(t *testing.T) {
		t.Parallel()

		seatB := []string{"HOME=/seat-b"}
		verdicts := NewAuthVerdicts()
		verdicts.Record("acme", provider, seatB, authenticated, time.Now())
		if !verdicts.Known("acme", provider, seatB) {
			t.Fatal("Known(same home) missed the recorded verdict")
		}
		if verdicts.Known("acme", provider, []string{"HOME=/daemon"}) {
			t.Fatal("Known(another home) found the verdict")
		}
		if _, ok := verdicts.Lookup("acme", provider, seatB); !ok {
			t.Fatal("Lookup(same home) missed the recorded verdict")
		}
		if _, ok := verdicts.Lookup("acme", provider, []string{"HOME=/daemon"}); ok {
			t.Fatal("Lookup(another home) found the verdict")
		}
		if _, ok := verdicts.Lookup("acme", provider, seatB); ok {
			t.Fatal("Lookup(same home after mismatch) found the verdict, want it dropped")
		}

		verdicts.Record("acme", provider, seatB, authenticated, time.Now())
		entry := verdicts.entries["acme"]
		if entry.dropped {
			t.Fatal("Record after a dropped verdict did not store the newer verdict")
		}
		if bytes.Contains(entry.fingerprint[:], []byte("/seat-b")) {
			t.Fatal("stored fingerprint contains the raw auth home")
		}
	})

	t.Run("Should keep the probe order after a mismatch drops the verdict", func(t *testing.T) {
		t.Parallel()

		seatA := []string{"HOME=/seat-a"}
		newer := time.Now()
		verdicts := NewAuthVerdicts()
		verdicts.Record("acme", provider, seatA, Classification{State: ProviderAuthStateNeedsLogin}, newer)
		if _, ok := verdicts.Lookup("acme", provider, []string{"HOME=/daemon"}); ok {
			t.Fatal("Lookup(another home) found the verdict")
		}
		verdicts.Record("acme", provider, seatA, authenticated, newer.Add(-time.Second))
		if got, ok := verdicts.Lookup("acme", provider, seatA); ok {
			t.Fatalf("Lookup after an older probe finished = %q, want no verdict", got.Classification.State)
		}
	})

	t.Run("Should drop only an older needs_login verdict when a sign-in is verified elsewhere", func(t *testing.T) {
		t.Parallel()

		env := []string{"HOME=/daemon"}
		probed := time.Now()
		verdicts := NewAuthVerdicts()
		verdicts.Record("acme", provider, env, Classification{State: ProviderAuthStateNeedsLogin}, probed)
		if verdicts.DropNeedsLogin("acme", probed.Add(-time.Second)) {
			t.Fatal("DropNeedsLogin(proof older than the probe) dropped the newer verdict")
		}
		signedIn := probed.Add(time.Minute)
		if !verdicts.DropNeedsLogin("acme", signedIn) {
			t.Fatal("DropNeedsLogin(newer proof) kept the stale needs_login verdict")
		}
		applied, checkedAt := verdicts.Apply("acme", provider, env, fallback)
		if applied != fallback || !checkedAt.IsZero() {
			t.Fatalf("Apply after the drop = %q at %v, want the unverified fallback", applied.State, checkedAt)
		}
		verdicts.Record("acme", provider, env, Classification{State: ProviderAuthStateNeedsLogin}, probed)
		if _, ok := verdicts.Lookup("acme", provider, env); ok {
			t.Fatal("a probe that started before the sign-in proof recorded afterwards")
		}
		if verdicts.DropNeedsLogin("acme", signedIn.Add(time.Second)) {
			t.Fatal("DropNeedsLogin scheduled another check for an already dropped verdict")
		}
		verdicts.Record("acme", provider, env, Classification{State: ProviderAuthStateNeedsLogin},
			signedIn.Add(time.Second/2))
		if _, ok := verdicts.Lookup("acme", provider, env); ok {
			t.Fatal("a dropped verdict failed to fence a probe behind the newest sign-in proof")
		}
		verdicts.Record("acme", provider, env, authenticated, signedIn.Add(2*time.Second))
		got, ok := verdicts.Lookup("acme", provider, env)
		if !ok || got.Classification.State != ProviderAuthStateAuthenticated {
			t.Fatalf("Lookup after the re-check = %#v, %v; want authenticated", got, ok)
		}
		if verdicts.DropNeedsLogin("acme", signedIn.Add(time.Hour)) {
			t.Fatal("DropNeedsLogin dropped an authenticated verdict")
		}
	})

	t.Run("Should fence a running needs_login probe behind a sign-in verified before it finished", func(t *testing.T) {
		t.Parallel()

		env := []string{"HOME=/daemon"}
		probeStarted := time.Now()
		verdicts := NewAuthVerdicts()
		if verdicts.DropNeedsLogin("acme", probeStarted.Add(time.Second)) {
			t.Fatal("DropNeedsLogin reported a drop with no stored verdict")
		}
		verdicts.Record("acme", provider, env, Classification{State: ProviderAuthStateNeedsLogin}, probeStarted)
		if got, ok := verdicts.Lookup("acme", provider, env); ok {
			t.Fatalf("Lookup = %q, want the outdated needs_login probe kept out", got.Classification.State)
		}
		verdicts.Record("acme", provider, env, Classification{State: ProviderAuthStateNeedsLogin},
			probeStarted.Add(time.Minute))
		if got, ok := verdicts.Lookup("acme", provider, env); !ok ||
			got.Classification.State != ProviderAuthStateNeedsLogin {
			t.Fatalf("Lookup after a later sign-out = %#v, %v; want needs_login", got, ok)
		}
	})

	t.Run("Should distinguish USERPROFILE homes with platform key semantics", func(t *testing.T) {
		t.Parallel()

		seatA := authVerdictHomeEnv([]string{`USERPROFILE=C:\seat-a`}, false)
		seatB := authVerdictHomeEnv([]string{`USERPROFILE=C:\seat-b`}, false)
		if slices.Equal(seatA, seatB) {
			t.Fatalf("auth home env %q equals %q, want distinct USERPROFILE homes", seatA, seatB)
		}
		windows := authVerdictHomeEnv([]string{`UserProfile=C:\seat-a`}, true)
		if !slices.Equal(windows, seatA) {
			t.Fatalf("Windows auth home env = %q, want %q", windows, seatA)
		}
		if unix := authVerdictHomeEnv([]string{`UserProfile=C:\seat-a`}, false); len(unix) != 0 {
			t.Fatalf("Unix auth home env = %q, want case-sensitive keys", unix)
		}
	})

	t.Run("Should ignore env outside the auth home keys", func(t *testing.T) {
		t.Parallel()

		left := authVerdictFingerprint("acme", provider, []string{"HOME=/daemon", "PATH=/a", "TERM=xterm"})
		right := authVerdictFingerprint("acme", provider, []string{"PATH=/b", "HOME=/daemon"})
		if left != right {
			t.Fatal("fingerprint changed with env outside the auth home keys")
		}
		if left == authVerdictFingerprint("acme", provider, []string{"HOME=/daemon", "CODEX_HOME=/codex"}) {
			t.Fatal("fingerprint ignored CODEX_HOME")
		}
	})
}

// Invariant: sign-in proofs fence older probes only for the same fingerprint. Owner: AuthVerdicts.
func TestAuthVerdictsRecordSignIn(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		publishFirst  bool
		differentHome bool
		newer         bool
		forget        bool
		wantVerdict   bool
	}{
		{name: "Should fence an unpublished older probe"},
		{name: "Should drop a published older probe", publishFirst: true},
		{name: "Should preserve another fingerprint", differentHome: true, wantVerdict: true},
		{name: "Should preserve a newer probe", newer: true, wantVerdict: true},
		{name: "Should forget the fingerprint proof", forget: true, wantVerdict: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			verdicts := NewAuthVerdicts()
			provider := compozyconfig.ProviderConfig{Command: "agy acp"}
			env := []string{"HOME=" + t.TempDir()}
			proofEnv := env
			if tt.differentHome {
				proofEnv = []string{"HOME=" + t.TempDir()}
			}
			observed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			started := observed.Add(-time.Second)
			if tt.newer {
				started = observed.Add(time.Second)
			}
			publish := func() {
				verdicts.Record("agy", provider, env, Classification{State: ProviderAuthStateNeedsLogin}, started)
			}
			if tt.publishFirst {
				publish()
			}
			verdicts.RecordSignIn("agy", provider, proofEnv, observed)
			if tt.forget {
				verdicts.Forget("agy")
			}
			if !tt.publishFirst {
				publish()
			}
			_, found := verdicts.Lookup("agy", provider, env)
			if found != tt.wantVerdict {
				t.Fatalf("verdict present = %t, want %t", found, tt.wantVerdict)
			}
		})
	}
}
