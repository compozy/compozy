package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
)

func TestAgentContractNormalizationAndJSONShape(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize agent context JSON without raw claim tokens", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.April, 26, 12, 0, 0, 0, time.UTC)
		ttl := now.Add(2 * time.Hour)

		lease := ExecutionLeaseSummaryPayload{
			ExecutionID:    "run-1",
			LoopRunID:      "lr-1",
			Kind:           execution.KindWorker,
			Attempt:        1,
			Status:         execution.StatusRunning,
			SessionID:      "sess-child",
			ClaimTokenHash: "sha256:abc",
		}
		lineage := &SessionLineagePayload{
			ParentSessionID:  "sess-parent",
			RootSessionID:    "sess-parent",
			SpawnDepth:       1,
			SpawnRole:        "worker",
			TTLExpiresAt:     &ttl,
			AutoStopOnParent: true,
			SpawnBudget: SpawnBudgetPayload{
				MaxChildren: 5,
				MaxDepth:    1,
				TTLSeconds:  int64((2 * time.Hour).Seconds()),
			},
		}

		payload := NormalizeAgentContextPayload(&AgentContextPayload{
			Self: AgentIdentityPayload{
				SessionID: "sess-child",
				AgentName: "codex",
				Provider:  "openai",
				Model:     "gpt-5.4",
			},
			Workspace: AgentWorkspacePayload{ID: "ws-1", Name: "compozy", RootDir: "/workspace/compozy"},
			Session: AgentSessionPayload{
				ID:    "sess-child",
				Name:  "worker",
				Type:  session.SessionTypeUser,
				State: session.StateActive,

				Lineage:   lineage,
				CreatedAt: now,
				UpdatedAt: now,
			},
			LoopExecution: AgentLoopExecutionContextPayload{
				Available:   true,
				ExecutionID: "run-1",
				LoopRunID:   "lr-1",
				LoopName:    "delivery",
				Kind:        execution.KindWorker,
				Attempt:     1,
				Status:      execution.StatusRunning,
				Lease:       &lease,
			},

			Capabilities: AgentCapabilitySectionPayload{
				Section: AgentContextSectionMetaPayload{Limit: 10},
			},
			Limits: AgentLimitsPayload{
				MaxChildren:              5,
				MaxSpawnDepth:            1,
				MaxActiveExecutionLeases: 1,
				ContextSectionLimit:      20,
			},
			Provenance: AgentContextProvenancePayload{GeneratedAt: now, Source: "test"},
		})

		object := marshalContractObject(t, AgentContextResponse{Context: payload})
		contextObject := nestedContractObject(t, object, "context")
		assertContractKeys(
			t,
			contextObject,
			"self",
			"workspace",
			"session",
			"loop_execution",
			"capabilities",
			"limits",
			"provenance",
		)

		sessionObject := nestedContractObject(t, contextObject, "session")
		assertContractKeys(t, sessionObject, "id", "name", "type", "state",
			"lineage", "created_at", "updated_at")

		lineageObject := nestedContractObject(t, sessionObject, "lineage")
		assertContractKeys(t, lineageObject, "parent_session_id", "root_session_id", "spawn_depth", "spawn_role",
			"ttl_expires_at", "auto_stop_on_parent", "spawn_budget", "permission_policy")
		permissionPolicy := nestedContractObject(t, lineageObject, "permission_policy")
		assertContractArray(t, permissionPolicy, "tools")
		assertContractArray(t, permissionPolicy, "skills")
		assertContractArray(t, permissionPolicy, "mcp_servers")
		assertContractArray(t, permissionPolicy, "workspace_paths")

		capabilities := nestedContractObject(t, contextObject, "capabilities")
		if capabilityList := assertContractArray(t, capabilities, "capabilities"); len(capabilityList) != 0 {
			t.Fatalf("capabilities length = %d, want 0", len(capabilityList))
		}

		if err := ValidateNoRawClaimTokenField(AgentContextResponse{Context: payload}); err != nil {
			t.Fatalf("ValidateNoRawClaimTokenField(context) error = %v", err)
		}
	})
}

func TestClaimTokenExposureBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("Should expose only claim token hashes on public Loop execution payloads", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.April, 26, 12, 0, 0, 0, time.UTC)
		hash := "sha256:abc"
		detail := LoopExecutionResponse{
			Record: execution.Record{
				ProfileID:   "prf_default",
				WorkspaceID: "ws-1",
				ID:          "run-1",
				LoopRunID:   "lr-1",
				Kind:        execution.KindWorker,
				Attempt:     1,
				Status:      execution.StatusClaimed,
				QueuedAt:    now,
			},
			ClaimTokenHash: &hash,
		}

		readJSON := marshalContractString(t, detail)
		if strings.Contains(readJSON, `"claim_token"`) {
			t.Fatalf("read model leaked raw claim token: %s", readJSON)
		}
		if !strings.Contains(readJSON, `"claim_token_hash"`) {
			t.Fatalf("read model missing claim token hash: %s", readJSON)
		}
		if err := ValidateNoRawClaimTokenField(detail); err != nil {
			t.Fatalf("Loop execution detail leaked raw claim token: %v", err)
		}

		found, err := ContainsRawClaimTokenField(AgentMeResponse{
			Me: NormalizeAgentMePayload(AgentMePayload{
				ActiveExecutionLeases: []ExecutionLeaseSummaryPayload{{
					ExecutionID:    "run-1",
					LoopRunID:      "lr-1",
					Kind:           execution.KindWorker,
					Status:         execution.StatusClaimed,
					ClaimTokenHash: hash,
				}},
			}),
		})
		if err != nil {
			t.Fatalf("ContainsRawClaimTokenField(me) error = %v", err)
		}
		if found {
			t.Fatal("ContainsRawClaimTokenField(me) = true, want false")
		}
	})
}

func TestContainsUnsafePublicContractJSONRejectsDelimiterNormalizedKeys(t *testing.T) {
	t.Parallel()

	t.Run("Should reject delimiter-normalized secret keys", func(t *testing.T) {
		t.Parallel()

		if !containsUnsafePublicContractJSON([]byte(`{"claim.token":"raw"}`)) {
			t.Fatal("containsUnsafePublicContractJSON(claim.token) = false, want true")
		}
		if !containsUnsafePublicContractJSON([]byte(`{"api key":"raw"}`)) {
			t.Fatal("containsUnsafePublicContractJSON(api key) = false, want true")
		}
	})
}

func marshalContractString(t *testing.T, value any) string {
	t.Helper()

	content, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return string(content)
}

func marshalContractObject(t *testing.T, value any) map[string]any {
	t.Helper()

	var object map[string]any
	if err := json.Unmarshal([]byte(marshalContractString(t, value)), &object); err != nil {
		t.Fatalf("json.Unmarshal(object) error = %v", err)
	}
	return object
}

func nestedContractObject(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()

	nested, ok := object[key].(map[string]any)
	if !ok {
		t.Fatalf("%s type = %T, want object in %#v", key, object[key], object)
	}
	return nested
}

func assertContractArray(t *testing.T, object map[string]any, key string) []any {
	t.Helper()

	array, ok := object[key].([]any)
	if !ok {
		t.Fatalf("%s type = %T, want array in %#v", key, object[key], object)
	}
	return array
}

func assertContractKeys(t *testing.T, object map[string]any, keys ...string) {
	t.Helper()

	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Fatalf("object missing key %q: %#v", key, object)
		}
	}
}

func TestAgentInstanceDailyBudgetInputReplacement(t *testing.T) {
	t.Run("Should replace caps atomically on decode", func(t *testing.T) {
		t.Parallel()
		input := AgentInstanceDailyBudgetInput{Tokens: new(int64(100))}
		if err := json.Unmarshal([]byte(`{"usd":1.25}`), &input); err != nil {
			t.Fatal(err)
		}
		if input.Tokens != nil || input.USD == nil || *input.USD != 1.25 {
			t.Fatalf("decoded budget=%+v; want only a USD cap of 1.25", input)
		}
		if err := json.Unmarshal([]byte(`{"tokens":50,"usdd":1}`), &input); err == nil ||
			!strings.Contains(err.Error(), `unknown field "usdd"`) {
			t.Fatalf("decode error=%v; want unknown field usdd", err)
		}
		if input.Tokens != nil || input.USD == nil || *input.USD != 1.25 {
			t.Fatalf("failed decode mutated budget=%+v", input)
		}
	})
}
