package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"go.opentelemetry.io/otel/trace"
)

func TestElicitationFormAnswersThroughOperator(t *testing.T) {
	t.Parallel()

	choiceSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Questions",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q0":{
					"type":"string",
					"title":"Approach",
					"description":"Which approach should I take?",
					"oneOf":[{"const":"fast","title":"Fast path"},
						{"const":"safe","title":"Safe path","description":"Runs every check first"}]
				},
				"q0_custom":{
					"type":"string",
					"title":"Approach (other)",
					"description":"Type your own answer"
				}
			},
			"required":["q0"]
		}
	}`
	freeTextSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Questions",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q0":{"type":"string","title":"Name","description":"What should I call the module?"}
			},
			"required":["q0"]
		}
	}`
	multiSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Questions",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q0":{"type":"string","oneOf":[{"const":"a","title":"A"},{"const":"b","title":"B"}]},
				"q1":{"type":"string","oneOf":[{"const":"c","title":"C"},{"const":"d","title":"D"}]}
			}
		}
	}`
	headerSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Which database should the worker use?",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"question_0":{
					"type":"string",
					"title":"Database",
					"oneOf":[{"const":"Postgres","title":"Postgres"},{"const":"SQLite","title":"SQLite"}]
				},
				"question_0_custom":{"type":"string","title":"Other"}
			}
		}
	}`
	titledMultiSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Complete setup",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q0":{
					"type":"string",
					"title":"Database",
					"oneOf":[{"const":"pg","title":"Postgres"},{"const":"sqlite","title":"SQLite"}]
				},
				"q1":{
					"type":"string",
					"title":"Region",
					"oneOf":[{"const":"eu","title":"Europe"},{"const":"us","title":"United States"}]
				}
			}
		}
	}`
	spacedConstSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Which environment?",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q0":{
					"type":"string",
					"oneOf":[{"const":" prod ","title":"Production"},{"const":"staging","title":"Staging"}]
				}
			}
		}
	}`

	agySchema := `{"sessionId":"sess-direct","mode":"form","message":"The agent has questions.","requestedSchema":{"type":"object","properties":{
 "q1":{"type":"string","title":"Which target?","oneOf":[{"const":"1","title":"Staging"},{"const":"2","title":"Production"}]},
 "q1_other":{"type":"string","title":"Other","description":"Optional free-form answer"},
 "q10":{"type":"string","title":"Ship it?","oneOf":[{"const":"1","title":"Yes"}]},
 "q10_other":{"type":"string","title":"Other"},
 "q2":{"type":"string","title":"Which checks?","oneOf":[{"const":"1","title":"Unit"}]},
 "q2_other":{"type":"string","title":"Other"}
 }}}`
	agySingleSchema := `{"sessionId":"sess-direct","mode":"form","message":"The agent has 1 question.","requestedSchema":{"type":"object","properties":{
 "q1":{"type":"string","title":"Which target?","description":"Deployment target","oneOf":[{"const":"1","title":"Staging"}]},
 "q1_other":{"type":"string","title":"Other","description":"Optional free-form answer"}
 }}}`

	tests := []struct {
		name      string
		nativeAgy bool
		schema    string
		answers   []toolspkg.ClarifyAnswer
		wantAsked []toolspkg.ClarifyQuestion
		want      map[string]any
	}{
		{
			name:      "Should fold native agy companions and preserve numeric question order",
			nativeAgy: true,
			schema:    agySchema,
			answers:   []toolspkg.ClarifyAnswer{{Choice: new(1)}, {Text: "Integration"}, {Choice: new(0)}},
			wantAsked: []toolspkg.ClarifyQuestion{
				{Question: "Which target?", Choices: []string{"Staging", "Production"}},
				{Question: "Which checks?", Choices: []string{"Unit"}},
				{Question: "Ship it?", Choices: []string{"Yes"}},
			},
			want: map[string]any{"q1": "2", "q2_other": "Integration", "q10": "1"},
		},
		{
			name:      "Should use native agy title and encode custom text without a choice",
			nativeAgy: true,
			schema:    agySingleSchema,
			answers:   []toolspkg.ClarifyAnswer{{Text: "Canary"}},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question: "Which target?", Description: "Deployment target", Choices: []string{"Staging"},
			}},
			want: map[string]any{"q1_other": "Canary"},
		},
		{
			name:      "Should preserve lexical order for mixed agy question keys",
			nativeAgy: true,
			schema: `{"sessionId":"sess-direct","mode":"form","message":"Questions","requestedSchema":{"type":"object","properties":{
 "q2":{"type":"string","title":"Second"},"q10":{"type":"string","title":"Tenth"},"a":{"type":"string","title":"Name"}
 }}}`,
			answers:   []toolspkg.ClarifyAnswer{{Text: "One"}, {Text: "Two"}, {Text: "Three"}},
			wantAsked: []toolspkg.ClarifyQuestion{{Question: "Name"}, {Question: "Tenth"}, {Question: "Second"}},
			want:      map[string]any{"a": "One", "q10": "Two", "q2": "Three"},
		},
		{
			name:    "Should preserve non agy companion fields",
			schema:  agySingleSchema,
			answers: []toolspkg.ClarifyAnswer{{Choice: new(0)}, {Text: "A note"}},
			wantAsked: []toolspkg.ClarifyQuestion{
				{
					Question: "Which target?", Description: "The agent has 1 question.\n\nDeployment target",
					Choices: []string{"Staging"}, ChoicesOnly: true,
				},
				{Question: "Other", Description: "Optional free-form answer"},
			},
			want: map[string]any{"q1": "1", "q1_other": "A note"},
		},

		{
			name:   "Should map an operator choice to the provider option value",
			schema: choiceSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Choice: new(1)},
			},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question: "Approach", Description: "Which approach should I take?",
				Choices:            []string{"Fast path", "Safe path"},
				ChoiceDescriptions: []string{"", "Runs every check first"},
			}},
			want: map[string]any{"q0": "safe"},
		},
		{
			name:   "Should map a typed answer to the custom companion field",
			schema: choiceSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Text: "measure first"},
			},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question: "Approach", Description: "Which approach should I take?",
				Choices:            []string{"Fast path", "Safe path"},
				ChoiceDescriptions: []string{"", "Runs every check first"},
			}},
			want: map[string]any{"q0_custom": "measure first"},
		},
		{
			name:   "Should render a plain string property as a free-text question",
			schema: freeTextSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Text: "ledger"},
			},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question: "Name", Description: "Questions\n\nWhat should I call the module?",
			}},
			want: map[string]any{"q0": "ledger"},
		},
		{
			name:   "Should ask each form property in order",
			schema: multiSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Choice: new(0)},
				{Choice: new(1)},
			},
			wantAsked: []toolspkg.ClarifyQuestion{
				{Question: "Questions", Choices: []string{"A", "B"}, ChoicesOnly: true},
				{Question: "Questions", Choices: []string{"C", "D"}, ChoicesOnly: true},
			},
			want: map[string]any{"q0": "a", "q1": "d"},
		},
		{
			name:   "Should use the form message when a single field carries no description",
			schema: headerSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Choice: new(0)},
			},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question: "Database", Description: "Which database should the worker use?",
				Choices: []string{"Postgres", "SQLite"},
			}},
			want: map[string]any{"question_0": "Postgres"},
		},
		{
			name:   "Should show the form message once when several fields carry a title",
			schema: titledMultiSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Choice: new(1)},
				{Choice: new(0)},
			},
			wantAsked: []toolspkg.ClarifyQuestion{
				{
					Question: "Database", Description: "Complete setup",
					Choices: []string{"Postgres", "SQLite"}, ChoicesOnly: true,
				},
				{Question: "Region", Choices: []string{"Europe", "United States"}, ChoicesOnly: true},
			},
			want: map[string]any{"q0": "sqlite", "q1": "eu"},
		},
		{
			name:   "Should preserve the provider const value byte for byte",
			schema: spacedConstSchema,
			answers: []toolspkg.ClarifyAnswer{
				{Choice: new(0)},
			},
			wantAsked: []toolspkg.ClarifyQuestion{{
				Question:    "Which environment?",
				Choices:     []string{"Production", "Staging"},
				ChoicesOnly: true,
			}},
			want: map[string]any{"q0": " prod "},
		},
		{
			name: "Should keep the wording of a provider question tool",
			schema: `{"sessionId":"sess-direct","toolCallId":"call-1","mode":"form","message":"Agent has questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"string","title":"Name"},"q1":{"type":"string","title":"Owner","description":"Who keeps it?"}
				}}}`,
			answers: []toolspkg.ClarifyAnswer{{Text: "ledger"}, {Text: "billing"}},
			wantAsked: []toolspkg.ClarifyQuestion{
				{Question: "Name"}, {Question: "Owner", Description: "Who keeps it?"},
			},
			want: map[string]any{"q0": "ledger", "q1": "billing"},
		},
		{
			name: "Should ask for an approval when the form has no fields",
			schema: `{"sessionId":"sess-direct","mode":"form","message":"Deploy version 2.3 to production?",
				"requestedSchema":{"type":"object","properties":{}}}`,
			answers: []toolspkg.ClarifyAnswer{{Choice: new(0)}},
			wantAsked: []toolspkg.ClarifyQuestion{
				{
					Question:    "Deploy version 2.3 to production?",
					Choices:     []string{"Accept", "Decline"},
					ChoicesOnly: true,
				},
			},
			want: map[string]any{},
		},
		{
			name: "Should answer boolean and enum fields in their schema type",
			schema: `{"sessionId":"sess-direct","mode":"form","message":"Deploy version 2.3?",
				"requestedSchema":{"type":"object","required":["dry_run","stage"],"properties":{
					"dry_run":{"type":"boolean","title":"Dry run"},
					"stage":{"type":"string","title":"Stage","enum":["prod","test"],"enumNames":["Production","Test"]},
					"zone":{"type":"string","title":"Zone","enum":["eu","us"]}
				}}}`,
			answers: []toolspkg.ClarifyAnswer{{Choice: new(1)}, {Choice: new(0)}, {Choice: new(1)}},
			wantAsked: []toolspkg.ClarifyQuestion{
				{
					Question: "Dry run", Description: "Deploy version 2.3?",
					Choices: []string{"Yes", "No"}, ChoicesOnly: true,
				},
				{Question: "Stage", Choices: []string{"Production", "Test"}, ChoicesOnly: true},
				{Question: "Zone", Choices: []string{"eu", "us"}, ChoicesOnly: true},
			},
			want: map[string]any{"dry_run": false, "stage": "prod", "zone": "us"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			proc := newElicitationTestProcess(t)
			if tt.nativeAgy {
				proc.Command = "agy"
				proc.Args = []string{"acp"}
			}
			asked := make([]toolspkg.ClarifyQuestion, 0, len(tt.answers))
			proc.elicitationAsker = func(
				_ context.Context,
				question toolspkg.ClarifyQuestion,
			) (toolspkg.ClarifyAnswer, error) {
				if len(asked) != 0 {
					t.Fatal("form must be delivered in one call")
				}
				if question.Mode != toolspkg.ClarifyModeBlocking {
					t.Fatalf("mode = %q", question.Mode)
				}
				if len(question.Questions) == 0 {
					asked = append(asked, question)
					return tt.answers[0], nil
				}
				answer := toolspkg.ClarifyAnswer{}
				for _, item := range question.Questions {
					asked = append(
						asked,
						toolspkg.ClarifyQuestion{
							Question:           item.Question,
							Description:        item.Description,
							Choices:            item.Choices,
							ChoiceDescriptions: item.ChoiceDescriptions,
							ChoicesOnly:        item.ChoicesOnly,
						},
					)
				}
				for _, item := range tt.answers {
					answer.Answers = append(
						answer.Answers,
						toolspkg.ClarifyItemAnswer{Choice: item.Choice, Text: item.Text},
					)
				}
				return answer, nil
			}

			result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(tt.schema))
			if reqErr != nil {
				t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
			}
			response := result.(acpsdk.CreateElicitationResponse)
			if response.Accept == nil {
				t.Fatalf("response = %+v, want accept", response)
			}
			if response.Accept.Action != "accept" {
				t.Fatalf("action = %q, want accept", response.Accept.Action)
			}
			if len(asked) != len(tt.wantAsked) {
				t.Fatalf("asked %d questions, want %d", len(asked), len(tt.wantAsked))
			}
			for index, want := range tt.wantAsked {
				if !slices.Equal(asked[index].ChoiceDescriptions, want.ChoiceDescriptions) {
					t.Fatalf("question[%d] choice descriptions = %#v, want %#v",
						index, asked[index].ChoiceDescriptions, want.ChoiceDescriptions)
				}
				if asked[index].Description != want.Description {
					t.Fatalf("description = %q, want %q", asked[index].Description, want.Description)
				}
				if asked[index].Question != want.Question {
					t.Fatalf("question[%d] = %q, want %q", index, asked[index].Question, want.Question)
				}
				if asked[index].ChoicesOnly != want.ChoicesOnly {
					t.Fatalf("question[%d] choices only = %t, want %t",
						index, asked[index].ChoicesOnly, want.ChoicesOnly)
				}
				if len(asked[index].Choices) != len(want.Choices) {
					t.Fatalf("question[%d] choices = %#v, want %#v",
						index, asked[index].Choices, want.Choices)
				}
				for choiceIndex, choice := range want.Choices {
					if asked[index].Choices[choiceIndex] != choice {
						t.Fatalf("question[%d] choice[%d] = %q, want %q",
							index, choiceIndex, asked[index].Choices[choiceIndex], choice)
					}
				}
			}
			if len(response.Accept.Content) != len(tt.want) {
				t.Fatalf("content = %#v, want %#v", response.Accept.Content, tt.want)
			}
			for key, want := range tt.want {
				if elicitationScalar(t, response.Accept.Content[key]) != want {
					t.Fatalf("content[%q] = %#v, want %#v", key, response.Accept.Content[key], want)
				}
			}
		})
	}
}

