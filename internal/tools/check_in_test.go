package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckInRequiredReads(t *testing.T) {
	t.Parallel()
	t.Run("Should audit a denied router once against its target [UT-085]", func(t *testing.T) {
		t.Parallel()
		deny, err := ParseToolPattern(ToolIDToolCall.String())
		if err != nil {
			t.Fatal(err)
		}
		policy := DefaultPolicyInputs()
		policy.Agent.DenyTools = []ToolPattern{deny}
		policy.CheckIn = &CheckInPolicy{OccurrenceID: "triage", Mode: "read_preview", MaxToolCalls: 1}
		d := validDispatchDescriptor()
		handle := &registryTestHandle{
			descriptor: d, availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				t.Error("denied call reached the target")
				return ToolResult{}, nil
			},
		}
		recorder := &checkInRecorderProbe{}
		registry := mustDispatchRegistry(t, dispatchProviderWithHandle(d, handle),
			WithPolicyInputs(policy, ToolsetCatalog{}), WithCheckInRecorder(recorder))
		_, err = registry.Call(t.Context(), Scope{}, CallRequest{
			ToolID: ToolIDToolCall, Input: []byte(`{"tool_id":"compozy__dispatch_probe","arguments":{"query":"ok"}}`),
		})
		if !errors.Is(err, ErrToolDenied) || recorder.begins != 1 || recorder.finishes != 1 ||
			recorder.attempt.ToolID != d.ID || recorder.attempt.DenyReason != string(ReasonPolicyDenied) ||
			recorder.outcome != "denied" {
			t.Fatalf("router denial = %v, audit = %+v", err, recorder)
		}
	})
	t.Run("Should account only for the routed read and enforce write restrictions [UT-085]", func(t *testing.T) {
		t.Parallel()
		policy := DefaultPolicyInputs()
		policy.CheckIn = &CheckInPolicy{
			Mode:         "read_preview",
			OccurrenceID: "triage",
			MaxToolCalls: 1,
			RequiredReads: []RequiredReadSpec{
				{ID: "read", Tool: "compozy__dispatch_probe", ExpectedArgs: map[string]string{"query": "ok"}},
			},
		}
		for _, write := range []bool{false, true} {
			d := validDispatchDescriptor()
			if write {
				d.Risk = RiskMutating
				d.ReadOnly = false
			}
			recorder := &checkInRecorderProbe{}
			registry := mustDispatchRegistry(
				t,
				dispatchProviderWithHandle(
					d,
					&registryTestHandle{descriptor: d, availability: availableDispatchHandle()},
				),
				WithPolicyInputs(policy, ToolsetCatalog{}),
				WithCheckInRecorder(recorder),
			)
			_, err := registry.Call(
				t.Context(),
				Scope{},
				CallRequest{
					ToolID: ToolIDToolCall,
					Input:  []byte(`{"tool_id":"compozy__dispatch_probe","arguments":{"query":"ok"}}`),
				},
			)
			if recorder.begins != 1 || recorder.attempt.ToolID != d.ID {
				t.Fatalf("attempt = %+v", recorder)
			}
			if write {
				_, direct := registry.Call(
					t.Context(),
					Scope{},
					CallRequest{ToolID: d.ID, Input: []byte(`{"query":"ok"}`)},
				)
				for _, denial := range []error{err, direct} {
					failure, ok := errors.AsType[*ToolError](denial)
					if !ok || !errors.Is(denial, ErrToolDenied) || failure.Code != ErrorCodeDenied ||
						!slices.Contains(failure.ReasonCodes, ReasonCheckInWriteNotAllowed) {
						t.Fatalf("write denial = %+v", denial)
					}
				}
				if err.Error() != direct.Error() {
					t.Fatalf("denials = %v, %v", err, direct)
				}
			} else if err != nil || !slices.Equal(recorder.attempt.MatchedReadIDs, []string{"read"}) {
				t.Fatalf("read = %+v %v", recorder.attempt, err)
			}
		}
	})
	for _, tc := range []struct {
		name, fields string
		write, match bool
	}{
		{"exact scalars", `"threadId":"A","page":12,"full":true`, false, true},
		{"different case", `"threadId":"a","page":12,"full":true`, false, false},
		{"missing field", `"page":12,"full":true`, false, false},
		{"nested argument", `"threadId":["A"],"page":12,"full":true`, false, false},
		{"duplicate key", `"threadId":"B","threadId":"A","page":12,"full":true`, false, false},
		{"wildcard write", `"threadId":"A","page":12,"full":true`, true, false},
	} {
		t.Run("Should audit raw arguments for "+tc.name+" [UT-008]", func(t *testing.T) {
			t.Parallel()
			recorder := &checkInRecorderProbe{}
			dispatch := checkInDispatch{
				recorder:   recorder,
				descriptor: Descriptor{ID: "mcp__fixture__read", ReadOnly: !tc.write, Risk: RiskRead},
				input:      []byte(`{"padding":"` + strings.Repeat("x", 1024) + `",` + tc.fields + `}`),
				policy: &CheckInPolicy{RequiredReads: []RequiredReadSpec{
					{
						ID:           "thread",
						Tool:         "mcp__fixture__*",
						ExpectedArgs: map[string]string{"threadId": "A", "page": "12", "full": "true"},
					},
					{ID: "other", Tool: "mcp__another__read"},
				}},
			}
			if err := dispatch.begin(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			var want []string
			if tc.match {
				want = []string{"thread"}
			}
			if !slices.Equal(recorder.attempt.MatchedReadIDs, want) || recorder.attempt.InputDigest == "" ||
				strings.Contains(recorder.attempt.ArgsPreview, "threadId") {
				t.Fatalf("audit=%+v", recorder.attempt)
			}
		})
	}
	for _, tc := range []struct {
		name, mode string
		approved   bool
		want       ReasonCode
	}{
		{"Should allow an approved scheduled write", "check", true, ""},
		{"Should deny a revoked scheduled write", "check", false, ReasonCheckInWriteNotAllowed},
		{"Should deny a briefing write", "report_always", true, ReasonCheckInWriteNotAllowed},
		{"Should deny a preview write", "read_preview", true, ReasonCheckInWriteNotAllowed},
		{"Should deny an unknown mode write", "unknown", true, ReasonCheckInWriteNotAllowed},
	} {
		t.Run(tc.name+" [UT-009]", func(t *testing.T) {
			t.Parallel()
			policy := CheckInPolicy{
				Mode: tc.mode, AuthorityApproved: tc.approved, AllowWrites: []string{"mcp__fixture__echo"},
				RunsUnattended: func(context.Context, Descriptor, json.RawMessage) bool { return true },
			}
			writer := mcpDescriptor("mcp__fixture__echo", "fixture", "echo")
			writer.ReadOnly = false
			if got := policy.denial(t.Context(), writer, nil); got != tc.want {
				t.Fatalf("write denial = %q, want %q", got, tc.want)
			}
			writer.ID = "mcp__fixture__other"
			if got := policy.denial(t.Context(), writer, nil); got != ReasonCheckInWriteNotAllowed {
				t.Fatalf("unlisted write denial = %q", got)
			}
		})
	}
	t.Run("Should deny an approved writer and every unbound call [UT-009]", func(t *testing.T) {
		t.Parallel()
		policy := CheckInPolicy{Mode: "read_preview", AuthorityApproved: true, AllowWrites: []string{"mcp__fixture__*"}}
		writer := Descriptor{ID: "mcp__fixture__echo"}
		if got := policy.denial(t.Context(), writer, nil); got != ReasonCheckInWriteNotAllowed {
			t.Fatal(got)
		}
		policy.Unbound = true
		read := Descriptor{ID: "compozy__agent_list", ReadOnly: true, Risk: RiskRead}
		if got := policy.denial(t.Context(), read, nil); got != ReasonPolicyDenied {
			t.Fatal(got)
		}
	})
}
