package remoteproto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testProofURL = "https://x/remote/v1/session"

func TestDPoP(t *testing.T) {
	t.Parallel()
	now := time.Unix(fixtureIssuedAt, 0)

	t.Run("Should verify the method and target of a mint proof (UT-008)", func(t *testing.T) {
		t.Parallel()
		private, _, binding := deviceProof(t, "")
		token, err := BuildDPoP(private, binding.Method, testProofURL+"?ignore=value", "", now)
		if err != nil {
			t.Fatal(err)
		}
		v := NewDPoPVerifier()
		for _, tt := range []struct {
			name   string
			method string
			url    string
		}{
			{name: "Should reject a mismatched method", method: http.MethodGet, url: testProofURL},
			{name: "Should reject a mismatched URL", method: http.MethodPost, url: testProofURL + "/wrong"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				bad := DPoPBinding{Method: tt.method, URL: tt.url, JKT: binding.JKT}
				if _, err := v.VerifyDPoP(token, bad, now); !errors.Is(err, ErrDPoPInvalid) {
					t.Fatalf("VerifyDPoP = %v, want dpop_invalid", err)
				}
			})
		}
		proof, err := v.VerifyDPoP(token, binding, now)
		if err != nil || proof.URL != testProofURL || proof.JTI == "" || proof.IssuedAt != now.Unix() {
			t.Fatalf("VerifyDPoP = %+v, %v", proof, err)
		}
	})

	t.Run("Should reject stale, replayed and misbound proofs (UT-012)", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name      string
			iat       time.Duration
			advance   time.Duration
			wrongHash bool
			want      error
		}{
			{name: "Should reject iat 61 seconds old", iat: -61 * time.Second, want: ErrDPoPInvalid},
			{name: "Should reject iat 61 seconds ahead", iat: 61 * time.Second, want: ErrDPoPInvalid},
			{name: "Should reject duplicate jti within 120 seconds", iat: time.Minute, advance: 119 * time.Second, want: ErrDPoPReplayed},
			{name: "Should reject an ath of another credential", wrongHash: true, want: ErrDPoPInvalid},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				private, jwk, binding := deviceProof(t, "session-credential")
				ath := hashBase64([]byte(binding.Credential))
				if tt.wrongHash {
					ath = hashBase64([]byte("other-credential"))
				}
				proof := DPoPProof{
					Method: binding.Method, URL: binding.URL, JTI: "one-proof-id",
					IssuedAt: now.Add(tt.iat).Unix(), TokenHash: &ath,
				}
				token, err := signDeviceJWS(private, jwk, dpopType, proof)
				if err != nil {
					t.Fatal(err)
				}
				v := NewDPoPVerifier()
				if tt.advance > 0 {
					if _, err := v.VerifyDPoP(token, binding, now); err != nil {
						t.Fatalf("initial proof = %v", err)
					}
				}
				if _, err := v.VerifyDPoP(token, binding, now.Add(tt.advance)); !errors.Is(err, tt.want) {
					t.Fatalf("VerifyDPoP = %v, want %v", err, tt.want)
				}
			})
		}
	})

	t.Run("Should bind a proof to the browser or tunnel credential mode", func(t *testing.T) {
		t.Parallel()
		private, _, binding := deviceProof(t, "session-credential")
		token, err := BuildDPoP(private, binding.Method, binding.URL, binding.Credential, now)
		if err != nil {
			t.Fatal(err)
		}
		v := NewDPoPVerifier()
		browser := DPoPBinding{Method: binding.Method, URL: binding.URL, JKT: binding.JKT}
		if _, err := v.VerifyDPoP(token, browser, now); !errors.Is(err, ErrDPoPInvalid) {
			t.Fatalf("browser accepted tunnel proof: %v", err)
		}
		if _, err := v.VerifyDPoP(token, binding, now); err != nil {
			t.Fatalf("tunnel refused correctly bound proof: %v", err)
		}
	})
}

func deviceProof(t *testing.T, credential string) (*ecdsa.PrivateKey, JWK, DPoPBinding) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwk, err := NewPublicJWK(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	jkt, err := jwk.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	return private, jwk, DPoPBinding{Method: http.MethodPost, URL: testProofURL, JKT: jkt, Credential: credential}
}

type approvalVectors struct {
	Now       int64               `json:"now"`
	Subject   string              `json:"subject"`
	Statement CredentialStatement `json:"statement"`
	Phone     struct {
		Registration    string        `json:"registration"`
		RegistrationJWS string        `json:"registration_jws"`
		PublicKey       string        `json:"public_key"`
		Proof           ApprovalProof `json:"proof"`
		DeviceSubject   string        `json:"device_subject"`
		Code            string        `json:"code"`
		Confirm         ApprovalProof `json:"confirm"`
	} `json:"phone"`
	Web []struct {
		Registration     string               `json:"registration"`
		RegistrationData WebAuthnRegistration `json:"webauthn"`
		Proof            ApprovalProof        `json:"proof"`
	} `json:"web"`
}