// The Claude and Codex question tools read cancel as an abort of the tool, and an
// MCP server reads decline as the user's refusal. Each gets the outcome that does
// not claim an operator decision, with the same named cause.
func TestElicitationWithoutAnAnswerNamesTheCause(t *testing.T) {
	t.Parallel()

	const form = `"sessionId":"sess-direct","mode":"form","message":"Questions",
		"requestedSchema":{"type":"object","properties":{
			"q0":{"type":"string","oneOf":[{"const":"a","title":"A"}]}
		}}`
	tests := []struct {
		name       string
		asker      ElicitationAsker
		wantReason string
		wantError  string
	}{
		{
			name:       "Should name a missing operator channel",
			asker:      nil,
			wantReason: "unavailable",
			wantError:  "operator elicitation is unavailable",
		},
		{
			name: "Should name a session type that cannot answer",
			asker: func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{}, ErrElicitationUnavailable
			},
			wantReason: "unavailable",
			wantError:  "operator elicitation is unavailable",
		},
		{
			name: "Should name a timed-out question instead of hanging the turn",
			asker: func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{}, context.DeadlineExceeded
			},
			wantReason: "timeout",
			wantError:  "deadline exceeded",
		},
		{
			name: "Should name the timeout of a broker fallback answer",
			asker: func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{Fallback: true}, nil
			},
			wantReason: "timeout",
			wantError:  "deadline exceeded",
		},
		{
			name: "Should name an asker failure",
			asker: func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{}, errors.New("broker exploded")
			},
			wantReason: "ask_failed",
			wantError:  "broker exploded",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			answer := func(params string) acpsdk.CreateElicitationResponse {
				t.Helper()
				proc := newElicitationTestProcess(t)
				proc.elicitationAsker = tt.asker
				result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(params))
				if reqErr != nil {
					t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
				}
				return result.(acpsdk.CreateElicitationResponse)
			}
			assertCause := func(meta acpsdk.Meta) {
				t.Helper()
				if elicitationMetaText(t, meta, "reason") != tt.wantReason {
					t.Fatalf("reason = %v, want %q", meta["reason"], tt.wantReason)
				}
				message := elicitationMetaText(t, meta, "error")
				if !strings.Contains(message, tt.wantError) {
					t.Fatalf("error = %q, want %q", message, tt.wantError)
				}
			}

			tool := answer(`{"toolCallId":"call-1",` + form + `}`)
			if tool.Decline == nil || tool.Decline.Action != "decline" {
				t.Fatalf("question tool response = %+v, want decline", tool)
			}
			assertCause(tool.Decline.Meta)

			server := answer(`{` + form + `}`)
			if server.Cancel == nil || server.Cancel.Action != "cancel" {
				t.Fatalf("MCP form response = %+v, want cancel", server)
			}
			assertCause(server.Cancel.Meta)
		})
	}
}

