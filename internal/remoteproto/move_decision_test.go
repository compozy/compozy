package remoteproto

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
)

func TestMoveDecision(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should authenticate EdDSA decisions with a thumbprint and reject changed headers or payloads",
		func(t *testing.T) {
			t.Parallel()
			public, private, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			jwk, err := NewPublicJWK(public)
			if err != nil {
				t.Fatal(err)
			}
			kid, err := jwk.Thumbprint()
			if err != nil {
				t.Fatal(err)
			}
			decision := SignedDecision{
				Protocol:              SessionMoveProtocol,
				AccountID:             "acc_move",
				MoveID:                "mv_fixture",
				Generation:            1,
				Attempt:               1,
				Decision:              "commit",
				ManifestDigest:        "manifest",
				PreparedReceiptDigest: "receipt",
				Source:                MoveDecisionSource{ComputerID: "cmp_source", SessionID: "sess-source"},
				Target:                MoveDecisionTarget{ComputerID: "cmp_target"},
				Kid:                   kid,
				IssuedAt:              1000,
			}
			token, err := SignMoveDecision(private, decision)
			if err != nil {
				t.Fatal(err)
			}
			got, err := VerifyMoveDecision(token, jwk)
			if err != nil || got != decision {
				t.Fatalf("VerifyMoveDecision = %#v, %v, want %#v", got, err, decision)
			}
			jws, err := parseCompact(token)
			if err != nil || jws.header.Kid != kid || jws.header.Typ != moveDecisionType || jws.header.Alg != algEdDSA {
				t.Fatalf("decision header = %#v, %v", jws.header, err)
			}
			otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			other, err := NewPublicJWK(otherPublic)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := VerifyMoveDecision(token, other); !errors.Is(err, ErrMoveDecisionInvalid) {
				t.Fatalf("wrong key error = %v", err)
			}
			input, err := signingInput(protectedHeader{Alg: algEdDSA, Typ: grantType, Kid: kid}, decision)
			if err != nil {
				t.Fatal(err)
			}
			wrongType := input + "." + base64URL.EncodeToString(ed25519.Sign(private, []byte(input)))
			if _, err := VerifyMoveDecision(wrongType, jwk); !errors.Is(err, ErrMoveDecisionInvalid) {
				t.Fatalf("wrong token type error = %v", err)
			}
			header, _, _ := strings.Cut(token, ".")
			revised := strings.Replace(string(jws.body), "cmp_target", "cmp_other", 1)
			tampered := header + "." + base64URL.EncodeToString(
				[]byte(revised),
			) + "." + base64URL.EncodeToString(
				jws.signature,
			)
			if _, err := VerifyMoveDecision(tampered, jwk); !errors.Is(err, ErrMoveDecisionInvalid) {
				t.Fatalf("tampered payload error = %v", err)
			}
		},
	)
}
