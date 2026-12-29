package redact

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestMultiPatternMatcherDirectAndWuManber(t *testing.T) {
	t.Parallel()
	patternSets := [][]string{
		{"alpha"},
		{"alpha", "beta", "gamma", "delta"},
		{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"},
		{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta-long"},
		{
			"tok_001_secret", "tok_002_secret", "tok_003_secret", "tok_004_secret",
			"tok_005_secret", "tok_006_secret", "tok_007_secret", "tok_008_secret",
			"tok_009_secret", "tok_010_secret", "tok_011_secret", "tok_012_secret",
			"xy", "abc", "!",
		},
	}
	haystacks := []string{
		"",
		"clean text with no matches at all across a moderately long MCP schema description",
		"prefix tok_012_secret suffix",
		"prefix alpha suffix",
		"prefix eta-long suffix",
		"contains short xy token",
		"contains 3-byte abc token",
		"bang!",
		"tok_001_secre almost",
	}
	for setIdx, patterns := range patternSets {
		m := newMultiPatternMatcher(patterns)
		for _, hay := range haystacks {
			want := false
			for _, p := range patterns {
				if strings.Contains(hay, p) {
					want = true
					break
				}
			}
			if got := m.containsString(hay); got != want {
				t.Fatalf("set %d containsString(%q) = %v, want %v", setIdx, hay, got, want)
			}
			if got := m.containsBytes([]byte(hay)); got != want {
				t.Fatalf("set %d containsBytes(%q) = %v, want %v", setIdx, hay, got, want)
			}
		}
	}
}

func TestEffectiveCorpusRevisionEdgeCases(t *testing.T) {
	// Mutates global dynamic secret registry; do not run parallel.
	cleanBuilder := BinaryCorpusBuilder{}
	cleanBuilder.AddString("normal tool description without secrets")
	cleanBuilder.AddString("query")
	cleanCorpus := cleanBuilder.Build()

	relUnrelated := RegisterRequiredSecret("unrelated-token-xyz-987654")
	defer relUnrelated()
	revClean, ok := RegisteredSecretSnapshot().EffectiveCorpusRevision(cleanCorpus)
	if !ok || revClean != [32]byte{} {
		t.Fatalf("clean corpus effective revision = (%x, %v), want (zero, true)", revClean, ok)
	}

	matchingSecret := "matching-corpus-secret-abc"
	var matchBuilder BinaryCorpusBuilder
	matchBuilder.AddString("header " + matchingSecret + " footer")
	matchCorpus := matchBuilder.Build()

	relMatch := RegisterRequiredSecret(matchingSecret)
	defer relMatch()
	rev1, ok1 := RegisteredSecretSnapshot().EffectiveCorpusRevision(matchCorpus)
	if !ok1 || rev1 == [32]byte{} {
		t.Fatalf("matching corpus effective revision = (%x, %v), want (non-zero, true)", rev1, ok1)
	}

	relChurn := RegisterRequiredSecret("other-unrelated-churn-secret")
	rev2, ok2 := RegisteredSecretSnapshot().EffectiveCorpusRevision(matchCorpus)
	relChurn()
	if !ok2 || rev2 != rev1 {
		t.Fatalf("unrelated secret changed effective revision: got %x want %x", rev2, rev1)
	}

	// Projection keys follow registrations, not values.
	t.Run("Should change the registration only when the matching secret registers again", func(t *testing.T) {
		const secret = "registration-lifetime-secret"
		var builder BinaryCorpusBuilder
		builder.AddString("header " + secret + " footer")
		corpus := builder.Build()
		release := RegisterRequiredSecret(secret)
		t.Cleanup(release)
		registered, ok := RegisteredSecretSnapshot().EffectiveCorpusRegistration(corpus)
		if !ok || registered == [32]byte{} {
			t.Fatalf("matching corpus registration = (%x, %v), want (non-zero, true)", registered, ok)
		}
		releaseChurn := RegisterRequiredSecret("another-unrelated-churn-secret")
		churned, _ := RegisteredSecretSnapshot().EffectiveCorpusRegistration(corpus)
		releaseChurn()
		if churned != registered {
			t.Fatal("unrelated secret changed the matching registration")
		}
		release()
		t.Cleanup(RegisterRequiredSecret(secret))
		again, _ := RegisteredSecretSnapshot().EffectiveCorpusRegistration(corpus)
		if again == registered || again == [32]byte{} {
			t.Fatal("a new registration of the matching secret reused the old one")
		}
	})

	// Each reversible form must match, also when its alphabets, padding or letter cases differ. The private
	// registry holds one secret, so the scan does not use the matcher for many secrets.
	encodedSecret := "corpus-encoding-??>>~~-fixture!"
	registry := newDynamicSecretRegistry()
	registry.register(encodedSecret)
	encoded := registry.snapshot.Load()
	for i, form := range encodeSingleSecret(encodedSecret) {
		t.Run(fmt.Sprintf("Should match encoding %d of a registered secret", i), func(t *testing.T) {
			var builder BinaryCorpusBuilder
			builder.AddString("prefix " + form + " suffix")
			corpus := builder.Build()
			registration, ok := encoded.EffectiveCorpusRegistration(corpus)
			if !encoded.MayAffectCorpus(corpus) || !ok || registration == [32]byte{} {
				t.Fatalf("registration=%x, known=%t, want a match", registration, ok)
			}
		})
	}

	// Registering a secret containing '[' or ']' must perturb the effective revision of a matched corpus
	// because replacing matchingSecret introduces "[REDACTED]" into the text.
	relBracket := RegisterRequiredSecret("header [REDACTED]")
	rev3, ok3 := RegisteredSecretSnapshot().EffectiveCorpusRevision(matchCorpus)
	relBracket()
	if !ok3 || rev3 == rev1 {
		t.Fatalf("bracket secret did not change effective revision for matched corpus")
	}

	// Canonical unsafe corpus (built-in exact secret rule) must return ok=false.
	var canonicalBuilder BinaryCorpusBuilder
	canonicalBuilder.AddString("Authorization: Bearer canonical-secret-token-123")
	canonicalCorpus := canonicalBuilder.Build()
	if _, ok := RegisteredSecretSnapshot().EffectiveCorpusRevision(canonicalCorpus); ok {
		t.Fatalf("canonical unsafe corpus unexpectedly returned ok=true")
	}

	// Marker base64 idempotency with short prefix secret "W1J".
	relMarkerPrefix := RegisterRequiredSecret("W1J")
	defer relMarkerPrefix()
	encodedMarker := base64.StdEncoding.EncodeToString([]byte(Marker))
	if got := RegisteredSecretSnapshot().ExactBinaryString(encodedMarker); got != encodedMarker {
		t.Fatalf("ExactBinaryString(%q) = %q, want unchanged marker encoding", encodedMarker, got)
	}
}

func BenchmarkExactBinaryString(b *testing.B) {
	releases := make([]func(), 0, 20)
	for i := range 20 {
		releases = append(releases, RegisterRequiredSecret(fmt.Sprintf("bench-secret-token-%02d-abcdef1234", i)))
	}
	b.Cleanup(func() {
		for _, release := range releases {
			release()
		}
	})
	snapshot := RegisteredSecretSnapshot()
	clean := "Search documents across repositories by owner, title, status, and updated timestamp."
	b.Run("CleanSchemaText", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got := snapshot.ExactBinaryString(clean); got != clean {
				b.Fatalf("unexpected redaction: %q", got)
			}
		}
	})
}

func BenchmarkNeedsBinaryJSONRedaction(b *testing.B) {
	releases := make([]func(), 0, 20)
	for i := range 20 {
		releases = append(releases, RegisterRequiredSecret(fmt.Sprintf("bench-json-secret-%02d-zyxwvut987", i)))
	}
	b.Cleanup(func() {
		for _, release := range releases {
			release()
		}
	})
	snapshot := RegisteredSecretSnapshot()
	schema := []byte(
		`{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string","description":"Search titles and document contents."},"filters":{"type":"object","properties":{"owners":{"type":"array","items":{"type":"string"}},"state":{"type":"string","enum":["open","closed","all"]}}},"cursor":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":100}}}`,
	)
	b.ReportAllocs()
	for b.Loop() {
		unsafe, err := snapshot.NeedsBinaryJSONRedaction(schema)
		if err != nil || unsafe {
			b.Fatalf("NeedsBinaryJSONRedaction = (%v, %v), want (false, nil)", unsafe, err)
		}
	}
}
