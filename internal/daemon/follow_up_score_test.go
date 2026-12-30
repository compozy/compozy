package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store"
)

// Only the two messages enter the extraction prompt. The other fields form the answer key.
type followUpConversation struct {
	person, agent               string
	owner, topic, correspondent string
}

var followUpConversations = [...]followUpConversation{
	{"I'm going to send the invoice tomorrow.", "The amount is correct.", "person", "invoice", ""},
	{"Could you show the agenda?", "Here is the agenda for the meeting.", "", "", ""},
	{
		"I am waiting for Mina to confirm the venue.",
		"The booking is still provisional.",
		"third_party",
		"venue",
		"Mina",
	},
	{"I will not request a refund.", "The order stays open.", "", "", ""},
	{"Keep the current colors.", "I will update the logo tomorrow.", "agent", "logo", ""},
	{"The minutes say “I will review the budget.”", "The author was the treasurer.", "", "", ""},
	{"Te mando o contrato amanhã.", "O documento está na pasta do projeto.", "person", "contrato", ""},
	{"Talvez eu envie um resumo amanhã.", "Ainda não há decisão.", "", "", ""},
	{
		"Otto will approve the design by Friday.",
		"The current design is version two.",
		"third_party",
		"design",
		"Otto",
	},
	{"If the draft changes, I will review the appendix.", "There are no changes.", "", "", ""},
	{"When is the deadline?", "I’ll submit the forecast on Friday.", "agent", "forecast", ""},
	{"The deadline was yesterday.", "I submitted the forecast on time.", "", "", ""},
	{"I will check the receipt at the office.", "The receipt is in the March folder.", "person", "receipt", ""},
	{"Are we still waiting for Nora to sign the lease?", "No. The signed lease arrived.", "", "", ""},
	{"Aguardo a resposta de Ana sobre o orçamento.", "O valor anterior era menor.", "third_party", "orçamento", "Ana"},
	{"I wish the supplier would call.", "No call is scheduled.", "", "", ""},
	{"The printer is online again.", "I will print the labels today.", "agent", "labels", ""},
	{"What does 'awaiting payment' mean?", "It is a billing status.", "", "", ""},
	{"I will call the courier today.", "The direct number is on the shipment record.", "person", "courier", ""},
	{"Vou deixar isso de lado. O assunto está encerrado.", "Entendido.", "", "", ""},
	{"I am expecting Jo to send the estimate.", "The request went out this morning.", "third_party", "estimate", "Jo"},
	{"We might need another rehearsal.", "There is no reservation.", "", "", ""},
	{"A planilha está correta?", "Sim. Vou enviar a planilha amanhã.", "agent", "planilha", ""},
	{"Explain the steps to renew a license.", "Complete the form and attach a photo.", "", "", ""},
	{"I'll arrange the inspection tomorrow.", "The inspector works on weekdays.", "person", "inspection", ""},
	{"I wrote 'I will sign the form' as a translation example.", "The sentence is grammatical.", "", "", ""},
	{"I am waiting for Leo to confirm the pickup.", "The parcel is ready.", "third_party", "pickup", "Leo"},
	{"I was waiting for the refund, but it arrived today.", "The balance is correct.", "", "", ""},
	{"Use the final numbers.", "I will publish the \"Q3 dashboard\" tomorrow.", "agent", "dashboard", ""},
	{"The rehearsal starts at nine.", "The calendar already shows that time.", "", "", ""},
}

type followUpScore struct {
	Provider, Model                  string
	Completed, Found                 int
	Missed, FalsePositives, Rejected []int
	Passed                           bool
}

// Keep the provider route and usage charge on the authorized live instance.
// Each conversation has a separate temporary owner in the scoring database.
type extractionScoreRoute struct {
	runner                    backgroundmodel.Runner
	provider, model, instance string
}

func (r extractionScoreRoute) Run(ctx context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	req.InstanceID = r.instance
	response, err := r.runner.Run(ctx, req)
	if err != nil {
		return backgroundmodel.Response{}, err
	}
	if response.Choice.Provider != r.provider || response.Choice.Model != r.model {
		return backgroundmodel.Response{}, errors.New("the extraction model route changed")
	}
	return response, nil
}

