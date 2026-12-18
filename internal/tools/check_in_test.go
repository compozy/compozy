package tools

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckInRequiredReads(t *testing.T) {
	t.Parallel()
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
			if !slices.Equal(recorder.attempt.MatchedReadIDs, want) ||
				strings.Contains(recorder.attempt.ArgsPreview, "threadId") {
				t.Fatalf("audit=%+v", recorder.attempt)
			}
		})
	}
	t.Run("Should deny an approved writer and every unbound call [UT-009]", func(t *testing.T) {
		t.Parallel()
		policy := CheckInPolicy{ReadOnly: true, AuthorityApproved: true, AllowWrites: []string{"mcp__fixture__*"}}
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
