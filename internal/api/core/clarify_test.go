package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestClarifyCoreHandlersAuthorizeLiveSessionScope(t *testing.T) {
	t.Parallel()

	t.Run("Should list and answer only through the authorized session scope", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{}
		engine := newClarifyCoreRouter(broker)
		list := performClarifyCoreRequest(
			t,
			engine,
			http.MethodGet,
			"/api/workspaces/ws-one/sessions/session-one/clarifications",
			nil,
		)
		if list.Code != http.StatusOK {
			t.Fatalf(
				"list status = %d, want %d; body=%s",
				list.Code,
				http.StatusOK,
				list.Body.String(),
			)
		}
		var payload contract.ClarificationsResponse
		if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode list response error = %v", err)
		}
		if len(payload.Clarifications) != 1 || payload.Clarifications[0].RequestID != "request-one" {
			t.Fatalf("list response = %#v, want request-one", payload)
		}
		if broker.pendingScope.WorkspaceID != "ws-one" ||
			broker.pendingScope.SessionID != "session-one" ||
			broker.pendingScope.AgentName != "coder" {
			t.Fatalf("Pending() scope = %#v, want trusted session scope", broker.pendingScope)
		}

		choice := 0
		answer := performClarifyCoreRequest(
			t,
			engine,
			http.MethodPost,
			"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
			[]byte(`{"choice_index":0}`),
		)
		if answer.Code != http.StatusOK {
			t.Fatalf(
				"answer status = %d, want %d; body=%s",
				answer.Code,
				http.StatusOK,
				answer.Body.String(),
			)
		}
		var answerPayload contract.ClarifyAnswer
		if err := json.Unmarshal(answer.Body.Bytes(), &answerPayload); err != nil {
			t.Fatalf("decode answer response error = %v", err)
		}
		if answerPayload.Outcome != "answered" || answerPayload.RequestID != "request-one" ||
			answerPayload.ResolvedAnswer != "Yes" {
			t.Fatalf("answer response = %#v", answerPayload)
		}
		if broker.answerScope != broker.pendingScope || broker.requestID != "request-one" ||
			broker.answerRequest.ChoiceIndex == nil || *broker.answerRequest.ChoiceIndex != choice {
			t.Fatalf(
				"Answer() = scope %#v request %q body %#v, want trusted choice",
				broker.answerScope,
				broker.requestID,
				broker.answerRequest,
			)
		}
	})

	for _, choicesOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should serialize choices-only %t", choicesOnly), func(t *testing.T) {
			t.Parallel()
			response := performClarifyCoreRequest(t, newClarifyCoreRouter(&clarifyBrokerStub{choicesOnly: choicesOnly}),
				http.MethodGet, "/api/workspaces/ws-one/sessions/session-one/clarifications", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("list status = %d, want 200", response.Code)
			}
			var payload struct {
				Clarifications []map[string]any `json:"clarifications"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if len(payload.Clarifications) != 1 {
				t.Fatalf("clarifications = %#v, want one", payload.Clarifications)
			}
			got, ok := payload.Clarifications[0]["choices_only"].(bool)
			if !ok || got != choicesOnly {
				t.Fatalf("choices_only = %#v, want boolean %t", payload.Clarifications[0]["choices_only"], choicesOnly)
			}
		})
	}

	t.Run("Should always serialize the multiple mode and truncation count", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{multiple: true, truncated: 2}
		response := performClarifyCoreRequest(
			t,
			newClarifyCoreRouter(broker),
			http.MethodGet,
			"/api/workspaces/ws-one/sessions/session-one/clarifications",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("list status = %d, want 200", response.Code)
		}
		var payload struct {
			Clarifications []map[string]any `json:"clarifications"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		entry := payload.Clarifications[0]
		if multiple, ok := entry["multiple"].(bool); !ok || !multiple {
			t.Fatalf("multiple = %#v, want an always-present true", entry["multiple"])
		}
		if truncated, ok := entry["truncated_choices"].(float64); !ok || truncated != 2 {
			t.Fatalf("truncated_choices = %#v, want 2", entry["truncated_choices"])
		}
	})

	t.Run("Should accept and return a choice set", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{multiple: true}
		response := performClarifyCoreRequest(
			t,
			newClarifyCoreRouter(broker),
			http.MethodPost,
			"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
			[]byte(`{"choice_indices":[1,0]}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("answer status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		if !slices.Equal(broker.answerRequest.ChoiceIndices, []int{1, 0}) {
			t.Fatalf("Answer() request = %#v, want the marked set", broker.answerRequest)
		}
		var payload contract.ClarifyAnswer
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode answer response error = %v", err)
		}
		if !slices.Equal(payload.ChoiceIndices, []int{1, 0}) {
			t.Fatalf("answer payload = %#v, want the marked set", payload)
		}
	})

	t.Run("Should reject a foreign workspace before consulting the broker", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{}
		response := performClarifyCoreRequest(
			t,
			newClarifyCoreRouter(broker),
			http.MethodGet,
			"/api/workspaces/ws-foreign/sessions/session-one/clarifications",
			nil,
		)
		if response.Code != http.StatusNotFound {
			t.Fatalf(
				"foreign list status = %d, want %d; body=%s",
				response.Code,
				http.StatusNotFound,
				response.Body.String(),
			)
		}
		assertClarifyErrorContains(t, response, errWorkspaceScopedResourceNotFound.Error())
		if broker.pendingCalls != 0 {
			t.Fatalf("Pending() calls = %d, want 0", broker.pendingCalls)
		}
	})

	t.Run("Should list and answer a User-scope session with the User scope", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{}
		engine := newClarifyCoreRouter(broker)
		list := performClarifyCoreRequest(
			t, engine, http.MethodGet, "/api/workspaces/@user/sessions/session-user/clarifications", nil,
		)
		if list.Code != http.StatusOK {
			t.Fatalf("list status = %d, want %d; body=%s", list.Code, http.StatusOK, list.Body.String())
		}
		answer := performClarifyCoreRequest(
			t,
			engine,
			http.MethodPost,
			"/api/workspaces/@user/sessions/session-user/clarifications/request-one/answer",
			[]byte(`{"choice_index":0}`),
		)
		if answer.Code != http.StatusOK {
			t.Fatalf("answer status = %d, want %d; body=%s", answer.Code, http.StatusOK, answer.Body.String())
		}
		want := toolspkg.Scope{SessionID: "session-user", AgentName: "coder", Operator: true}
		if broker.pendingScope != want || broker.answerScope != want {
			t.Fatalf("broker scopes = %#v / %#v, want User scope %#v", broker.pendingScope, broker.answerScope, want)
		}
	})

	for _, path := range []string{
		"/api/workspaces/ws-one/sessions/session-user/clarifications",
		"/api/workspaces/@user/sessions/session-one/clarifications",
	} {
		t.Run("Should reject a cross-scope route "+path, func(t *testing.T) {
			t.Parallel()

			broker := &clarifyBrokerStub{}
			engine := newClarifyCoreRouter(broker)
			for _, request := range []struct {
				method string
				path   string
				body   []byte
			}{
				{method: http.MethodGet, path: path},
				{method: http.MethodPost, path: path + "/request-one/answer", body: []byte(`{"choice_index":0}`)},
			} {
				response := performClarifyCoreRequest(t, engine, request.method, request.path, request.body)
				if response.Code != http.StatusNotFound {
					t.Fatalf("%s %s status = %d, want %d; body=%s",
						request.method, request.path, response.Code, http.StatusNotFound, response.Body.String())
				}
				assertClarifyErrorContains(t, response, errWorkspaceScopedResourceNotFound.Error())
			}
			if broker.pendingCalls != 0 || broker.requestID != "" {
				t.Fatalf("broker consulted across scopes: pending=%d answer=%q", broker.pendingCalls, broker.requestID)
			}
		})
	}

	t.Run("Should reject unknown and ambiguous answer fields", func(t *testing.T) {
		t.Parallel()

		broker := &clarifyBrokerStub{}
		engine := newClarifyCoreRouter(broker)
		unknown := performClarifyCoreRequest(
			t,
			engine,
			http.MethodPost,
			"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
			[]byte(`{"text":"yes","workspace_id":"ws-foreign"}`),
		)
		if unknown.Code != http.StatusBadRequest {
			t.Fatalf(
				"unknown-field status = %d, want %d; body=%s",
				unknown.Code,
				http.StatusBadRequest,
				unknown.Body.String(),
			)
		}
		assertClarifyErrorContains(t, unknown, ErrUnknownJSONField.Error(), "workspace_id")
		ambiguous := performClarifyCoreRequest(
			t,
			engine,
			http.MethodPost,
			"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
			[]byte(`{"choice_index":0,"text":"yes"}`),
		)
		if ambiguous.Code != http.StatusBadRequest {
			t.Fatalf(
				"ambiguous status = %d, want %d; body=%s",
				ambiguous.Code,
				http.StatusBadRequest,
				ambiguous.Body.String(),
			)
		}
		assertClarifyErrorContains(
			t,
			ambiguous,
			toolspkg.ErrClarifyInvalid.Error(),
			"exactly one of choice_index or text",
		)
	})

	t.Run("Should classify typed input and internal broker failures", func(t *testing.T) {
		t.Parallel()

		invalid := performClarifyCoreRequest(
			t,
			newClarifyCoreRouter(&clarifyBrokerStub{answerErr: toolspkg.ErrClarifyInvalid}),
			http.MethodPost,
			"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
			[]byte(`{"text":"yes"}`),
		)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf(
				"invalid broker status = %d, want %d; body=%s",
				invalid.Code,
				http.StatusBadRequest,
				invalid.Body.String(),
			)
		}
		assertClarifyErrorContains(t, invalid, toolspkg.ErrClarifyInvalid.Error())

		internal := performClarifyCoreRequest(
			t,
			newClarifyCoreRouter(&clarifyBrokerStub{pendingErr: errors.New("storage unavailable")}),
			http.MethodGet,
			"/api/workspaces/ws-one/sessions/session-one/clarifications",
			nil,
		)
		if internal.Code != http.StatusInternalServerError {
			t.Fatalf(
				"internal broker status = %d, want %d; body=%s",
				internal.Code,
				http.StatusInternalServerError,
				internal.Body.String(),
			)
		}
		assertClarifyErrorContains(t, internal, "storage unavailable")
	})
}

func assertClarifyErrorContains(
	t *testing.T,
	response *httptest.ResponseRecorder,
	want ...string,
) {
	t.Helper()
	var payload contract.ErrorPayload
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	for _, fragment := range want {
		if !strings.Contains(payload.Error, fragment) {
			t.Fatalf("error payload = %q, want fragment %q", payload.Error, fragment)
		}
	}
}

func newClarifyCoreRouter(broker *clarifyBrokerStub) *gin.Engine {
	gin.SetMode(gin.TestMode)
	manager := sessionManagerStub{
		status: func(_ context.Context, id string) (*session.Info, error) {
			if id == "session-user" {
				return &session.Info{ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder"}, nil
			}
			return &session.Info{ID: id, WorkspaceID: "ws-one", AgentName: "coder"}, nil
		},
	}
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		TransportName: "core-test",
		Sessions:      manager,
		Workspaces: workspaceResolveServiceStub{
			resolve: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					ID: ref, Name: ref, RootDir: "/tmp/" + ref,
					WorkspaceID: ref,
				}, nil
			},
		},
		Clarify: broker,
	})
	engine := gin.New()
	engine.GET(
		"/api/workspaces/:workspace_id/sessions/:session_id/clarifications",
		handlers.ListSessionClarifications,
	)
	engine.POST(
		"/api/workspaces/:workspace_id/sessions/:session_id/clarifications/:request_id/answer",
		handlers.AnswerSessionClarification,
	)
	return engine
}

func performClarifyCoreRequest(
	t *testing.T,
	engine *gin.Engine,
	method string,
	path string,
	body []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

type clarifyBrokerStub struct {
	question      toolspkg.ClarifyQuestion
	choicesOnly   bool
	multiple      bool
	truncated     int
	pendingCalls  int
	pendingScope  toolspkg.Scope
	answerScope   toolspkg.Scope
	requestID     string
	answerRequest toolspkg.ClarifyAnswerRequest
	pendingErr    error
	answerErr     error
}

func (*clarifyBrokerStub) Ask(
	context.Context,
	toolspkg.Scope,
	toolspkg.ClarifyQuestion,
) (toolspkg.ClarifyAnswer, error) {
	return toolspkg.ClarifyAnswer{}, nil
}

func (s *clarifyBrokerStub) Pending(
	_ context.Context,
	scope toolspkg.Scope,
) ([]toolspkg.ClarifyPending, error) {
	s.pendingCalls++
	s.pendingScope = scope
	if s.pendingErr != nil {
		return nil, s.pendingErr
	}
	now := time.Now().UTC()
	return []toolspkg.ClarifyPending{{
		RequestID:        "request-one",
		WorkspaceID:      "ws-one",
		SessionID:        "session-one",
		AgentName:        "coder",
		Question:         "Continue?",
		ChoicesOnly:      s.choicesOnly,
		Multiple:         s.multiple,
		TruncatedChoices: s.truncated,
		AskedAt:          now,
		Deadline:         now.Add(time.Minute),
	}}, nil
}

func (s *clarifyBrokerStub) Answer(
	_ context.Context,
	scope toolspkg.Scope,
	requestID string,
	request toolspkg.ClarifyAnswerRequest,
) (toolspkg.ClarifyAnswerResult, error) {
	s.answerScope = scope
	s.requestID = requestID
	s.answerRequest = request
	if s.answerErr != nil {
		return toolspkg.ClarifyAnswerResult{}, s.answerErr
	}
	question := s.question
	if question.Question == "" && len(question.Questions) == 0 {
		question = toolspkg.ClarifyQuestion{Question: "Continue?", Choices: []string{"Yes", "No"}}
	}
	if s.multiple {
		question.Multiple = true
	}
	answer, err := request.Normalize(question)
	return toolspkg.ClarifyAnswerResult{
		ClarifyAnswer:  answer,
		Outcome:        "answered",
		RequestID:      requestID,
		ResolvedAnswer: answer.Resolution(toolspkg.ClarifyQuestion{Choices: []string{"Yes", "No"}}),
	}, err
}

func TestQuestionnaireCoreAnswerBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, workspace, body string
		status                int
	}{
		{"Should preserve ordered answers", "ws-one", `{"answers":[{"choice_index":0},{"text":"second"}]}`, 200},
		{"Should cancel questionnaire", "ws-one", `{"cancel":true}`, 200},
		{"Should reject foreign batch", "ws-foreign", `{"answers":[{"text":"x"},{"text":"y"}]}`, 404},
		{"Should reject foreign cancellation", "ws-foreign", `{"cancel":true}`, 404},
		{"Should reject partial answers", "ws-one", `{"answers":[{"text":"x"}]}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			broker := &clarifyBrokerStub{
				question: toolspkg.ClarifyQuestion{
					Questions: []toolspkg.ClarifyItem{
						{Question: "First", Choices: []string{"yes"}},
						{Question: "Second"},
					},
				},
			}
			response := performClarifyCoreRequest(
				t,
				newClarifyCoreRouter(broker),
				http.MethodPost,
				"/api/workspaces/"+tc.workspace+"/sessions/session-one/clarifications/request-one/answer",
				[]byte(tc.body),
			)
			if response.Code != tc.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if tc.workspace != "ws-one" {
				assertClarifyErrorContains(t, response, errWorkspaceScopedResourceNotFound.Error())
				if broker.requestID != "" {
					t.Fatal("foreign request reached broker")
				}
				return
			}
			if tc.status == http.StatusBadRequest {
				assertClarifyErrorContains(t, response, toolspkg.ErrClarifyInvalid.Error(), "exactly one answer")
				return
			}
			if !broker.answerRequest.Cancel {
				a := broker.answerRequest.Answers
				if len(a) != 2 || a[0].ChoiceIndex == nil || *a[0].ChoiceIndex != 0 || a[1].Text != "second" {
					t.Fatalf("answers reordered: %#v", a)
				}
			}
		})
	}
}