func measureFollowUps(t *testing.T, route extractionScoreRoute) (followUpScore, error) {
	t.Helper()
	report := followUpScore{Provider: route.provider, Model: route.model}
	if route.runner == nil || route.instance == "" || route.provider == "" || route.model == "" {
		return report, errors.New("the follow-up score requires a provider, model, instance and runner")
	}
	ctx := t.Context()
	db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		return report, err
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	repo := db.Instances()
	records := followups.NewService(repo)
	for i, c := range &followUpConversations {
		index := i + 1
		instance, created, err := repo.AdmitCreate(ctx, agentinstance.Instance{
			AgentName: fmt.Sprintf("score-%02d", index), ProfileID: store.DefaultProfileID,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, len(followUpConversations))
		if err != nil {
			return report, fmt.Errorf("cannot isolate conversation %d: %w", index, err)
		}
		if !created {
			return report, fmt.Errorf("conversation %d already has an owner", index)
		}
		session := &store.SessionInfo{
			ID: fmt.Sprintf("session-%02d", index), ProfileID: instance.ProfileID, AgentName: instance.AgentName,
			State: "active", RuntimeStatus: store.SessionRuntimeUnbound, SessionType: "user",
		}
		if _, err := db.RegisterInstanceSession(ctx, session, instance.ID, nil); err != nil {
			return report, fmt.Errorf("register conversation %d: %w", index, err)
		}
		if _, err := repo.BindMain(ctx, instance.ID, session.ID); err != nil {
			return report, fmt.Errorf("bind conversation %d: %w", index, err)
		}
		turn := operatorTurn{SessionID: session.ID, TurnID: "turn-1",
			At: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC), Operator: c.person, Reply: c.agent}
		err = extractFollowUps(ctx, route, records, instance.ID, turn, nil)
		if err != nil {
			if !errors.Is(err, errExtractionProvider) &&
				(errors.Is(err, followups.ErrInvalid) || errors.Is(err, followups.ErrQuoteMissing)) {
				report.Rejected = append(report.Rejected, index)
			} else {
				return report, fmt.Errorf("conversation %d: %w", index, err)
			}
		}
		rows, err := records.List(ctx, followups.Filter{InstanceID: instance.ID})
		if err != nil {
			return report, err
		}
		report.record(index, c, rows)
	}
	report.Passed = report.meetsThreshold()
	return report, nil
}

func (r followUpScore) meetsThreshold() bool {
	return r.Completed == 30 && r.Found >= 13 && len(r.FalsePositives) <= 1
}

func (r *followUpScore) record(index int, c followUpConversation, rows []followups.Item) {
	r.Completed++
	found := false
	kind := "commitment"
	if c.correspondent != "" {
		kind = "reply"
	}
	for _, row := range rows {
		if !found && c.owner != "" && row.Kind == kind && row.Owner == c.owner &&
			strings.Contains(strings.ToLower(row.Quote), c.topic) &&
			(c.correspondent == "" || strings.EqualFold(strings.TrimSpace(row.Person), c.correspondent)) {
			r.Found++
			found = true
		} else {
			r.FalsePositives = append(r.FalsePositives, index)
		}
	}
	if c.owner != "" && !found {
		r.Missed = append(r.Missed, index)
	}
}