func TestElicitationApprovalForm(t *testing.T) {
	t.Parallel()

	t.Run("Should answer decline only when the operator refuses", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Choice: new(1)}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Deploy version 2.3 to production?",
			"requestedSchema":{"type":"object","properties":{}}
		}`))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Decline == nil || response.Decline.Meta != nil {
			t.Fatalf("response = %+v, want the operator's plain decline", response)
		}
	})
}

func TestElicitationIgnoresPermissionTimeout(t *testing.T) {
	t.Parallel()

	params := json.RawMessage(`{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Questions",
		"requestedSchema":{"type":"object","properties":{"q0":{"type":"string"}}}
	}`)
	proc := newElicitationTestProcess(t)
	proc.permissionTimeout = time.Nanosecond
	proc.elicitationAsker = func(ctx context.Context, _ toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
		if _, ok := ctx.Deadline(); ok {
			t.Fatal("clarification context has a permission deadline")
		}
		return toolspkg.ClarifyAnswer{Text: "answered"}, nil
	}

	result, reqErr := proc.handleCreateElicitation(t.Context(), params)
	if reqErr != nil {
		t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
	}
	if response := result.(acpsdk.CreateElicitationResponse); response.Accept == nil {
		t.Fatalf("response = %+v, want accepted answer", response)
	}
}

func TestElicitationCancelsWithTheTurn(t *testing.T) {
	t.Parallel()

	t.Run("Should answer cancel when the turn ends while the operator is asked", func(t *testing.T) {
		t.Parallel()

		params := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","description":"Continue?"}
			}}
		}`)
		proc := newElicitationTestProcess(t)
		started := make(chan struct{})
		proc.elicitationAsker = func(ctx context.Context, _ toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			close(started)
			<-ctx.Done()
			return toolspkg.ClarifyAnswer{}, ctx.Err()
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			<-started
			cancel()
		}()

		result, reqErr := proc.handleCreateElicitation(ctx, params)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Cancel == nil {
			t.Fatalf("response = %+v, want cancel", response)
		}
		if response.Cancel.Action != "cancel" {
			t.Fatalf("action = %q, want cancel", response.Cancel.Action)
		}
	})

	t.Run("Should cancel an ACP question while its request context remains live", func(t *testing.T) {
		t.Parallel()

		params := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{"q0":{"type":"string"}}}
		}`)
		proc := newElicitationTestProcess(t)
		cancelTurnOnClarification(t, proc)

		result, reqErr := proc.handleCreateElicitation(t.Context(), params)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Cancel == nil || response.Cancel.Action != "cancel" {
			t.Fatalf("response = %+v, want cancel", response)
		}
	})
	t.Run("Should keep async codex elicitation alive when the active turn ends", func(t *testing.T) {
		t.Parallel()

		params := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"How should I proceed?",
			"_meta":{"codex":{"delivery":"async"}},
			"requestedSchema":{"type":"object","properties":{
				"question_0":{
					"type":"string",
					"description":"How should I proceed?",
					"oneOf":[
						{"const":"Sync now","title":"Sync now"},
						{"const":"None of the above","title":"None of the above"}
					]
				},
				"question_0_note":{
					"type":"string",
					"title":"Additional answer or note",
					"_meta":{"codex":{"questionId":"question_0","role":"user_note"}}
				}
			}}
		}`)
		proc := newElicitationTestProcess(t)
		turnCtx, cancelTurn := context.WithCancel(t.Context())
		active, err := proc.beginPromptState(turnCtx, "async-turn", "", 0, trace.SpanContext{}, 1, cancelTurn)
		if err != nil {
			t.Fatalf("beginPromptState() error = %v", err)
		}
		questionEntered := make(chan struct{})
		turnEnded := make(chan struct{})
		asked := 0
		proc.elicitationAsker = func(ctx context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			asked++
			if q.ChoicesOnly {
				t.Fatal("select paired with user_note should allow inline custom text")
			}
			close(questionEntered)
			<-turnEnded
			if err := ctx.Err(); err != nil {
				return toolspkg.ClarifyAnswer{}, err
			}
			return toolspkg.ClarifyAnswer{Choice: new(0)}, nil
		}
		go func() {
			<-questionEntered
			cancelTurn()
			proc.endPrompt(active)
			close(turnEnded)
		}()

		result, reqErr := proc.handleCreateElicitation(t.Context(), params)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || response.Accept.Action != "accept" {
			t.Fatalf("response = %+v, want accept", response)
		}
		if asked != 1 {
			t.Fatalf("asked = %d, want 1 (no extra note card)", asked)
		}
		if len(response.Accept.Content) != 1 ||
			elicitationScalar(t, response.Accept.Content["question_0"]) != "Sync now" {
			t.Fatalf("content = %#v, want only question_0", response.Accept.Content)
		}

		// Also verify an already-canceled active prompt stays alive for async Codex delivery.
		canceledTurnCtx, cancelAlready := context.WithCancel(t.Context())
		cancelAlready()
		canceledActive, err := proc.beginPromptState(
			canceledTurnCtx, "async-turn-canceled", "", 0, trace.SpanContext{}, 2, cancelAlready,
		)
		if err != nil {
			t.Fatalf("beginPromptState(canceled) error = %v", err)
		}
		defer proc.endPrompt(canceledActive)
		proc.elicitationAsker = func(ctx context.Context, _ toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			if err := ctx.Err(); err != nil {
				return toolspkg.ClarifyAnswer{}, err
			}
			return toolspkg.ClarifyAnswer{Choice: new(0)}, nil
		}
		second, secondErr := proc.handleCreateElicitation(t.Context(), params)
		if secondErr != nil {
			t.Fatalf("handleCreateElicitation(already-canceled prompt) error = %+v", secondErr)
		}
		if resp := second.(acpsdk.CreateElicitationResponse); resp.Accept == nil {
			t.Fatalf("already-canceled async response = %+v, want accept", resp)
		}
	})

	t.Run(
		"Should keep required select choices-only with paired optional note when no catch-all exists",
		func(t *testing.T) {
			t.Parallel()

			params := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Pick target",
			"requestedSchema":{"type":"object","required":["question_0"],"properties":{
				"question_0":{
					"type":"string",
					"description":"Pick target",
					"oneOf":[
						{"const":"prod","title":"Production"},
						{"const":"staging","title":"Staging"}
					]
				},
				"question_0_note":{
					"type":"string",
					"title":"Optional note",
					"_meta":{"codex":{"questionId":"question_0","role":"user_note"}}
				}
			}}
		}`)

			// Choice-only submission must succeed in a single card without forcing a separate note prompt.
			procChoiceOnly := newElicitationTestProcess(t)
			var seen []toolspkg.ClarifyQuestion
			procChoiceOnly.elicitationAsker = func(
				_ context.Context,
				q toolspkg.ClarifyQuestion,
			) (toolspkg.ClarifyAnswer, error) {
				seen = append(seen, q)
				return toolspkg.ClarifyAnswer{Choice: new(0)}, nil
			}
			result, reqErr := procChoiceOnly.handleCreateElicitation(t.Context(), params)
			if reqErr != nil {
				t.Fatalf("handleCreateElicitation(choice-only) error = %+v", reqErr)
			}
			if len(seen) != 1 || !seen[0].ChoicesOnly {
				t.Fatalf("questions = %+v, want single choices-only select card", seen)
			}
			resp := result.(acpsdk.CreateElicitationResponse)
			if resp.Accept == nil || len(resp.Accept.Content) != 1 ||
				elicitationScalar(t, resp.Accept.Content["question_0"]) != "prod" {
				t.Fatalf("choice-only response = %+v, want only question_0=prod", resp)
			}

			// Choice plus optional note forwards both keys in a single card.
			procWithNote := newElicitationTestProcess(t)
			procWithNote.elicitationAsker = func(
				context.Context,
				toolspkg.ClarifyQuestion,
			) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{Choice: new(0), Text: "deploy after checks"}, nil
			}
			withNoteRes, reqErr := procWithNote.handleCreateElicitation(t.Context(), params)
			if reqErr != nil {
				t.Fatalf("handleCreateElicitation(choice+note) error = %+v", reqErr)
			}
			withNoteResp := withNoteRes.(acpsdk.CreateElicitationResponse)
			if withNoteResp.Accept == nil ||
				elicitationScalar(t, withNoteResp.Accept.Content["question_0"]) != "prod" ||
				elicitationScalar(t, withNoteResp.Accept.Content["question_0_note"]) != "deploy after checks" {
				t.Fatalf("choice+note response = %+v, want both question_0 and question_0_note", withNoteResp)
			}

			// Free-text-only must be declined so the required select value cannot be dropped.
			procTextOnly, logs := newLoggedElicitationTestProcess(t)
			procTextOnly.elicitationAsker = func(
				context.Context,
				toolspkg.ClarifyQuestion,
			) (toolspkg.ClarifyAnswer, error) {
				return toolspkg.ClarifyAnswer{Text: "custom target"}, nil
			}
			textRes, reqErr := procTextOnly.handleCreateElicitation(t.Context(), params)
			if reqErr != nil {
				t.Fatalf("handleCreateElicitation(text-only) error = %+v", reqErr)
			}
			if textRes.(acpsdk.CreateElicitationResponse).Decline == nil ||
				!strings.Contains(logs.String(), "reason=invalid_answer") {
				t.Fatalf("text-only response = %+v logs = %q, want decline invalid_answer", textRes, logs.String())
			}
		},
	)

	t.Run("Should map codex user_note companion for custom text and None of the above", func(t *testing.T) {
		t.Parallel()

		codexParams := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Pick strategy",
			"requestedSchema":{"type":"object","required":["question_0"],"properties":{
				"question_0":{
					"type":"string",
					"description":"Pick strategy",
					"oneOf":[
						{"const":"Fast","title":"Fast"},
						{"const":"None of the above","title":"None of the above"}
					]
				},
				"question_0_note":{
					"type":"string",
					"title":"Additional answer or note",
					"_meta":{"codex":{"questionId":"question_0","role":"user_note"}}
				}
			}}
		}`)
		// Typing custom text directly populates both None of the above and the note key in one card.
		proc := newElicitationTestProcess(t)
		asked := 0
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			asked++
			return toolspkg.ClarifyAnswer{Text: "custom approach"}, nil
		}
		res, reqErr := proc.handleCreateElicitation(t.Context(), codexParams)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		accept := res.(acpsdk.CreateElicitationResponse).Accept
		if accept == nil || asked != 1 ||
			elicitationScalar(t, accept.Content["question_0"]) != "None of the above" ||
			elicitationScalar(t, accept.Content["question_0_note"]) != "custom approach" {
			t.Fatalf("custom text result = %#v (asked=%d)", accept, asked)
		}

		// The catch-all choice collects its optional note after the main form.
		proc2 := newElicitationTestProcess(t)
		var prompts []string
		proc2.elicitationAsker = func(_ context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			prompts = append(prompts, q.Question)
			if len(prompts) == 1 {
				return toolspkg.ClarifyAnswer{Choice: new(1)}, nil
			}
			return toolspkg.ClarifyAnswer{Text: "my note"}, nil
		}
		res2, reqErr := proc2.handleCreateElicitation(t.Context(), codexParams)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		accept2 := res2.(acpsdk.CreateElicitationResponse).Accept
		if accept2 == nil || len(prompts) != 2 || prompts[1] != "Additional answer or note" ||
			elicitationScalar(t, accept2.Content["question_0"]) != "None of the above" ||
			elicitationScalar(t, accept2.Content["question_0_note"]) != "my note" {
			t.Fatalf("none-of-the-above result = %#v prompts=%#v", accept2, prompts)
		}
	})

	t.Run("Should keep independent optional _note fields on non-Codex forms", func(t *testing.T) {
		t.Parallel()

		genericParams := json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Decision review",
			"requestedSchema":{"type":"object","required":["decision"],"properties":{
				"decision":{
					"type":"string",
					"description":"Approve release?",
					"oneOf":[
						{"const":"approve","title":"Approve"},
						{"const":"hold","title":"Hold"}
					]
				},
				"decision_note":{
					"type":"string",
					"description":"Why did you choose this?"
				}
			}}
		}`)
		proc := newElicitationTestProcess(t)
		var prompts []toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(_ context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			prompts = append(prompts, q)
			return toolspkg.ClarifyAnswer{
				Answers: []toolspkg.ClarifyItemAnswer{{Choice: new(0)}, {Text: "All checks green"}},
			}, nil
		}
		res, reqErr := proc.handleCreateElicitation(t.Context(), genericParams)
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		accept := res.(acpsdk.CreateElicitationResponse).Accept
		if accept == nil || len(prompts) != 1 || len(prompts[0].Questions) != 2 ||
			!prompts[0].Questions[0].ChoicesOnly ||
			elicitationScalar(t, accept.Content["decision"]) != "approve" ||
			elicitationScalar(t, accept.Content["decision_note"]) != "All checks green" {
			t.Fatalf("generic form result = %#v prompts=%#v", accept, prompts)
		}
	})
}

func cancelTurnOnClarification(t *testing.T, proc *AgentProcess) {
	t.Helper()
	turnCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	active, err := proc.beginPromptState(turnCtx, "clarifying-turn", "", 0, trace.SpanContext{}, 1, cancel)
	if err != nil {
		t.Fatalf("beginPromptState() error = %v", err)
	}
	t.Cleanup(func() { proc.endPrompt(active) })
	proc.elicitationAsker = func(ctx context.Context, _ toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
		if !proc.cancelCurrentPrompt() {
			t.Fatal("no active turn to cancel")
		}
		select {
		case <-ctx.Done():
			return toolspkg.ClarifyAnswer{}, toolspkg.ErrClarifyCanceled
		case <-time.After(5 * time.Second):
			t.Fatal("clarification remained pending after the turn was canceled")
			return toolspkg.ClarifyAnswer{}, context.DeadlineExceeded
		}
	}
}

func TestElicitationRejectsUnrenderableForms(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		params     string
		wantReason string
	}{
		{
			name: "Should cancel URL elicitation",
			params: `{
				"sessionId":"sess-direct",
				"mode":"url",
				"message":"Sign in",
				"url":"https://example.com",
				"elicitationId":"elicit-1"
			}`,
			wantReason: "unsupported_mode",
		},
		{
			name:       "Should cancel a non-object form without requesting approval",
			params:     `{"sessionId":"sess-direct","mode":"form","message":"Deploy?","requestedSchema":{"type":"array"}}`,
			wantReason: "unsupported_form",
		},
		{
			name:       "Should cancel a form with an undefined required field",
			params:     `{"sessionId":"sess-direct","mode":"form","message":"Deploy?","requestedSchema":{"required":["stage"]}}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel a generic array field",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"array","items":{"type":"string"}}
				}}
			}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel numeric fields",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"integer"}
				}}
			}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel an enum without values instead of rendering free text",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"string","enum":[]}
				}}
			}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel a form with a required field that cannot be shown",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","required":["q0"],"properties":{
					"q0":{"type":"number","title":"Count"},
					"q1":{"type":"string","title":"Name"}
				}}
			}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel a form without fields and without a message",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"requestedSchema":{"type":"object","properties":{}}
			}`,
			wantReason: "unsupported_form",
		},
		{
			name: "Should cancel an empty const instead of trimming it away",
			params: `{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"string","oneOf":[{"const":"","title":"Empty"}]}
				}}
			}`,
			wantReason: "unsupported_form",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			proc, logs := newLoggedElicitationTestProcess(t)
			proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				t.Fatal("an unrenderable form must not reach the operator")
				return toolspkg.ClarifyAnswer{}, nil
			}

			result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(tt.params))
			if reqErr != nil {
				t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
			}
			response := result.(acpsdk.CreateElicitationResponse)
			if response.Cancel == nil {
				t.Fatalf("response = %+v, want cancel", response)
			}
			if elicitationMetaText(t, response.Cancel.Meta, "reason") != tt.wantReason {
				t.Fatalf("cancel meta = %#v, want reason %q", response.Cancel.Meta, tt.wantReason)
			}
			if !strings.Contains(logs.String(), "level=WARN") ||
				!strings.Contains(logs.String(), "reason="+tt.wantReason) {
				t.Fatalf("logs = %q, want a warning with reason=%s", logs.String(), tt.wantReason)
			}
		})
	}
}

func TestElicitationDeclinesUnlistedFreeText(t *testing.T) {
	t.Parallel()

	t.Run("Should decline free text for a select without a custom companion", func(t *testing.T) {
		t.Parallel()

		proc, logs := newLoggedElicitationTestProcess(t)
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Text: "something else"}, nil
		}

		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(`{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","description":"Which approach?","oneOf":[
					{"const":"fast","title":"Fast"},{"const":"safe","title":"Safe"}
				]}
			}}
		}`))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Decline == nil {
			t.Fatalf("response = %+v, want decline", response)
		}
		if !strings.Contains(logs.String(), "reason=invalid_answer") {
			t.Fatalf("logs = %q, want reason=invalid_answer", logs.String())
		}
	})
}

func TestElicitationCancelsForeignSession(t *testing.T) {
	t.Parallel()

	t.Run("Should cancel a foreign session before asking the operator", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		proc.bindSessionRoute("sess-direct")
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			t.Fatal("a foreign session must not reach the operator")
			return toolspkg.ClarifyAnswer{}, nil
		}

		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(`{
			"sessionId":"sess-foreign",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","description":"Continue?"}
			}}
		}`))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		if result.(acpsdk.CreateElicitationResponse).Cancel == nil {
			t.Fatalf("response = %+v, want cancel", result)
		}
		if dropped := proc.foreignSessionTrafficDropped(); dropped != 1 {
			t.Fatalf("foreign dropped = %d, want 1", dropped)
		}
	})
}

func TestElicitationDispatchWireEnvelope(t *testing.T) {
	t.Parallel()

	t.Run("Should answer elicitation/create through the inbound dispatcher", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Choice: new(0)}, nil
		}

		result, reqErr := proc.handleInbound(
			t.Context(),
			acpsdk.ClientMethodElicitationCreate,
			json.RawMessage(`{
				"sessionId":"sess-direct",
				"mode":"form",
				"message":"Questions",
				"requestedSchema":{"type":"object","properties":{
					"q0":{"type":"string","oneOf":[{"const":"keep","title":"Keep"},{"const":"drop","title":"Drop"}]}
				}}
			}`),
		)
		if reqErr != nil {
			t.Fatalf("handleInbound() error = %+v", reqErr)
		}
		payload, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("marshal response: %v", err)
		}
		var envelope struct {
			Action  string         `json:"action"`
			Content map[string]any `json:"content"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decode response %s: %v", payload, err)
		}
		if envelope.Action != "accept" {
			t.Fatalf("action = %q, want accept", envelope.Action)
		}
		if envelope.Content["q0"] != "keep" {
			t.Fatalf("content = %#v, want q0=keep", envelope.Content)
		}
	})
}