func TestQuestionnaireRejectsIncompleteAgentAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"Should reject cancellation with incomplete agent credentials", `{"cancel":true}`},
		{"Should reject a batch with incomplete agent credentials", `{"answers":[{"text":"one"},{"text":"two"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			broker := &clarifyBrokerStub{}
			router := newClarifyCoreRouter(broker)
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/workspaces/ws-one/sessions/session-one/clarifications/request-one/answer",
				strings.NewReader(tc.body),
			)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set(agentidentity.HeaderAgent, "coder")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized || broker.requestID != "" {
				t.Fatalf(
					"unauthorized request: status=%d broker=%q body=%s",
					response.Code,
					broker.requestID,
					response.Body.String(),
				)
			}
			assertClarifyErrorContains(t, response, agentidentity.EnvSessionID+" is required for agent commands")
		})
	}
}

func TestQuestionnairePendingMetadataMapping(t *testing.T) {
	t.Parallel()
	t.Run("Should map the mode and question metadata into the pending response", func(t *testing.T) {
		t.Parallel()
		recommended := 0
		question := toolspkg.ClarifyItem{
			Question:           "First",
			Description:        "Details",
			Choices:            []string{"yes"},
			ChoicesOnly:        true,
			Recommended:        &recommended,
			ChoiceDescriptions: []string{"Proceed"},
		}
		pending := toolspkg.ClarifyPending{
			RequestID:          "r",
			SessionID:          "s",
			Question:           "First",
			Mode:               toolspkg.ClarifyModeNonblocking,
			Description:        "Details",
			Recommended:        &recommended,
			ChoiceDescriptions: []string{"Proceed"},
			Questions:          []toolspkg.ClarifyItem{question},
		}
		payload := contract.ClarificationPendingPayloadFromDomain(pending)
		if payload.Mode != pending.Mode || payload.Description != pending.Description || payload.Recommended == nil ||
			*payload.Recommended != 0 ||
			len(payload.Questions) != 1 ||
			payload.Questions[0].Description != "Details" ||
			payload.ChoiceDescriptions[0] != "Proceed" {
			t.Fatalf("pending metadata lost: %#v", payload)
		}
	})
}