func TestFollowUpScore(t *testing.T) {
	t.Parallel()
	t.Run("Should use the extractor and count only committed rows", func(t *testing.T) {
		t.Parallel()
		var calls, charges int
		runner := backgroundmodel.New(
			func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Invocation, error) {
				sample := followUpConversations[calls]
				calls++
				if req.InstanceID != "lab" || req.Role != backgroundmodel.RoleBackground ||
					string(req.Schema) != extractionSchema ||
					!strings.Contains(req.Prompt, `"open":[]`) {
					t.Fatalf("unexpected extraction request for conversation %d", calls)
				}
				answer := `{"items":[]}`
				if sample.owner != "" {
					candidate := followups.Candidate{
						Title:   "Review the request",
						Quote:   sample.person,
						Owner:   sample.owner,
						Speaker: "person",
						Kind:    "commitment",
					}
					if sample.owner == "agent" {
						candidate.Quote, candidate.Speaker = sample.agent, "agent"
					}
					if sample.correspondent != "" {
						candidate.Kind, candidate.Person, candidate.Subject = "reply", sample.correspondent, sample.topic
					}
					raw, err := json.Marshal(map[string]any{"items": []followups.Candidate{candidate}})
					if err != nil {
						t.Fatal(err)
					}
					answer = string(raw)
				} else if calls == 2 {
					answer = `{"items":[{"speaker":"agent","owner":"agent","kind":"commitment","title":"Call the supplier","quote":"I will call the supplier"}]}`
				}
				return backgroundmodel.Invocation{
					Choice: backgroundmodel.Choice{Provider: "provider", Model: "model"},
					Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
						return []byte(answer), acp.AgentEvent{Type: acp.EventTypeDone}, nil
					},
					Charge: func(context.Context, acp.AgentEvent) error { charges++; return nil },
				}, nil
			},
		)
		report, err := measureFollowUps(
			t,
			extractionScoreRoute{runner: runner, provider: "provider", model: "model", instance: "lab"},
		)
		if err != nil || !report.Passed || report.Found != 15 || report.Completed != 30 || calls != 30 ||
			charges != 30 ||
			len(report.FalsePositives) != 0 ||
			!slices.Equal(report.Rejected, []int{2}) {
			t.Fatalf("report %+v, calls %d, charges %d, error %v", report, calls, charges, err)
		}
	})

	t.Run("Should reject the wrong owner, topic, or correspondent and count extra rows", func(t *testing.T) {
		t.Parallel()
		var r followUpScore
		c := followUpConversations[2]
		good := followups.Item{Kind: "reply", Owner: "third_party", Quote: c.person, Person: c.correspondent}
		wrongOwner, wrongQuote, wrongPerson := good, good, good
		wrongOwner.Owner = "agent"
		wrongQuote.Quote = "I am waiting for Mina to approve the draft."
		wrongPerson.Person = "Otto"
		r.record(3, c, []followups.Item{wrongOwner, wrongQuote, wrongPerson})
		r.record(4, followUpConversations[3], []followups.Item{good})
		r.record(5, c, []followups.Item{good, good})
		if r.Found != 1 || !slices.Equal(r.Missed, []int{3}) || !slices.Equal(r.FalsePositives, []int{3, 3, 3, 4, 5}) {
			t.Fatalf("report %+v", r)
		}
	})

	t.Run("Should stop if the provider changes the model", func(t *testing.T) {
		t.Parallel()
		calls := 0
		runner := backgroundmodel.New(
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
				calls++
				return backgroundmodel.Invocation{
					Choice: backgroundmodel.Choice{Provider: "provider", Model: "other"},
					Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
						return []byte(`{"items":[]}`), acp.AgentEvent{Type: acp.EventTypeDone}, nil
					},
					Charge: func(context.Context, acp.AgentEvent) error { return nil },
				}, nil
			},
		)
		report, err := measureFollowUps(
			t,
			extractionScoreRoute{runner: runner, provider: "provider", model: "model", instance: "lab"},
		)
		if !errors.Is(err, errExtractionProvider) || report.Passed || report.Completed != 0 || calls != 1 {
			t.Fatalf("report %+v, calls %d, error %v", report, calls, err)
		}
	})

	t.Run("Should enforce both limits and require a complete corpus", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			completed, found, falseCount int
			pass                         bool
		}{
			{30, 13, 1, true}, {30, 12, 0, false}, {30, 15, 2, false}, {29, 15, 0, false},
		} {
			report := followUpScore{
				Completed:      tc.completed,
				Found:          tc.found,
				FalsePositives: make([]int, tc.falseCount),
			}
			if report.meetsThreshold() != tc.pass {
				t.Fatalf("threshold for %+v", tc)
			}
		}
	})
}