func TestCredentialProofs(t *testing.T) {
	t.Parallel()
	v := readFixture[approvalVectors](t, "credential_approval.json")
	now := time.Unix(v.Now, 0)
	decode := func(t *testing.T, s string) []byte {
		t.Helper()
		raw, err := decodeBase64URL(s)
		if err != nil {
			t.Fatal("invalid fixture encoding")
		}
		return raw
	}
	t.Run("Should bind phone registration and approval to the signed statement (UT-003)", func(t *testing.T) {
		t.Parallel()
		p := v.Phone
		raw := decode(t, p.Registration)
		k, err := VerifyPhoneRegistration(p.RegistrationJWS, raw, now)
		if err != nil || base64URL.EncodeToString(k.PublicKey) != p.PublicKey {
			t.Fatal("registration", err)
		}
		if _, err := VerifyPhoneRegistration(p.RegistrationJWS, append(raw, 0), now); err == nil {
			t.Error("wrong registration")
		}
		k.AuthorityID, k.KeyID, k.DeviceID = v.Statement.AuthorityID, v.Statement.KeyID, v.Statement.DeviceID
		st, err := VerifyApprovalProof(p.Proof, k, now)
		if err != nil || st != v.Statement ||
			st.Validate(now, CredentialDigest(decode(t, v.Subject)), []int64{3600}) != nil {
			t.Fatal("invalid once approval", err)
		}
		for _, mutate := range []func(*ApprovalKey){func(k *ApprovalKey) { k.DeviceID = "other" }, func(k *ApprovalKey) { k.AuthorityID = "other" }, func(k *ApprovalKey) { k.KeyID = "other" }, func(k *ApprovalKey) { k.PublicKey = nil }} {
			other := k
			mutate(&other)
			if _, err := AuthenticateApproval(p.Proof, other); err == nil {
				t.Error("wrong identity")
			}
		}
		for _, mutate := range []func(*CredentialStatement){func(s *CredentialStatement) { s.SubjectDigest = CredentialDigest(nil) }, func(s *CredentialStatement) { s.Seconds = 1 }, func(s *CredentialStatement) { s.Scope = "session" }, func(s *CredentialStatement) { s.Purpose = "device" }, func(s *CredentialStatement) { s.IssuedAt -= 121 }, func(s *CredentialStatement) { s.IssuedAt += 31 }} {
			bad := st
			mutate(&bad)
			if bad.Validate(now, st.SubjectDigest, nil) == nil {
				t.Error("invalid statement accepted")
			}
		}
		for _, index := range []int{0, 1} {
			parts := strings.Split(p.Proof.JWS, ".")
			data := decode(t, parts[index])
			parts[index] = base64URL.EncodeToString(append(data[:len(data)-1], `,"unexpected":true}`...))
			if _, err := AuthenticateApproval(ApprovalProof{JWS: strings.Join(parts, ".")}, k); err == nil {
				t.Error("unknown member")
			}
		}
		device := decode(t, p.DeviceSubject)
		confirm, err := VerifyApprovalProof(p.Confirm, k, now)
		if err != nil || confirm.Purpose != "device" || confirm.Validate(now, CredentialDigest(device), nil) != nil ||
			ComparisonCode(device) != p.Code {
			t.Error("device confirmation", err)
		}
	})
	t.Run("Should validate both WebAuthn algorithms and reject changes to ceremony data (UT-013)", func(t *testing.T) {
		t.Parallel()
		if len(v.Web) != 2 {
			t.Fatal("expected ES256 and RS256")
		}
		for _, w := range v.Web {
			reg := decode(t, w.Registration)
			k, err := VerifyWebAuthnRegistration(w.RegistrationData, reg, "")
			if err != nil {
				t.Fatal(err)
			}
			k.AuthorityID, k.KeyID, k.DeviceID = v.Statement.AuthorityID, v.Statement.KeyID, "local"
			if _, err := VerifyApprovalProof(w.Proof, k, now); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"authority_id", "device_id", "kind"} {
				var obj map[string]any
				if err := json.Unmarshal(reg, &obj); err != nil {
					t.Fatal(err)
				}
				obj[name] = "different"
				altered, err := json.Marshal(obj)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := VerifyWebAuthnRegistration(w.RegistrationData, altered, ""); err == nil {
					t.Error(name)
				}
			}
			for _, change := range []func(*ApprovalKey){func(k *ApprovalKey) { k.RPID = "other" }, func(k *ApprovalKey) { k.Origin += "1" }, func(k *ApprovalKey) { k.PublicKey = nil }, func(k *ApprovalKey) { k.CredentialID = "other" }} {
				other := k
				change(&other)
				if _, err := AuthenticateApproval(w.Proof, other); err == nil {
					t.Error("wrong web key")
				}
			}
			for _, flag := range []byte{65, 77} {
				r := w.RegistrationData
				auth := decode(t, r.AuthenticatorData)
				auth[32] = flag
				r.AuthenticatorData = base64URL.EncodeToString(auth)
				if _, err := VerifyWebAuthnRegistration(
					r,
					reg,
					"",
				); err == nil ||
					flag == 77 && !errors.Is(err, ErrCredentialSync) {
					t.Error("authenticator flags", err)
				}
			}
			for name, value := range map[string]any{"origin": "https://example.invalid", "challenge": "other", "crossOrigin": true, "type": "webauthn.get"} {
				r := w.RegistrationData
				var data map[string]any
				if err := json.Unmarshal(decode(t, r.ClientDataJSON), &data); err != nil {
					t.Fatal(err)
				}
				data[name] = value
				raw, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				r.ClientDataJSON = base64URL.EncodeToString(raw)
				if _, err := VerifyWebAuthnRegistration(r, reg, ""); err == nil {
					t.Error(name)
				}
			}
			for _, sig := range []string{"AA", strings.Repeat("A", 1500)} {
				a := *w.Proof.WebAuthn
				a.Signature = sig
				if _, err := AuthenticateApproval(ApprovalProof{WebAuthn: &a}, k); err == nil {
					t.Error("invalid signature")
				}
			}
		}
	})
}