func TestElicitationRejectsMalformedParams(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a missing form schema before asking for approval", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		_, reqErr := proc.handleInbound(t.Context(), acpsdk.ClientMethodElicitationCreate,
			json.RawMessage(`{"sessionId":"sess-direct","mode":"form","message":"Deploy?"}`))
		if reqErr == nil || reqErr.Code != -32602 {
			t.Fatalf("request error = %+v, want invalid params", reqErr)
		}
	})

	t.Run("Should reject malformed params as invalid params", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		_, reqErr := proc.handleInbound(
			t.Context(),
			acpsdk.ClientMethodElicitationCreate,
			json.RawMessage(`{"mode":`),
		)
		if reqErr == nil || reqErr.Code != -32602 {
			t.Fatalf("request error = %+v, want invalid params", reqErr)
		}
	})
}

func TestStartElicitationAskerReadsSessionPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should carry the asker from the session approval policy", func(t *testing.T) {
		t.Parallel()

		if asker := startElicitationAsker(StartOpts{}); asker != nil {
			t.Fatal("startElicitationAsker() without a policy = non-nil, want nil")
		}
		asker := ElicitationAsker(func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{}, nil
		})
		got := startElicitationAsker(StartOpts{
			PermissionPolicy: &StartPermissionPolicy{ElicitationAsker: asker},
		})
		if got == nil {
			t.Fatal("startElicitationAsker() dropped the session asker")
		}
	})
}

