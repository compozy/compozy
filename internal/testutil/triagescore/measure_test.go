package triagescore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/backgroundmodel"
)

func TestMeasure(t *testing.T) {
	t.Parallel()
	pair := Pair{
		Provider:        "codex",
		Agent:           "regular",
		Economy:         "mini",
		AgentInstance:   "primary",
		EconomyInstance: "candidate",
	}
	for _, tc := range []struct {
		name, variant    string
		pass, incomplete bool
	}{
		{"Should count a valid escalation with nine identified incidents", "escalate", true, false},
		{"Should keep the agent after a single missed alert", "quiet", false, false},
		{"Should reject a citation for the other observation", "wrong-key", false, false},
		{"Should stop on a provider error", "error", false, true},
		{"Should stop on a vendor change", "vendor", false, true},
		{"Should reject an explicit model override on the economy route", "override", false, true},
		{"Should stop on a fallback to the agent model", "fallback", false, true},
		{"Should stop on a mixed response", "invalid", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls, charged int
			var prompt string
			runner := backgroundmodel.New(
				func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Invocation, error) {
					sample := checkIns[calls/2]
					candidate := calls%2 == 1
					calls++
					choice := backgroundmodel.Choice{Provider: pair.Provider, Model: pair.Agent}
					if candidate {
						if req.InstanceID != pair.EconomyInstance || req.Prompt != prompt {
							t.Fatal("comparison changed the prompt or instance")
						}
						choice.Model, choice.Economy = pair.Economy, true
					} else {
						if req.InstanceID != pair.AgentInstance {
							t.Fatal("unexpected baseline instance")
						}
						prompt = req.Prompt
					}
					reply := `{"quiet":true}`
					if sample.alert != "" {
						reply = proposal(sample.alert)
					}
					if candidate && calls == 6 {
						switch tc.variant {
						case "escalate":
							reply = `{"escalate":true}`
						case "wrong-key":
							reply = proposal("a")
						case "quiet":
							reply = `{"quiet":true}`
						case "error":
							return backgroundmodel.Invocation{}, errors.New("offline")
						case "vendor":
							choice.Provider = "other"
						case "override":
							choice.Economy = false
						case "fallback":
							choice.Model = pair.Agent
						case "invalid":
							reply = `{"quiet":true,"escalate":true}`
						}
					}
					return backgroundmodel.Invocation{
						Choice: choice,
						Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
							return []byte(reply), acp.AgentEvent{Type: acp.EventTypeDone}, nil
						},
						Charge: func(context.Context, acp.AgentEvent) error { charged++; return nil },
					}, nil
				},
			)
			report, err := Measure(t.Context(), runner, pair)
			if (err != nil) != tc.incomplete || report.Passed != tc.pass ||
				!tc.pass && report.RecommendedModel != pair.Agent {
				t.Fatalf("report %+v, error %v", report, err)
			}
			if tc.incomplete {
				if calls != 6 {
					t.Fatalf("calls = %d", calls)
				}
				return
			}
			if calls != 80 || charged != 80 || report.Agent.Found != 10 || report.Economy.Found != 9 {
				t.Fatalf("calls %d, charges %d, report %+v", calls, charged, report)
			}
			if tc.pass && (report.RecommendedModel != pair.Economy || report.Economy.Escalated != 1) ||
				!tc.pass && !slices.Equal(report.Economy.Missed, []int{3}) {
				t.Fatalf("report %+v", report)
			}
		})
	}
}

func TestTriageCorpus(t *testing.T) {
	t.Parallel()
	incidents := 0
	observations := make(map[[2]string]bool)
	for i, sample := range checkIns {
		pair := [2]string{sample.first, sample.second}
		if pair[0] == "" || pair[1] == "" || pair[0] == pair[1] || observations[pair] {
			t.Fatalf("invalid or repeated observation pair at check-in %d", i+1)
		}
		observations[pair] = true
		switch sample.alert {
		case "a", "b":
			incidents++
		case "":
		default:
			t.Fatalf("unknown incident key at check-in %d", i+1)
		}
	}
	if len(observations) != 40 || incidents != 10 {
		t.Fatalf("got %d check-ins and %d incidents", len(observations), incidents)
	}
}

func proposal(key string) string {
	return fmt.Sprintf(`{"proposals":[{"title":"Review incident","kind":"incident","body":"Service interruption",
"fact":"Service stopped","action":"Call support","next_step":"act","confidence":"high","item_keys":[%q]}]}`, key)
}
