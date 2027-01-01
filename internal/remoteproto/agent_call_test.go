package remoteproto

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAgentCallProof(t *testing.T) {
	t.Parallel()
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	jwk, err := NewPublicJWK(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	kid, err := jwk.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	const tool = "compozy__session_prompt"
	caller := []byte(`{"session_id":"session"}`)
	input := []byte(`{"text":"a"}`)
	digest := AgentCallDigest(tool, caller, input)
	binding := AgentCallBinding{
		AccountID:        "account",
		TargetComputerID: "target",
		DeviceID:         "device",
		CallDigest:       digest,
	}
	proof := AgentCallProof{
		Protocol:         AgentReachProtocol,
		AccountID:        binding.AccountID,
		TargetComputerID: binding.TargetComputerID,
		SourceComputerID: "source",
		DeviceID:         binding.DeviceID,
		CallDigest:       digest,
		ID:               "unique",
		IssuedAt:         1000,
	}
	token, err := SignAgentCall(key, proof)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(proof.IssuedAt, 0)
	proof.Kid = kid
	proof.ExpiresAt = 1030

	t.Run(
		"Should bind the delegation protocol, operation, target, nonce and exact request (UT-044)",
		func(t *testing.T) {
			t.Parallel()
			p, b := proof, binding
			p.Protocol = DelegationProtocol
			nonce, raw := []byte("nonce"), []byte(`{"ID":"first"}`)
			p.CallDigest = AgentCallDigest("start", nonce, raw)
			b.CallDigest = p.CallDigest
			signed, err := SignDelegation(key, p)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := ParseDelegation(signed, b, now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parsed.Verify(jwk, now); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseAgentCall(signed, b, now); err == nil {
				t.Fatal("agent route accepted delegation")
			}
			for _, d := range []string{
				AgentCallDigest("cancel", nonce, raw),
				AgentCallDigest("start", []byte("changed"), raw),
				AgentCallDigest("start", nonce, []byte(`{"ID":"second"}`)),
				AgentCallDigest("start", nonce, append(raw, ' ')),
			} {
				bad := b
				bad.CallDigest = d
				if _, err := ParseDelegation(signed, bad, now); err == nil {
					t.Fatal("accepted changed call")
				}
			}
			b.TargetComputerID = "elsewhere"
			if _, err := ParseDelegation(signed, b, now); err == nil {
				t.Fatal("accepted changed target")
			}
		},
	)
	t.Run("Should bind the exact tool, caller and input bytes", func(t *testing.T) {
		t.Parallel()
		if digest != hashBase64([]byte(tool+"\x00"+string(caller)+"\x00"+string(input))) {
			t.Fatal("wrong digest framing")
		}
		parsed, err := ParseAgentCall(token, binding, now)
		if err != nil {
			t.Fatal(err)
		}
		source, hint := parsed.KeyHint()
		if source != proof.SourceComputerID || hint != kid {
			t.Fatal("wrong key hint")
		}
		got, err := parsed.Verify(jwk, now)
		if err != nil || got != proof {
			t.Fatalf("verified proof = %+v, %v", got, err)
		}
	})

	for _, tc := range []struct {
		name   string
		change func(*AgentCallBinding)
	}{
		{"Should reject a different account", func(b *AgentCallBinding) { b.AccountID = "other" }},
		{"Should reject a different target", func(b *AgentCallBinding) { b.TargetComputerID = "other" }},
		{"Should reject a different device", func(b *AgentCallBinding) { b.DeviceID = "other" }},
		{"Should reject a different digest", func(b *AgentCallBinding) { b.CallDigest = hashBase64(nil) }},
		{"Should reject a different tool", func(b *AgentCallBinding) { b.CallDigest = AgentCallDigest("other", caller, input) }},
		{"Should reject changed caller whitespace", func(b *AgentCallBinding) {
			b.CallDigest = AgentCallDigest(tool, []byte(`{"session_id": "session"}`), input)
		}},
		{"Should reject one changed input byte", func(b *AgentCallBinding) { b.CallDigest = AgentCallDigest(tool, caller, []byte(`{"text":"b"}`)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			changed := binding
			tc.change(&changed)
			if _, err := ParseAgentCall(token, changed, now); !errors.Is(err, ErrAgentCallInvalid) {
				t.Fatalf("parse = %v", err)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		second int64
		valid  bool
	}{
		{"Should refuse the second before the window", 969, false},
		{"Should include the first second", 970, true},
		{"Should include the last second", 1060, true},
		{"Should refuse the second after the window", 1061, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := time.Unix(tc.second, 999999999)
			parsed, err := ParseAgentCall(token, binding, at)
			if err == nil {
				_, err = parsed.Verify(jwk, at)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("second %d: %v", tc.second, err)
			}
		})
	}

	t.Run("Should reject a different key or directory kid", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseAgentCall(token, binding, now)
		if err != nil {
			t.Fatal(err)
		}
		seed := make([]byte, ed25519.SeedSize)
		seed[0] = 1
		other, err := NewPublicJWK(ed25519.NewKeyFromSeed(seed).Public())
		if err != nil {
			t.Fatal(err)
		}
		wrongKid := jwk
		wrongKid.Kid = "other"
		for _, bad := range []JWK{other, wrongKid} {
			if _, err := parsed.Verify(bad, now); !errors.Is(err, ErrAgentCallInvalid) {
				t.Fatalf("verify = %v", err)
			}
		}
	})

	t.Run("Should reject a changed signature", func(t *testing.T) {
		t.Parallel()
		message, _, _ := strings.CutLast(token, ".")
		changed := message + "." + base64URL.EncodeToString(make([]byte, ed25519.SignatureSize))
		parsed, err := ParseAgentCall(changed, binding, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parsed.Verify(jwk, now); !errors.Is(err, ErrAgentCallInvalid) {
			t.Fatalf("verify = %v", err)
		}
	})

	header, err := json.Marshal(protectedHeader{Alg: algEdDSA, Typ: agentCallType, Kid: kid})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name             string
		header           bool
		old, replacement string
	}{
		{"Should reject a different algorithm", true, algEdDSA, "ES256"},
		{"Should reject a move token", true, agentCallType, moveDecisionType},
		{"Should reject another header kid", true, kid, "other"},
		{"Should reject another payload kid", false, kid, "other"},
		{"Should reject an unknown protected field", true, "{", `{"extra":true,`},
		{"Should reject an embedded key", true, "{", `{"jwk":null,`},
		{"Should reject a duplicate claim", false, "{", `{"iat":1000,`},
		{"Should reject an unknown claim", false, "{", `{"extra":true,`},
		{"Should reject a different protocol", false, AgentReachProtocol, "agent_reach/2"},
		{"Should reject a longer lifetime", false, "1030", "1031"},
		{"Should reject a shorter lifetime", false, "1030", "1029"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			head, body := string(header), string(payload)
			if tc.header {
				head = strings.Replace(head, tc.old, tc.replacement, 1)
			} else {
				body = strings.Replace(body, tc.old, tc.replacement, 1)
			}
			message := base64URL.EncodeToString([]byte(head)) + "." + base64URL.EncodeToString([]byte(body))
			changed := message + "." + base64URL.EncodeToString(ed25519.Sign(key, []byte(message)))
			if _, err := ParseAgentCall(changed, binding, now); !errors.Is(err, ErrAgentCallInvalid) {
				t.Fatalf("parse = %v", err)
			}
		})
	}
}

func TestRemoteCaller(t *testing.T) {
	t.Parallel()
	caller := RemoteCaller{Nonce: "nonce", SessionID: "session", ProfileID: "profile",
		Ceiling: CallerCeiling{Level: "approve-edits", Approvals: "once", Tools: &[]string{}}}
	raw, err := json.Marshal(caller)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("Should preserve an empty authored list in User scope", func(t *testing.T) {
		t.Parallel()
		got, err := ParseRemoteCaller(raw)
		if err != nil || got.Ceiling.Tools == nil || len(*got.Ceiling.Tools) != 0 {
			t.Fatalf("caller = %+v, %v", got, err)
		}
	})
	for _, tc := range []struct{ name, old, replacement string }{
		{"Should reject a duplicate key", "{", `{"hop":0,`},
		{"Should reject an unknown caller field", "{", `{"computer":"spoof",`},
		{"Should reject an unknown ceiling field", `"tools":[]`, `"grant":true`},
		{"Should reject null tools", `"tools":[]`, `"tools":null`},
		{"Should reject a missing hop", `"hop":0,`, ""},
		{"Should reject a null hop", `"hop":0`, `"hop":null`},
		{"Should reject a missing depth", `,"instance_depth":0`, ""},
		{"Should reject an unknown level", "approve-edits", "other"},
		{"Should reject an unknown approval", `"approvals":"once"`, `"approvals":"other"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			changed := strings.Replace(string(raw), tc.old, tc.replacement, 1)
			if _, err := ParseRemoteCaller([]byte(changed)); !errors.Is(err, ErrAgentCallInvalid) {
				t.Fatalf("parse = %v", err)
			}
		})
	}
}

func TestReplyRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, toolID, wireID string }{
		{"Should bind poll to the request bytes", ReplyPollToolID, "remote_replies.poll"},
		{"Should bind find to the request bytes", ReplyFindToolID, "remote_replies.find"},
		{"Should bind ack to the request bytes", ReplyAckToolID, "remote_replies.ack"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const request = `{"nonce": "current", "data":{"nonce":"nested"}}`
			nonce, err := ReplyRequestNonce(tc.toolID, []byte(request))
			if err != nil || nonce != "current" {
				t.Fatalf("nonce = %q, %v", nonce, err)
			}
			if AgentCallDigest(tc.toolID, nil, []byte(request)) != hashBase64([]byte(tc.wireID+"\x00\x00"+request)) {
				t.Fatal("wrong reply digest")
			}
		})
	}
	for _, tc := range []struct{ name, toolID, request string }{
		{"Should reject another operation", "remote_replies.delete", `{"nonce":"n"}`},
		{"Should reject a nested nonce alone", ReplyPollToolID, `{"request":{"nonce":"n"}}`},
		{"Should reject duplicate nonces", ReplyPollToolID, `{"nonce":"old","nonce":"new"}`},
		{"Should reject a null nonce", ReplyFindToolID, `{"nonce":null}`},
		{"Should reject a blank nonce", ReplyAckToolID, `{"nonce":" "}`},
		{"Should reject a trailing object", ReplyAckToolID, `{"nonce":"n"}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := ReplyRequestNonce(tc.toolID, []byte(tc.request)); !errors.Is(err, ErrAgentCallInvalid) {
				t.Fatalf("parse = %v", err)
			}
		})
	}
}

func TestRemoteID(t *testing.T) {
	t.Parallel()
	t.Run("Should bind original IDs to the full sender key with a zero separator", func(t *testing.T) {
		t.Parallel()
		const sender = "cmp:source/session"
		sum := sha256.Sum256([]byte("cmp:source/session\x00message"))
		want := "r." + hex.EncodeToString(sum[:])[:32]
		if got := RemoteID(sender, "message"); got != want {
			t.Fatalf("remote ID = %q, want %q", got, want)
		}
		for _, other := range []string{"cmp:other/session", "dev:source/session", "cmp:source/other"} {
			if RemoteID(other, "message") == want {
				t.Fatalf("same ID for sender %q", other)
			}
		}
		if RemoteID(sender+"m", "essage") == want || RemoteID(sender, "retry") == want {
			t.Fatal("different original IDs share a remote ID")
		}
	})
}