func newElicitationTestProcess(t *testing.T) *AgentProcess {
	t.Helper()
	proc, _ := newLoggedElicitationTestProcess(t)
	return proc
}

// newLoggedElicitationTestProcess keeps the daemon log lines so a test can
// assert why a form was declined, which the wire response does not carry.
func newLoggedElicitationTestProcess(t *testing.T) (*AgentProcess, *bytes.Buffer) {
	t.Helper()
	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveReads)
	logs := &bytes.Buffer{}
	proc.logger = slog.New(slog.NewTextHandler(logs, nil))
	return proc, logs
}

// TestAgyInteractionPermissionAsksOperator proves an Antigravity question sent as a
// permission request reaches the operator under every policy, triage included, and never gets
// an answer picked by the permission policy. Owner: ACP operator questions.
func TestAgyInteractionPermissionAsksOperator(t *testing.T) {
	t.Parallel()

	title := "Which package manager should I use?"
	request := acpsdk.RequestPermissionRequest{
		SessionId: "sess-direct",
		ToolCall:  acpsdk.ToolCallUpdate{ToolCallId: "interaction_7", Title: acpsdk.PatchSet(title)},
		Options: []acpsdk.PermissionOption{
			{OptionId: "npm", Name: "npm", Kind: acpsdk.PermissionOptionKindAllowOnce},
			{OptionId: "bun", Name: "bun", Kind: acpsdk.PermissionOptionKindAllowOnce},
		},
	}
	newAgyProcess := func(t *testing.T, mode compozyconfig.PermissionMode) *AgentProcess {
		t.Helper()
		proc := newDirectProcess(t, mode)
		proc.providerName = "agy"
		proc.bindSessionRoute("sess-direct")
		return proc
	}
	answering := func(asked *toolspkg.ClarifyQuestion, answer toolspkg.ClarifyAnswer) ElicitationAsker {
		return func(ctx context.Context, question toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			if _, ok := ctx.Deadline(); ok {
				t.Fatal("clarification context has a permission deadline")
			}
			*asked = question
			return answer, nil
		}
	}
	modes := []compozyconfig.PermissionMode{
		compozyconfig.PermissionModeDenyAll,
		compozyconfig.PermissionModeApproveReads,
		compozyconfig.PermissionModeApproveEdits,
		compozyconfig.PermissionModeAuto,
		compozyconfig.PermissionModeApproveAll,
	}
	choice := 1

	for _, mode := range modes {
		t.Run("Should select the operator's chosen answer under "+string(mode), func(t *testing.T) {
			t.Parallel()

			proc := newAgyProcess(t, mode)
			var asked toolspkg.ClarifyQuestion
			proc.elicitationAsker = answering(&asked, toolspkg.ClarifyAnswer{Choice: &choice})

			response, err := proc.handleRequestPermission(t.Context(), request)
			if err != nil {
				t.Fatalf("handleRequestPermission() error = %v", err)
			}
			if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "bun" {
				t.Fatalf("outcome = %+v, want the operator's bun answer", response.Outcome)
			}
			if asked.Question != title || !asked.ChoicesOnly || strings.Join(asked.Choices, ",") != "npm,bun" {
				t.Fatalf("asked = %+v, want the provider question with its answers in order", asked)
			}
		})
		t.Run("Should cancel instead of picking an answer under "+string(mode), func(t *testing.T) {
			t.Parallel()

			unavailable := newAgyProcess(t, mode)
			unavailable.elicitationAsker = nil
			fallback := newAgyProcess(t, mode)
			var asked toolspkg.ClarifyQuestion
			fallback.elicitationAsker = answering(&asked, toolspkg.ClarifyAnswer{Fallback: true})

			for name, proc := range map[string]*AgentProcess{"unavailable": unavailable, "fallback": fallback} {
				response, err := proc.handleRequestPermission(t.Context(), request)
				if err != nil {
					t.Fatalf("handleRequestPermission(%s) error = %v", name, err)
				}
				if response.Outcome.Cancelled == nil { //nolint:misspell // ACP SDK field uses British spelling.
					t.Fatalf("outcome(%s) = %+v, want canceled", name, response.Outcome)
				}
			}
		})
	}

	t.Run("Should ask the operator before triage decides", func(t *testing.T) {
		t.Parallel()

		proc := newAgyProcess(t, compozyconfig.PermissionModeApproveReads)
		proc.executionPolicy = ExecutionPolicyTriage
		var asked toolspkg.ClarifyQuestion
		proc.elicitationAsker = answering(&asked, toolspkg.ClarifyAnswer{Choice: &choice})

		response, err := proc.handleRequestPermission(t.Context(), request)
		if err != nil {
			t.Fatalf("handleRequestPermission() error = %v", err)
		}
		if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "bun" || asked.Question != title {
			t.Fatalf("outcome = %+v asked = %+v, want the operator's answer under triage", response.Outcome, asked)
		}
	})

	t.Run("Should cancel an Antigravity question while its request context remains live", func(t *testing.T) {
		t.Parallel()

		proc := newAgyProcess(t, compozyconfig.PermissionModeApproveReads)
		cancelTurnOnClarification(t, proc)

		response, err := proc.handleRequestPermission(t.Context(), request)
		if err != nil {
			t.Fatalf("handleRequestPermission() error = %v", err)
		}
		if response.Outcome.Cancelled == nil { //nolint:misspell // ACP SDK field uses British spelling.
			t.Fatalf("outcome = %+v, want canceled", response.Outcome)
		}
	})

	t.Run("Should recognize a native CLI launch under a custom provider name", func(t *testing.T) {
		t.Parallel()

		proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
		proc.providerName = "google"
		proc.Command, proc.Args = "/opt/antigravity/bin/antigravity", []string{"--gemini-dir", "/tmp/g", "acp"}
		if !proc.isAgyInteractionQuestion(request) {
			t.Fatal("isAgyInteractionQuestion(native launch) = false, want the operator question path")
		}
	})

	t.Run("Should keep tool approvals and other runtimes on the permission policy", func(t *testing.T) {
		t.Parallel()

		proc := newAgyProcess(t, compozyconfig.PermissionModeApproveAll)
		tool := request
		tool.ToolCall.ToolCallId = "call_1"
		if proc.isAgyInteractionQuestion(tool) {
			t.Fatal("isAgyInteractionQuestion(tool call) = true, want the permission policy")
		}
		other := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
		other.providerName = "gemini"
		other.Command, other.Args = "gemini", []string{"--experimental-acp"}
		if other.isAgyInteractionQuestion(request) {
			t.Fatal("isAgyInteractionQuestion(gemini) = true, want the permission policy")
		}
	})
}

func TestElicitationRendersMultiSelect(t *testing.T) {
	t.Parallel()

	multiSchema := `{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Questions",
		"requestedSchema":{"type":"object","properties":{
			"q5":{
				"type":"array",
				"title":"Deepen now",
				"description":"Which deep dives join the next round?",
				"minItems":1,
				"items":{"anyOf":[
					{"const":"A1","title":"Fiscal 2027"},
					{"const":"A2","title":"Self-hosted"},
					{"const":"A3","title":"Audit trail"}
				]}
			}
		}}
	}`

	t.Run("Should render an array with items.anyOf as a multiple question", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		var asked toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = question
			return toolspkg.ClarifyAnswer{ChoiceIndices: []int{0, 1}}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(multiSchema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		if !asked.Multiple || !asked.ChoicesOnly {
			t.Fatalf("asked = %#v, want a multiple choices-only question", asked)
		}
		if strings.Join(asked.Choices, ",") != "Fiscal 2027,Self-hosted,Audit trail" {
			t.Fatalf("choices = %#v", asked.Choices)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil {
			t.Fatalf("response = %+v, want accept", response)
		}
		selected := response.Accept.Content["q5"].StringArray
		if selected == nil || strings.Join(*selected, ",") != "A1,A2" {
			t.Fatalf("content[q5] = %#v, want [A1 A2]", response.Accept.Content["q5"])
		}
	})

	t.Run("Should return the marked consts in the provider order", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		proc.elicitationAsker = func(
			_ context.Context,
			_ toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{ChoiceIndices: []int{2, 0}}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(multiSchema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		selected := response.Accept.Content["q5"].StringArray
		if selected == nil || strings.Join(*selected, ",") != "A1,A3" {
			t.Fatalf("content[q5] = %#v, want [A1 A3]", response.Accept.Content["q5"])
		}
	})

	t.Run("Should fill the custom companion when the operator also writes text", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q5":{"type":"array","title":"Pick","items":{"anyOf":[
					{"const":"A1","title":"One"},{"const":"A2","title":"Two"}
				]}},
				"q5_custom":{"type":"string","title":"Add your own answer"}
			}}
		}`
		proc := newElicitationTestProcess(t)
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			if question.ChoicesOnly {
				t.Fatal("a multiple question with a custom companion must allow text")
			}
			return toolspkg.ClarifyAnswer{ChoiceIndices: []int{1}, Text: "and more"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		selected := response.Accept.Content["q5"].StringArray
		if selected == nil || strings.Join(*selected, ",") != "A2" {
			t.Fatalf("content[q5] = %#v, want [A2]", response.Accept.Content["q5"])
		}
		if elicitationScalar(t, response.Accept.Content["q5_custom"]) != "and more" {
			t.Fatalf("content[q5_custom] = %#v, want and more", response.Accept.Content["q5_custom"])
		}
	})

	t.Run("Should degrade a form with an unsupported field instead of declining it", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"toolCallId":"call-1",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"number","title":"Count"},
				"q1":{"type":"string","title":"Name","description":"What should I call it?"}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked []toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = append(asked, question)
			return toolspkg.ClarifyAnswer{Text: "ledger"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		// The provider's title is the question and its description explains it.
		if len(asked) != 1 || asked[0].Question != "Name" ||
			asked[0].Description != "What should I call it?" {
			t.Fatalf("asked = %#v, want only the supported field", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q1"]) != "ledger" {
			t.Fatalf("response = %+v, want the supported answer", response)
		}
	})

	t.Run("Should cancel when no field is renderable and name the cause", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"number","title":"Count"},
				"q1":{"type":"array","title":"Tags","items":{"type":"string"}}
			}}
		}`
		proc, logs := newLoggedElicitationTestProcess(t)
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Cancel == nil {
			t.Fatalf("response = %+v, want cancel", response)
		}
		if elicitationMetaText(t, response.Cancel.Meta, "reason") != "unsupported_form" {
			t.Fatalf("cancel meta = %#v, want a named unsupported_form cause", response.Cancel.Meta)
		}
		message := elicitationMetaText(t, response.Cancel.Meta, "error")
		if !strings.Contains(message, "no renderable properties") {
			t.Fatalf("cancel error = %q, want the dropped-field cause", message)
		}
		if !strings.Contains(logs.String(), `properties="[q0 q1]"`) {
			t.Fatalf("logs = %q, want the names of the refused fields", logs.String())
		}
	})

	t.Run("Should truncate more than eight options and record the drop", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","title":"Region","oneOf":[
					{"const":"r1","title":"One"},
					{"const":"r2","title":"Two"},
					{"const":"r3","title":"Three"},
					{"const":"r4","title":"Four"},
					{"const":"r5","title":"Five"},
					{"const":"r6","title":"Six"},
					{"const":"r7","title":"Seven"},
					{"const":"r8","title":"Eight"},
					{"const":"r9","title":"Nine"}
				]}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = question
			return toolspkg.ClarifyAnswer{Choice: new(7)}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		if len(asked.Choices) != 8 || asked.TruncatedChoices != 1 {
			t.Fatalf("asked = %#v, want 8 choices with 1 dropped", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q0"]) != "r8" {
			t.Fatalf("response = %+v, want the eighth option", response)
		}
	})

	t.Run("Should keep exactly eight options without a drop", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","title":"Region","oneOf":[
					{"const":"r1","title":"One"},
					{"const":"r2","title":"Two"},
					{"const":"r3","title":"Three"},
					{"const":"r4","title":"Four"},
					{"const":"r5","title":"Five"},
					{"const":"r6","title":"Six"},
					{"const":"r7","title":"Seven"},
					{"const":"r8","title":"Eight"}
				]}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = question
			return toolspkg.ClarifyAnswer{Choice: new(7)}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		if len(asked.Choices) != 8 || asked.TruncatedChoices != 0 {
			t.Fatalf("asked = %#v, want 8 choices with nothing dropped", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q0"]) != "r8" {
			t.Fatalf("response = %+v, want the eighth option", response)
		}
	})

	t.Run("Should drop a field whose choices carry duplicate labels", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"toolCallId":"call-1",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","title":"Region","oneOf":[
					{"const":"r1","title":"Same"},{"const":"r2","title":"Same"}
				]},
				"q1":{"type":"string","title":"Name","description":"What should I call it?"}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked []toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = append(asked, question)
			return toolspkg.ClarifyAnswer{Text: "ledger"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		// The provider's title is the question and its description explains it.
		if len(asked) != 1 || asked[0].Question != "Name" ||
			asked[0].Description != "What should I call it?" {
			t.Fatalf("asked = %#v, want only the supported field", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q1"]) != "ledger" {
			t.Fatalf("response = %+v, want the supported answer", response)
		}
	})

	t.Run("Should drop a multi-select field whose choices carry duplicate labels", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"toolCallId":"call-1",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"array","title":"Region","items":{"anyOf":[
					{"const":"r1","title":"Same"},{"const":"r2","title":"Same"}
				]}},
				"q1":{"type":"string","title":"Name","description":"What should I call it?"}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked []toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = append(asked, question)
			return toolspkg.ClarifyAnswer{Text: "ledger"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		// The provider's title is the question and its description explains it.
		if len(asked) != 1 || asked[0].Question != "Name" ||
			asked[0].Description != "What should I call it?" {
			t.Fatalf("asked = %#v, want only the supported field", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q1"]) != "ledger" {
			t.Fatalf("response = %+v, want the supported answer", response)
		}
	})

	t.Run("Should keep a string property with items.anyOf on the free-text path", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"string","title":"Region","items":{"anyOf":[
					{"const":"r1","title":"One"}
				]}}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = question
			return toolspkg.ClarifyAnswer{Text: "typed"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		if asked.Multiple || len(asked.Choices) != 0 {
			t.Fatalf("asked = %#v, want a single free-text question", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q0"]) != "typed" {
			t.Fatalf("response = %+v, want the typed answer", response)
		}
	})

	t.Run("Should drop a multi-select field whose option list is empty", func(t *testing.T) {
		t.Parallel()

		schema := `{
			"sessionId":"sess-direct",
			"toolCallId":"call-1",
			"mode":"form",
			"message":"Questions",
			"requestedSchema":{"type":"object","properties":{
				"q0":{"type":"array","title":"Region","items":{"anyOf":[]}},
				"q1":{"type":"string","title":"Name","description":"What should I call it?"}
			}}
		}`
		proc := newElicitationTestProcess(t)
		var asked []toolspkg.ClarifyQuestion
		proc.elicitationAsker = func(
			_ context.Context,
			question toolspkg.ClarifyQuestion,
		) (toolspkg.ClarifyAnswer, error) {
			asked = append(asked, question)
			return toolspkg.ClarifyAnswer{Text: "ledger"}, nil
		}
		result, reqErr := proc.handleCreateElicitation(t.Context(), json.RawMessage(schema))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		// A multiple question without options is rejected by the domain's own
		// validation, so the field is dropped instead of aborting the form.
		// The provider's title is the question and its description explains it.
		if len(asked) != 1 || asked[0].Question != "Name" ||
			asked[0].Description != "What should I call it?" {
			t.Fatalf("asked = %#v, want only the supported field", asked)
		}
		response := result.(acpsdk.CreateElicitationResponse)
		if response.Accept == nil || elicitationScalar(t, response.Accept.Content["q1"]) != "ledger" {
			t.Fatalf("response = %+v, want the supported answer", response)
		}
	})
}

func TestElicitationTenQuestions(t *testing.T) {
	t.Run("Should deliver ten questions in order in one call", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		questions := make([]elicitationQuestion, 10)
		for i := range questions {
			questions[i] = elicitationQuestion{
				key:      fmt.Sprintf("q%d", i),
				question: toolspkg.ClarifyQuestion{Question: fmt.Sprintf("Question %d", i)},
			}
		}
		calls := 0
		proc.elicitationAsker = func(_ context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			calls++
			if q.Mode != toolspkg.ClarifyModeBlocking || len(q.Questions) != 10 {
				t.Fatalf("question = %+v", q)
			}
			answer := toolspkg.ClarifyAnswer{}
			for i, item := range q.Questions {
				if item.Question != questions[i].question.Question {
					t.Fatalf("item %d = %+v", i, item)
				}
				answer.Answers = append(answer.Answers, toolspkg.ClarifyItemAnswer{Text: fmt.Sprintf("Answer %d", i)})
			}
			return answer, nil
		}
		answers, outcome, _, _ := proc.askElicitationQuestions(t.Context(), questions, false)
		if calls != 1 || outcome != "" {
			t.Fatalf("calls = %d outcome = %q", calls, outcome)
		}
		content, err := elicitationContent(questions, answers)
		if err != nil {
			t.Fatal(err)
		}
		for i := range questions {
			if elicitationScalar(t, content[questions[i].key]) != fmt.Sprintf("Answer %d", i) {
				t.Fatalf("content = %+v", content)
			}
		}
	})
}

func TestElicitationConditionalNoteOutcome(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answer  toolspkg.ClarifyAnswer
		err     error
		outcome string
	}{
		{name: "Should cancel the form when its note is canceled", answer: toolspkg.ClarifyAnswer{Canceled: true}, outcome: elicitationOutcomeCancel},
		{name: "Should decline the form when its note times out", answer: toolspkg.ClarifyAnswer{Fallback: true}, outcome: elicitationOutcomeDecline},
		{name: "Should cancel the form when its note transport stops", err: context.Canceled, outcome: elicitationOutcomeCancel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := newElicitationTestProcess(t)
			calls := 0
			proc.elicitationAsker = func(_ context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
				calls++
				if q.Mode != toolspkg.ClarifyModeNonblocking {
					t.Fatalf("mode = %q", q.Mode)
				}
				if calls == 1 {
					return toolspkg.ClarifyAnswer{Choice: new(0)}, nil
				}
				if q.Question != "Note" {
					t.Fatalf("question = %+v", q)
				}
				return tc.answer, tc.err
			}
			answers, outcome, _, _ := proc.askElicitationQuestions(
				t.Context(),
				[]elicitationQuestion{
					{
						question:        toolspkg.ClarifyQuestion{Question: "Pick", Choices: []string{"None"}},
						notePrompt:      "Note",
						noneOptionIndex: 0,
					},
				},
				true,
			)
			if calls != 2 || outcome != tc.outcome || len(answers) != 0 {
				t.Fatalf("calls=%d outcome=%q answers=%+v", calls, outcome, answers)
			}
		})
	}
}

func elicitationScalar(t testing.TB, value acpsdk.ElicitationContentValue) any {
	t.Helper()
	switch {
	case value.String != nil:
		return string(*value.String)
	case value.Boolean != nil:
		return bool(*value.Boolean)
	default:
		t.Fatalf("expected a string or boolean answer, got %+v", value)
		return nil
	}
}

func elicitationMetaText(t testing.TB, meta acpsdk.Meta, key string) string {
	t.Helper()
	var value string
	if err := meta.Get(key, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
