package spec

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/admission"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	collisionfixture "github.com/compozy/compozy/internal/api/spec/testdata/componentnames/collision/session"
	sessionfixture "github.com/compozy/compozy/internal/api/spec/testdata/componentnames/session"
	taskfixture "github.com/compozy/compozy/internal/api/spec/testdata/componentnames/task"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/tools"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestValidateOperationRegistry(t *testing.T) {
	t.Parallel()

	t.Run("Should accept the complete production registry", func(t *testing.T) {
		t.Parallel()

		if err := validateOperationRegistry(Operations()); err != nil {
			t.Fatalf("validateOperationRegistry() error = %v", err)
		}
	})

	tests := []struct {
		name   string
		mutate func([]OperationSpec) []OperationSpec
		want   string
	}{
		{
			name: "Should reject an empty registry",
			mutate: func([]OperationSpec) []OperationSpec {
				return nil
			},
			want: "registry is empty",
		},
		{
			name: "Should reject unsupported methods",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Method = "TRACE"
				return operations
			},
			want: "unsupported method",
		},
		{
			name: "Should reject paths outside the API root",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Path = "/internal/status"
				return operations
			},
			want: "absolute /api path",
		},
		{
			name: "Should reject duplicate operation IDs",
			mutate: func(operations []OperationSpec) []OperationSpec {
				duplicate := operations[0]
				duplicate.Path = "/api/example/duplicate"
				return append(operations, duplicate)
			},
			want: "duplicate operation ID",
		},
		{
			name: "Should reject duplicate routes",
			mutate: func(operations []OperationSpec) []OperationSpec {
				duplicate := operations[0]
				duplicate.OperationID = "duplicateExample"
				return append(operations, duplicate)
			},
			want: "duplicate route",
		},
		{
			name: "Should reject missing transports",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Transports = nil
				return operations
			},
			want: "has no transports",
		},
		{
			name: "Should reject unknown transports",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Transports = []Transport{"unknown"}
				return operations
			},
			want: "unknown transport",
		},
		{
			name: "Should reject undeclared path parameters",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Path = "/api/example/{id}"
				return operations
			},
			want: "requires exactly one declaration",
		},
		{
			name: "Should reject optional path parameters",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Path = "/api/example/{id}"
				operations[0].Parameters = []ParameterSpec{{Name: "id", In: "path"}}
				return operations
			},
			want: "must be required",
		},
		{
			name: "Should reject operations without responses",
			mutate: func(operations []OperationSpec) []OperationSpec {
				operations[0].Responses = nil
				return operations
			},
			want: "has no responses",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			operations := []OperationSpec{validRegistryOperation()}
			err := validateOperationRegistry(tt.mutate(operations))
			if err == nil {
				t.Fatalf("validateOperationRegistry() error = nil, want %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("validateOperationRegistry() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestDocumentDescribesAgentNameRequestConstraints(t *testing.T) {
	t.Parallel()

	doc := sharedSpecDocument(t)

	t.Run("Should describe strict authored and required agent identities", func(t *testing.T) {
		t.Parallel()

		createAgent := jsonRequestSchema(t, operationFor(t, doc, "/api/agents", http.MethodPost))
		assertRequired(t, createAgent, "agent")
		createAgentPayload := propertySchema(t, createAgent, "agent")
		assertRequired(t, createAgentPayload, "name")
		assertAgentNameRequestSchema(
			t,
			"create agent name",
			propertySchema(t, createAgentPayload, "name"),
			compozyconfig.AgentNamePattern,
		)

		duplicateAgent := jsonRequestSchema(t, operationFor(t, doc, "/api/agents/{name}/duplicate", http.MethodPost))
		assertRequired(t, duplicateAgent, "name")
		assertAgentNameRequestSchema(
			t,
			"duplicate agent name",
			propertySchema(t, duplicateAgent, "name"),
			compozyconfig.AgentNamePattern,
		)

		spawnAgent := jsonRequestSchema(t, operationFor(t, doc, "/api/agent/spawn", http.MethodPost))
		assertRequired(t, spawnAgent, "agent_name")
		assertAgentNameRequestSchema(
			t,
			"spawn agent_name",
			propertySchema(t, spawnAgent, "agent_name"),
			compozyconfig.AgentNamePattern,
		)
	})

	t.Run("Should describe empty-or-canonical reference fields without changing requiredness", func(t *testing.T) {
		t.Parallel()

		createSession := jsonRequestSchema(t, operationFor(t, doc, "/api/sessions", http.MethodPost))
		assertNotRequired(t, createSession, "agent_name")
		assertAgentNameRequestSchema(
			t,
			"create session agent_name",
			propertySchema(t, createSession, "agent_name"),
			compozyconfig.OptionalAgentNamePattern,
		)

		createWorkspace := jsonRequestSchema(t, operationFor(t, doc, "/api/workspaces", http.MethodPost))
		assertNotRequired(t, createWorkspace, "default_agent")
		assertAgentNameRequestSchema(
			t,
			"create workspace default_agent",
			propertySchema(t, createWorkspace, "default_agent"),
			compozyconfig.OptionalAgentNamePattern,
		)

		updateWorkspace := jsonRequestSchema(t, operationFor(t, doc, "/api/workspaces/{id}", http.MethodPatch))
		assertRequired(t, updateWorkspace, "default_agent")
		assertAgentNameRequestSchema(
			t,
			"update workspace default_agent",
			propertySchema(t, updateWorkspace, "default_agent"),
			compozyconfig.OptionalAgentNamePattern,
		)

		createJob := jsonRequestSchema(t, operationFor(t, doc, "/api/automation/jobs", http.MethodPost))
		assertRequired(t, createJob, "agent_name")
		assertAgentNameRequestSchema(
			t,
			"create job agent_name",
			propertySchema(t, createJob, "agent_name"),
			compozyconfig.OptionalAgentNamePattern,
		)

		createTrigger := jsonRequestSchema(t, operationFor(t, doc, "/api/automation/triggers", http.MethodPost))
		assertRequired(t, createTrigger, "agent_name")
		assertAgentNameRequestSchema(
			t,
			"create trigger agent_name",
			propertySchema(t, createTrigger, "agent_name"),
			compozyconfig.OptionalAgentNamePattern,
		)

		updatePersona := jsonRequestSchema(t, operationFor(t, doc, "/api/settings/persona", http.MethodPatch))
		defaults := propertySchema(t, updatePersona, "config")
		assertRequired(t, defaults, "agent")
		assertAgentNameRequestSchema(
			t,
			"settings defaults agent",
			propertySchema(t, defaults, "agent"),
			compozyconfig.OptionalAgentNamePattern,
		)

		updateRoles := jsonRequestSchema(t, operationFor(t, doc, "/api/settings/roles", http.MethodPatch))
		autoTitleRole := propertySchema(t, propertySchema(t, updateRoles, "config"), "auto_title")
		assertRequired(t, autoTitleRole, "agent")
		assertAgentNameRequestSchema(
			t,
			"settings role agent",
			propertySchema(t, autoTitleRole, "agent"),
			compozyconfig.OptionalAgentNamePattern,
		)
	})
}

func TestDocumentDescribesWorkspaceProfileHints(t *testing.T) {
	t.Parallel()
	t.Run("Should describe workspace profile hints", func(t *testing.T) {
		t.Parallel()

		doc := sharedSpecDocument(t)
		workspace := jsonResponseSchema(t, operationFor(t, doc, "/api/workspaces/{id}", http.MethodGet), http.StatusOK)
		hints := propertySchema(t, workspace, "profile_hints")
		if hints.Type == nil || !hints.Type.Is("array") || hints.Items == nil || hints.Items.Value == nil {
			t.Fatalf("profile_hints schema = %#v, want array items", hints)
		}
		hint := hints.Items.Value
		assertRequired(t, hint, "name", "path", "message", "action")
	})
}

func TestDocumentDescribesSessionAttachmentContracts(t *testing.T) {
	t.Parallel()

	doc := sharedSpecDocument(t)

	t.Run("Should describe multipart upload, binary attachment reads, and deletion", func(t *testing.T) {
		t.Parallel()

		upload := operationFor(
			t,
			doc,
			"/api/workspaces/{workspace_id}/sessions/{session_id}/attachments",
			http.MethodPost,
		)
		if upload.RequestBody == nil || upload.RequestBody.Value == nil {
			t.Fatal("attachment upload is missing a request body")
		}
		if !upload.RequestBody.Value.Required {
			t.Fatal("attachment upload request body is optional")
		}
		if len(upload.RequestBody.Value.Content) != 1 {
			t.Fatalf("attachment upload content types = %d, want one", len(upload.RequestBody.Value.Content))
		}
		form := upload.RequestBody.Value.Content.Get(RequestUploadForm)
		if form == nil || form.Schema == nil || form.Schema.Value == nil {
			t.Fatalf("missing %s upload schema", RequestUploadForm)
		}
		if form.Schema.Value.Type == nil || !form.Schema.Value.Type.Is("object") {
			t.Fatalf("upload schema type = %#v, want object", form.Schema.Value.Type)
		}
		assertSchemaHasAdditionalProperties(t, form.Schema.Value, false)
		assertRequired(t, form.Schema.Value, "file")
		file := propertySchema(t, form.Schema.Value, "file")
		if file.Type == nil || !file.Type.Is("string") || file.Format != "binary" {
			t.Fatalf("file schema = %#v, want string/binary", file)
		}

		bytesRead := operationFor(
			t,
			doc,
			"/api/workspaces/{workspace_id}/sessions/{session_id}/attachments/{attachment_id}/bytes",
			http.MethodGet,
		)
		bytesSchema := responseSchema(t, bytesRead, http.StatusOK, "*/*")
		if bytesSchema.Type == nil || !bytesSchema.Type.Is("string") || bytesSchema.Format != "binary" {
			t.Fatalf("bytes response schema = %#v, want string/binary", bytesSchema)
		}

		deleteOperation := operationFor(
			t,
			doc,
			"/api/workspaces/{workspace_id}/sessions/{session_id}/attachments/{attachment_id}",
			http.MethodDelete,
		)
		assertResponseStatus(t, deleteOperation, http.StatusNoContent)
	})
}

func validRegistryOperation() OperationSpec {
	return OperationSpec{
		AppAccess:   AppAccessDenied,
		Method:      httpMethodGet,
		Path:        "/api/example",
		OperationID: "getExample",
		Transports:  []Transport{TransportHTTP},
		Responses:   []ResponseSpec{{Status: http.StatusOK, Description: "OK"}},
	}
}

// TestDocumentTracksRequiredFieldsAndEnums checks public schemas and route selectors against their contracts.
func TestDocumentTracksRequiredFieldsAndEnums(t *testing.T) {
	t.Parallel()

	doc := sharedSpecDocument(t)

	tests := []struct {
		name  string
		check func(t *testing.T, doc *openapi3.T)
	}{
		{
			name: "Should publish the optional subagent delete options",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				const path = "/api/workspaces/{workspace_id}/subagents/{subagent_id}"
				operation := operationFor(t, doc, path, http.MethodDelete)
				assertParameter(t, operation, "with_children", "query", false)
				children := parameterSchema(t, operation, "with_children", "query")
				if children.Type == nil || !children.Type.Is("boolean") {
					t.Fatalf("with_children schema = %#v, want boolean", children)
				}
				assertParameter(t, operation, "processes", "query", false)
				assertEnumValues(t, parameterSchema(t, operation, "processes", "query"), "keep", "terminate")
			},
		},
		{
			name: "Should keep harness controls optional with their declared scalar types",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				for _, name := range []string{
					"AgentEffectiveRuntimePayload", "AgentPayload", "CreateAgentPayload", "DuplicateAgentOverrides",
					"SettingsProviderSettingsPayload", "SettingsProviderWritePayload",
				} {
					schema := componentSchema(t, doc, name)
					fields := map[string]string{"auto_compact_window": "integer"}
					if !strings.HasPrefix(name, "SettingsProvider") {
						fields["lean_environment"] = "boolean"
					}
					for field, kind := range fields {
						value := propertySchema(t, schema, field)
						if value.Type == nil || !value.Type.Is(kind) || slices.Contains(schema.Required, field) {
							t.Fatalf(
								"%s.%s must be optional %s: schema=%+v required=%v",
								name,
								field,
								kind,
								value,
								schema.Required,
							)
						}
					}
				}
			},
		},

		{
			name: "Should describe the inactive-session native compaction refusal",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				compact := operationFor(
					t, doc, "/api/workspaces/{workspace_id}/sessions/{session_id}/compact", http.MethodPost,
				)
				refusal := jsonResponseSchema(t, compact, http.StatusBadRequest)
				description := compact.Responses.Status(http.StatusBadRequest).Value.Description
				if description == nil || !strings.Contains(*description, "session_not_promptable") {
					t.Fatalf("inactive-session response description = %v", description)
				}
				assertRequired(t, refusal, "error")
				code := propertySchema(t, refusal, "code")
				if code.Type == nil || !code.Type.Is("string") {
					t.Fatalf("refusal code schema = %#v, want string", code)
				}
			},
		},

		{
			name: "Should describe optional experimental compaction occupancy fields",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				usage := jsonResponseSchema(
					t,
					operationFor(t, doc, "/api/workspaces/{workspace_id}/sessions/{session_id}/usage", http.MethodGet),
					http.StatusOK,
				)
				context := propertySchema(t, propertySchema(t, usage, "usage"), "context")
				cleared := propertySchema(t, context, "cleared_by")
				turns := jsonResponseSchema(
					t,
					operationFor(
						t,
						doc,
						"/api/workspaces/{workspace_id}/sessions/{session_id}/usage/turns",
						http.MethodGet,
					),
					http.StatusOK,
				)
				marker := propertySchema(t, turns, "compactions").Items.Value
				after := propertySchema(t, marker, "context_after")
				for _, schema := range []*openapi3.Schema{cleared, after} {
					if schema.Extensions["x-stability"] != "experimental" ||
						!strings.Contains(schema.Description, "first terminal") {
						t.Fatalf("experimental chronology missing: %#v", schema)
					}
				}
				assertRequired(t, cleared, "compaction_id", "sequence")
				assertRequired(t, after, "used", "sequence")
				if slices.Contains(context.Required, "cleared_by") ||
					slices.Contains(marker.Required, "context_after") ||
					slices.Contains(after.Required, "size") {
					t.Fatal("unknown occupancy fields must remain optional")
				}
				for _, target := range []struct {
					schema *openapi3.Schema
					field  string
				}{{after, "used"}, {after, "size"}, {after, "sequence"}, {cleared, "sequence"}} {
					value := propertySchema(t, target.schema, target.field)
					if !value.Type.Is("integer") || value.Format != "int64" {
						t.Fatalf("%s must be int64: %#v", target.field, value)
					}
				}
			},
		},
		{
			name: "ShouldDescribeDaemonDrainAndAdmissionContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				for _, target := range []struct {
					path   string
					method string
				}{
					{path: "/api/drain", method: http.MethodGet},
					{path: "/api/drain", method: http.MethodPost},
					{path: "/api/undrain", method: http.MethodPost},
				} {
					operation := operationFor(t, doc, target.path, target.method)
					response := jsonResponseSchema(t, operation, http.StatusOK)
					assertRequired(t, response, "state", "safe_to_stop")
					assertEnumValues(
						t,
						propertySchema(t, response, "state"),
						string(contract.DrainStateActive),
						string(contract.DrainStateDraining),
					)
					assertResponseStatus(t, operation, http.StatusServiceUnavailable)
				}

				admissionOperations := []struct {
					path   string
					method string
				}{
					{path: specSessionsPath, method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/clear", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt", method: http.MethodPost},
				}
				for _, target := range admissionOperations {
					operation := operationFor(t, doc, target.path, target.method)
					assertResponseStatus(t, operation, http.StatusServiceUnavailable)
				}
			},
		},
		{
			name: "ShouldDescribeDurablePromptIdentityContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				prompt := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/prompt",
					http.MethodPost,
				)
				promptRequest := jsonRequestSchema(t, prompt)
				assertRequired(t, promptRequest, "message_id", "idempotency_key")
				assertPropertyAbsent(t, promptRequest, "messageId")
				assertResponseStatus(t, prompt, http.StatusConflict)
				for _, status := range []int{http.StatusOK, http.StatusAccepted} {
					response := jsonResponseSchema(t, prompt, status)
					assertRequired(t, response, "prompt")
					payload := propertySchema(t, response, "prompt")
					assertRequired(t, payload, "status", "message_id", "idempotency_key", "replayed")
				}

				steer := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/steer",
					http.MethodPost,
				)
				steerRequest := jsonRequestSchema(t, steer)
				assertRequired(t, steerRequest, "text", "message_id", "idempotency_key")
				assertPropertyAbsent(t, steerRequest, "messageId")
				assertResponseStatus(t, steer, http.StatusConflict)
			},
		},
		{
			name: "ShouldDescribeLogAndWorkspaceProfileReadModes",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				for _, path := range []string{"/api/logs", "/api/logs/stream", "/api/workspaces/{id}"} {
					operation := operationFor(t, doc, path, http.MethodGet)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertParameter(t, operation, "all_profiles", openapi3.ParameterInQuery, false)
				}
				workspace := operationFor(t, doc, "/api/workspaces/{id}", http.MethodGet)
				assertParameter(t, workspace, "registration_only", openapi3.ParameterInQuery, false)
				assertParameter(t, workspace, "include_profile_providers", openapi3.ParameterInQuery, false)
				assertParameter(t, workspace, "include_sessions", openapi3.ParameterInQuery, false)
				missing := jsonResponseSchema(t, workspace, http.StatusNotFound)
				if len(missing.OneOf) != 2 {
					t.Fatalf("workspace 404 variants = %d, want workspace and profile errors", len(missing.OneOf))
				}
				if !propertySchema(t, missing.OneOf[0].Value, "error").Type.Is("string") ||
					!propertySchema(t, missing.OneOf[1].Value, "error").Type.Is("object") {
					t.Fatal("workspace 404 lost its string or structured profile error")
				}
			},
		},

		{
			name: "ShouldDescribeAutomationProfileContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				reads := []struct {
					path   string
					method string
				}{
					{path: "/api/automation/jobs", method: http.MethodGet},
					{path: "/api/automation/jobs/{id}", method: http.MethodGet},
					{path: "/api/automation/jobs/{id}/runs", method: http.MethodGet},
					{path: "/api/automation/triggers", method: http.MethodGet},
					{path: "/api/automation/triggers/{id}", method: http.MethodGet},
					{path: "/api/automation/triggers/{id}/runs", method: http.MethodGet},
					{path: "/api/automation/runs", method: http.MethodGet},
					{path: "/api/automation/runs/{id}", method: http.MethodGet},
				}
				for _, endpoint := range reads {
					operation := operationFor(t, doc, endpoint.path, endpoint.method)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertParameter(t, operation, "all_profiles", openapi3.ParameterInQuery, false)
				}

				mutations := []struct {
					path   string
					method string
				}{
					{path: "/api/automation/jobs", method: http.MethodPost},
					{path: "/api/automation/jobs/{id}", method: http.MethodPatch},
					{path: "/api/automation/jobs/{id}", method: http.MethodDelete},
					{path: "/api/automation/jobs/{id}/trigger", method: http.MethodPost},
					{path: "/api/automation/triggers", method: http.MethodPost},
					{path: "/api/automation/triggers/{id}", method: http.MethodPatch},
					{path: "/api/automation/triggers/{id}", method: http.MethodDelete},
				}
				for _, endpoint := range mutations {
					operation := operationFor(t, doc, endpoint.path, endpoint.method)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertParameterAbsent(t, operation, "all_profiles", openapi3.ParameterInQuery)
				}
			},
		},
		{
			name: "ShouldDescribeSessionProfileContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				profileReads := []struct {
					path   string
					method string
				}{
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}", method: http.MethodGet},
				}
				for _, endpoint := range profileReads {
					operation := operationFor(t, doc, endpoint.path, endpoint.method)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertParameter(t, operation, "all_profiles", openapi3.ParameterInQuery, false)
				}

				profileMutations := []struct {
					path   string
					method string
				}{
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/stop", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/archive", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/checkpoints", method: http.MethodGet},
					{
						path:   "/api/workspaces/{workspace_id}/sessions/{session_id}/rewind/preview",
						method: http.MethodPost,
					},
					{path: "/api/workspaces/{workspace_id}/checkpoints/recover", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/rewind", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}/unarchive", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/sessions/{session_id}", method: http.MethodPatch},
					{path: "/api/workspaces/{workspace_id}/subagents/{subagent_id}/cancel", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/subagents/{subagent_id}/archive", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/subagents/{subagent_id}/unarchive", method: http.MethodPost},
					{path: "/api/workspaces/{workspace_id}/subagents/{subagent_id}", method: http.MethodPatch},
					{path: "/api/workspaces/{workspace_id}/subagents/{subagent_id}", method: http.MethodDelete},
				}
				for _, endpoint := range profileMutations {
					operation := operationFor(t, doc, endpoint.path, endpoint.method)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertParameterAbsent(t, operation, "all_profiles", openapi3.ParameterInQuery)
				}
			},
		},
		{
			name: "Should describe checkpoint profile errors and recovery evidence",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				const workspace = "/api/workspaces/{workspace_id}"
				const sessionPath = workspace + "/sessions/{session_id}"
				list := operationFor(t, doc, sessionPath+"/checkpoints", http.MethodGet)
				preview := operationFor(t, doc, sessionPath+"/rewind/preview", http.MethodPost)
				recoverOp := operationFor(t, doc, workspace+"/checkpoints/recover", http.MethodPost)
				for _, op := range []*openapi3.Operation{list, preview, recoverOp} {
					for _, status := range []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict} {
						variants := jsonResponseSchema(t, op, status).OneOf
						if len(variants) != 2 || variants[0].Ref != "#/components/schemas/ErrorPayload" ||
							variants[1].Ref != "#/components/schemas/ProfileErrorPayload" {
							t.Fatalf("%s HTTP %d error variants = %v", op.OperationID, status, variants)
						}
					}
				}
				plan := jsonResponseSchema(t, preview, http.StatusOK)
				assertNotRequired(t, plan, "recovery_token")
				assertSchemaIncludesType(t, propertySchema(t, plan, "recovery_token"), "string")
				assertRequired(t, jsonRequestSchema(t, recoverOp), "checkout_root", "acknowledge", "recovery_token")
				receipt := jsonResponseSchema(t, recoverOp, http.StatusOK)
				assertNotRequired(t, receipt, "acknowledged_recovery_ids")
				ids := propertySchema(t, receipt, "acknowledged_recovery_ids")
				assertSchemaIncludesType(t, ids, "array")
				assertSchemaIncludesType(t, ids.Items.Value, "string")
			},
		},
		{
			name: "ShouldDescribeBoundedLoopCatalogContract",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				listLoops := operationFor(t, doc, "/api/workspaces/{workspace_id}/loops", "GET")
				for _, parameter := range []string{"q", "kind", "category", "status", "sort", "cursor", "limit"} {
					assertParameter(t, listLoops, parameter, openapi3.ParameterInQuery, false)
				}
				assertEnumValues(
					t,
					parameterSchema(t, listLoops, "kind", openapi3.ParameterInQuery),
					"read_only",
					"workspace",
				)
				assertEnumValues(
					t,
					parameterSchema(t, listLoops, "status", openapi3.ParameterInQuery),
					contract.LoopRunStatusValues()...,
				)
				assertEnumValues(
					t,
					parameterSchema(t, listLoops, "sort", openapi3.ParameterInQuery),
					"name",
				)

				response := jsonResponseSchema(t, listLoops, 200)
				assertRequired(t, response, "loops", "facets", "page")
				assertRequired(t, propertySchema(t, response, "page"), "has_more", "total", "limit")
				assertRequired(t, propertySchema(t, response, "facets"), "kinds", "categories", "statuses")
				loops := propertySchema(t, response, "loops")
				if loops.Items == nil || loops.Items.Value == nil {
					t.Fatal("expected Loop catalog entries to define an items schema")
				}
				assertRequired(
					t,
					loops.Items.Value,
					"name",
					"version",
					"source",
					"catalog",
					"contract",
					"aggregate_30d",
					"success_rate_30d",
				)
				lastRun := propertySchema(t, loops.Items.Value, "last_run")
				assertRequired(t, lastRun, "id", "status", "created_at")
				for _, richField := range []string{
					"workspace_id",
					"loop_name",
					"generation",
					"start_metadata",
					"inputs",
				} {
					assertPropertyAbsent(t, lastRun, richField)
				}
				for _, status := range []int{400, 404, 410, 503, 500} {
					assertResponseStatus(t, listLoops, status)
				}
			},
		},
		{
			name: "Should require a family revision for side chat deletion",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				const path = "/api/workspaces/{workspace_id}/sessions/{session_id}/sides/{side_id}"
				op := operationFor(t, doc, path, http.MethodDelete)
				assertParameter(t, op, "expected_family_revision", openapi3.ParameterInQuery, true)
				assertRequired(t, jsonResponseSchema(t, op, http.StatusBadRequest), "error")
			},
		},
		{
			name: "Should describe unavailable side chat operations with ErrorPayload",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				const sessionPath = "/api/workspaces/{workspace_id}/sessions/{session_id}"
				for _, op := range []*openapi3.Operation{
					operationFor(t, doc, sessionPath+"/sides", http.MethodGet),
					operationFor(t, doc, sessionPath+"/promote", http.MethodPost),
					operationFor(t, doc, sessionPath+"/sides/{side_id}", http.MethodDelete),
				} {
					assertRequired(t, jsonResponseSchema(t, op, http.StatusServiceUnavailable), "error")
					response := op.Responses.Status(http.StatusServiceUnavailable).Value
					if response.Content.Get("application/json").Schema.Ref != "#/components/schemas/ErrorPayload" {
						t.Fatalf("%s: expected a 503 ErrorPayload", op.OperationID)
					}
				}
			},
		},
		{
			name: "ShouldDescribeSessionListRequiredFieldsAndEnums",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				listSessions := operationFor(t, doc, "/api/sessions", "GET")
				for _, path := range []string{"/api/sessions/rows", "/api/workspaces/{workspace_id}/sessions/rows"} {
					rows := operationFor(t, doc, path, http.MethodGet)
					assertRequired(t, jsonResponseSchema(t, rows, 200), "sessions", "missing")
					assertParameter(t, rows, "session_id", openapi3.ParameterInQuery, true)
					ids := parameterSchema(t, rows, "session_id", openapi3.ParameterInQuery)
					if ids.MinItems != 1 || ids.MaxItems == nil || *ids.MaxItems != 100 {
						t.Fatalf("%s session_id limits = %#v", path, ids)
					}
					for _, field := range []string{"profile", "all_profiles", "include_health", "include_capabilities"} {
						assertParameter(t, rows, field, openapi3.ParameterInQuery, false)
					}
				}
				listSessionsSchema := jsonResponseSchema(t, listSessions, 200)
				assertRequired(t, listSessionsSchema, "sessions", "page")
				assertRequired(t, propertySchema(t, listSessionsSchema, "page"), "has_more", "limit")
				assertNotRequired(t, propertySchema(t, listSessionsSchema, "page"), "total")
				assertParameter(t, listSessions, "skip_total", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "search_fields", openapi3.ParameterInQuery, false)
				facetsOperation := operationFor(t, doc, "/api/sessions/facets", "GET")
				workspaceList := operationFor(t, doc, "/api/workspaces/{workspace_id}/sessions", http.MethodGet)
				for _, op := range []*openapi3.Operation{listSessions, workspaceList, facetsOperation} {
					forbidden := jsonResponseSchema(t, op, http.StatusForbidden)
					assertRequired(t, forbidden, "error")
					assertNotRequired(t, forbidden, "code")
					response := op.Responses.Status(http.StatusForbidden).Value
					if response.Content.Get("application/json").Schema.Ref != "#/components/schemas/ErrorPayload" {
						t.Fatalf("%s: expected a 403 ErrorPayload", op.OperationID)
					}
				}
				assertParameter(t, facetsOperation, "parent", openapi3.ParameterInQuery, false)
				assertParameter(t, facetsOperation, "root", openapi3.ParameterInQuery, false)
				assertParameter(t, facetsOperation, "resumable", openapi3.ParameterInQuery, false)
				facetsResponse := jsonResponseSchema(t, facetsOperation, 200)
				assertRequired(t, facetsResponse, "facets", "by_workspace")
				assertRequired(
					t,
					propertySchema(t, facetsResponse, "facets"),
					"all",
					"needs_you",
					"working",
					"finished",
					"idle",
					"terminal_approvals",
				)

				sessionsSchema := propertySchema(t, listSessionsSchema, "sessions")
				if sessionsSchema.Items == nil || sessionsSchema.Items.Value == nil {
					t.Fatal("expected sessions to define an items schema")
				}

				sessionSchema := sessionsSchema.Items.Value
				assertRequired(
					t,
					sessionSchema,
					"id",
					"agent_name",
					"runtime",
					"state",
					"badge",
					"attachable",
					"created_at",
					"updated_at",
				)
				assertPropertyAbsent(t, sessionSchema, "provider")
				assertPropertyAbsent(t, sessionSchema, "model")
				assertPropertyAbsent(t, sessionSchema, "reasoning_effort")
				assertPropertyAbsent(t, sessionSchema, "speed")

				runtimeSchema := propertySchema(t, sessionSchema, "runtime")
				assertRequired(t, runtimeSchema, "status")
				assertNotRequired(
					t,
					runtimeSchema,
					"transition",
					"failure",
					"effective",
					"acp_session_id",
					"provider_route",
					"acp_caps",
				)
				providerRouteSchema := propertySchema(t, runtimeSchema, "provider_route")
				if providerRouteSchema.Type == nil || !providerRouteSchema.Type.Is("string") {
					t.Fatalf("expected runtime.provider_route type string, got %v", providerRouteSchema.Type)
				}
				effectiveRuntimeSchema := propertySchema(t, runtimeSchema, "effective")
				assertRequired(t, effectiveRuntimeSchema, "provider")
				assertNotRequired(
					t,
					effectiveRuntimeSchema,
					"model",
					"reasoning_effort",
					"speed",
					"speed_resolution",
				)
				assertNotRequired(
					t,
					sessionSchema,
					"workspace_id",
					"workspace_path",
					"stop_reason",
					"stop_detail",
					"attached_to",
					"attach_expires_at",
				)
				assertParameter(t, listSessions, "resumable", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "state", openapi3.ParameterInQuery, false)
				assertEnumValues(
					t,
					parameterSchema(t, listSessions, "type", openapi3.ParameterInQuery),
					"user",
					"system",
					"coordinator",
					"spawned",
				)
				assertParameter(t, listSessions, "agent", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "q", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "sort", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "cursor", openapi3.ParameterInQuery, false)
				assertParameter(t, listSessions, "limit", openapi3.ParameterInQuery, false)
				assertResponseStatus(t, listSessions, 400)
				assertResponseStatus(t, listSessions, 503)
				assertEnumValues(
					t,
					propertySchema(t, sessionSchema, "type"),
					"user",
					"system",
					"coordinator",
					"spawned",
				)
				assertEnumValues(
					t,
					propertySchema(t, sessionSchema, "state"),
					"starting",
					"active",
					"stopping",
					"stopped",
				)
				assertEnumValues(t, propertySchema(t, sessionSchema, "stop_reason"),
					"completed",
					"owner_released",
					"user_canceled",
					"max_iterations",
					"loop_detected",
					"timeout",
					"budget_exceeded",
					"error",
					"agent_crashed",
					"hook_stopped",
					"shutdown",
					"session_move",
				)
			},
		},
		{
			name: "ShouldDescribeSessionFileSearchLimitAndMentionKinds",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				search := operationFor(t, doc, "/api/workspaces/{workspace_id}/sessions/{session_id}/files", "GET")
				// The handler reads the profile selectors; generated clients must be able to send them.
				assertParameter(t, search, "profile", openapi3.ParameterInQuery, false)
				assertParameter(t, search, "all_profiles", openapi3.ParameterInQuery, false)
				limit := parameterSchema(t, search, "limit", openapi3.ParameterInQuery)
				if limit.Min == nil || *limit.Min != 1 ||
					limit.Max == nil || *limit.Max != float64(contract.SessionFilesMaxLimit) ||
					limit.Default != contract.SessionFilesDefaultLimit {
					t.Fatalf(
						"limit schema min=%v max=%v default=%v, want 1/200/50",
						limit.Min,
						limit.Max,
						limit.Default,
					)
				}
				mention := componentSchema(t, doc, "SessionInputMentionPayload")
				if got := propertySchema(t, mention, "kind").Enum; !slices.Equal(
					got, []any{"file", "folder", "session"},
				) {
					t.Fatalf("mention kind enum = %v, want file|folder|session", got)
				}
			},
		},
		{
			name: "ShouldDescribeSessionAttachAndRecapContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				attachSession := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/attach",
					"POST",
				)
				attachRequest := jsonRequestSchema(t, attachSession)
				assertNotRequired(t, attachRequest, "attached_to", "ttl_seconds")
				ttlSeconds := propertySchema(t, attachRequest, "ttl_seconds")
				if ttlSeconds.Max == nil ||
					*ttlSeconds.Max != float64(contract.SessionAttachMaxTTLSeconds) {
					t.Fatalf(
						"attach ttl_seconds maximum = %v, want %d",
						ttlSeconds.Max,
						contract.SessionAttachMaxTTLSeconds,
					)
				}
				attachResponse := jsonResponseSchema(t, attachSession, 200)
				assertRequired(t, attachResponse, "session", "attach")
				assertRequired(
					t,
					propertySchema(t, attachResponse, "attach"),
					"session_id",
					"attached_to",
					"attach_expires_at",
					"attached_at",
				)
				attachError := jsonResponseSchema(t, attachSession, 400)
				assertRequired(t, attachError, "error")
				assertResponseStatus(t, attachSession, 409)
				assertResponseStatus(t, attachSession, 503)

				recapSession := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/recap",
					"GET",
				)
				assertParameter(t, recapSession, "limit", openapi3.ParameterInQuery, false)
				recapResponse := jsonResponseSchema(t, recapSession, 200)
				assertRequired(t, recapResponse, "recap")
				recapSchema := propertySchema(t, recapResponse, "recap")
				assertRequired(
					t,
					recapSchema,
					"session",
					"recent_markers",
					"recent_messages",
					"pending_inputs",
					"pending_markers",
					"snapshot",
				)
				snapshotSchema := propertySchema(t, recapSchema, "snapshot")
				assertRequired(
					t,
					snapshotSchema,
					"generated_at",
					"event_cursor",
					"transcript_cursor",
					"queue_generation",
					"consistency",
				)
			},
		},
		{
			name: "ShouldDescribeEveryNamedSessionCatalogStreamPayload",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				operation := operationFor(t, doc, "/api/sessions/catalog-stream", "GET")
				stream := responseSchema(t, operation, 200, specContentTypeEventStream)
				if len(stream.OneOf) != 6 {
					t.Fatalf("session catalog SSE has %d named payloads, want 6", len(stream.OneOf))
				}
				assertRequired(
					t,
					stream.OneOf[3].Value,
					"id",
					"label",
					"provider",
					"resolved_appearance",
					"scope",
					"activity",
					"now",
					"needs_attention",
				)
				assertRequired(t, stream.OneOf[5].Value, "id", "kind", "created_at", "from", "to")
				catalog := stream.OneOf[0].Value
				attention := stream.OneOf[1].Value
				notification := stream.OneOf[2].Value
				assertRequired(t, catalog, "kind", "workspace_id", "session_id")
				assertRequired(t, attention, "session_id", "workspace_id", "from", "to", "class", "at")
				assertRequired(
					t,
					notification,
					"notification_id",
					"session_id",
					"workspace_id",
					"title",
					"body",
					"at",
				)
				mcpAuth := stream.OneOf[4].Value
				assertRequired(t, mcpAuth, "occurrence_id", "workspace_id", "title", "body", "at", "mcp_auth")
				assertPropertyAbsent(t, mcpAuth, "session_id")
				notice := propertySchema(t, mcpAuth, "mcp_auth")
				assertRequired(t, notice, "target", "http_status", "oauth_error")
				assertRequired(t, propertySchema(t, notice, "target"), "owner", "server_name", "scope")
			},
		},
		{
			name: "Should keep queue confirmation and synthetic input classification optional",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()
				const path = "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue"
				clearQueue := operationFor(t, doc, path, http.MethodDelete)
				assertParameter(t, clearQueue, "expected_queued_ids", openapi3.ParameterInQuery, false)
				for _, status := range []int{http.StatusBadRequest, http.StatusConflict} {
					assertRequired(t, jsonResponseSchema(t, clearQueue, status), "error")
				}
				for _, name := range []string{"SessionInputPayload", "SessionEventPayload"} {
					schema := componentSchema(t, doc, name)
					assertNotRequired(t, schema, "synthetic_kind")
					assertSchemaIncludesType(t, propertySchema(t, schema, "synthetic_kind"), "string")
				}
			},
		},
		{
			name: "ShouldDescribeSessionTranscriptStreamAndDirectReadContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				directSession := operationFor(t, doc, "/api/sessions/{session_id}", "GET")
				assertParameter(t, directSession, "session_id", openapi3.ParameterInPath, true)
				assertParameter(t, directSession, "include_health", openapi3.ParameterInQuery, false)
				assertParameter(t, directSession, "skip_mcp_summary", openapi3.ParameterInQuery, false)
				directResponse := jsonResponseSchema(t, directSession, 200)
				assertRequired(t, directResponse, "session")

				transcriptOperation := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript",
					"GET",
				)
				assertParameter(t, transcriptOperation, "limit", openapi3.ParameterInQuery, false)
				assertParameter(t, transcriptOperation, "before_sequence", openapi3.ParameterInQuery, false)
				assertParameterAbsent(t, transcriptOperation, "after_sequence", openapi3.ParameterInQuery)
				assertEnumValues(
					t,
					parameterSchema(t, transcriptOperation, "tool_images", openapi3.ParameterInQuery),
					contract.SessionToolImagesInline,
					contract.SessionToolImagesReference,
				)
				for _, root := range []string{"/api/workspaces/{workspace_id}/sessions/{session_id}", "/api/sessions/{session_id}"} {
					for _, suffix := range []string{"/transcript", "/stream"} {
						mode := parameterSchema(
							t,
							operationFor(t, doc, root+suffix, "GET"),
							"tool_details",
							openapi3.ParameterInQuery,
						)
						assertEnumValues(
							t,
							mode,
							contract.SessionToolDetailsInline,
							contract.SessionToolDetailsReference,
						)
					}
					inherited := operationFor(t, doc, root+"/transcript/inherited", "GET")
					assertEnumValues(
						t,
						parameterSchema(t, inherited, "tool_details", openapi3.ParameterInQuery),
						contract.SessionToolDetailsInline,
					)
					tool := operationFor(t, doc, root+"/transcript/tools/{tool_call_id}", "GET")
					assertParameter(t, tool, "tool_call_id", openapi3.ParameterInPath, true)
					assertParameter(t, tool, "entry_id", openapi3.ParameterInQuery, true)
					assertParameter(t, tool, "tool_images", openapi3.ParameterInQuery, false)
					assertResponseStatus(t, tool, 400)
					assertResponseStatus(t, tool, 404)
					detail := jsonResponseSchema(t, tool, 200)
					assertRequired(t, detail, "entry_id", "epoch", "generation", "updated_sequence", "part")
					propertySchema(t, propertySchema(t, detail, "part"), "details")
				}
				imageOperation := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/images/{digest}",
					"GET",
				)
				assertParameter(t, imageOperation, "digest", openapi3.ParameterInPath, true)
				assertParameter(t, imageOperation, "tool_call_id", openapi3.ParameterInQuery, true)
				assertResponseStatus(t, imageOperation, 404)
				transcriptResponse := jsonResponseSchema(t, transcriptOperation, 200)
				assertRequired(
					t,
					transcriptResponse,
					"entries",
					"epoch",
					"generation",
					"max_sequence",
					"has_older",
					"limit",
				)
				assertPropertyAbsent(t, transcriptResponse, "messages")
				entriesSchema := propertySchema(t, transcriptResponse, "entries")
				if entriesSchema.Items == nil || entriesSchema.Items.Value == nil {
					t.Fatal("expected transcript entries to define an items schema")
				}
				assertRequired(t, entriesSchema.Items.Value, "message", "start_sequence", "sequence")
				assertResponseStatus(t, transcriptOperation, 400)
				assertResponseStatus(t, transcriptOperation, 503)

				streamOperation := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
					"GET",
				)
				assertParameter(t, streamOperation, "Last-Event-ID", openapi3.ParameterInHeader, false)
				assertParameter(t, streamOperation, "after_sequence", openapi3.ParameterInQuery, false)
				assertParameter(t, streamOperation, "epoch", openapi3.ParameterInQuery, false)
				assertParameter(t, streamOperation, "generation", openapi3.ParameterInQuery, false)
				assertParameter(t, streamOperation, "limit", openapi3.ParameterInQuery, false)
				assertEnumValues(
					t,
					parameterSchema(t, streamOperation, "frames", openapi3.ParameterInQuery),
					contract.SessionStreamFrameRaw,
					contract.SessionStreamFrameTranscript,
				)
				assertParameterAbsent(t, streamOperation, "replay", openapi3.ParameterInQuery)
				streamSchema := responseSchema(t, streamOperation, 200, specContentTypeEventStream)
				streamVariantSchema(t, streamSchema, "SessionEventPayload")
				snapshotSchema := streamVariantSchema(t, streamSchema, "TranscriptSnapshotPayload")
				assertRequired(
					t,
					snapshotSchema,
					"session_id",
					"epoch",
					"generation",
					"entries",
					"max_sequence",
					"has_older",
					"reset",
				)
				deltaSchema := streamVariantSchema(t, streamSchema, "TranscriptDeltaPayload")
				assertRequired(
					t,
					deltaSchema,
					"session_id",
					"epoch",
					"generation",
					"entries",
					"cursor",
					"max_sequence",
					"has_more",
				)
				streamVariantSchema(t, streamSchema, "SessionEventPayload")
				assertResponseStatus(t, streamOperation, 503)

				eventsOperation := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/events",
					"GET",
				)
				assertParameter(t, eventsOperation, "limit", openapi3.ParameterInQuery, false)
				historyOperation := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/history",
					"GET",
				)
				assertParameter(t, historyOperation, "limit", openapi3.ParameterInQuery, false)
			},
		},

		{
			name: "ShouldDescribeCreateSessionOptionalFields",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				createSession := operationFor(t, doc, "/api/sessions", "POST")
				createSessionSchema := jsonRequestSchema(t, createSession)
				assertNotRequired(
					t,
					createSessionSchema,
					"agent_name",
					"name",
					"workspace",
					"workspace_path",
				)
				assertPropertyAbsent(t, createSessionSchema, "provider")
				assertPropertyAbsent(t, createSessionSchema, "model")
				assertPropertyAbsent(t, createSessionSchema, "reasoning_effort")
				assertPropertyAbsent(t, createSessionSchema, "speed")
				assertPropertyAbsent(t, createSessionSchema, "runtime")
			},
		},
		{
			name: "ShouldDescribeConfirmedWorktreeForkContract",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				fork := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/worktree-fork",
					"POST",
				)
				request := jsonRequestSchema(t, fork)
				assertRequired(t, request, "confirmed")
				assertNotRequired(t, request, "worktree", "new_worktree")
				assertSchemaHasAdditionalProperties(t, request, false)
				assertResponseStatus(t, fork, 201)
				assertResponseStatus(t, fork, 409)
			},
		},
		{
			name: "ShouldDescribeCreateAgentContract",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				createAgent := operationFor(t, doc, "/api/agents", "POST")
				assertTagsContain(t, createAgent, "agents")
				assertResponseStatus(t, createAgent, 400)
				assertResponseStatus(t, createAgent, 409)
				assertResponseStatus(t, createAgent, 503)

				requestSchema := jsonRequestSchema(t, createAgent)
				assertRequired(t, requestSchema, "scope", "agent")
				assertEnumValues(t, propertySchema(t, requestSchema, "scope"), "workspace", "global")

				agentSchema := propertySchema(t, requestSchema, "agent")
				assertRequired(t, agentSchema, "name", "prompt")
				assertNotRequired(
					t,
					agentSchema,
					"command",
					"provider",
					"model",
					"reasoning_effort",
					"tools",
					"toolsets",
					"deny_tools",
					"permissions",
					"category_path",
					"skills",
				)
				assertEnumValues(
					t,
					propertySchema(t, agentSchema, "permissions"),
					"deny-all",
					"approve-reads",
					"approve-edits",
					"auto",
					"approve-all",
				)
				assertNotRequired(t, agentSchema, "mcp_servers")
				assertRequired(t, propertySchema(t, agentSchema, "mcp_servers").Items.Value, "name")
				for _, name := range []string{"secret_header_values", "secret_env_values"} {
					if !propertySchema(t, propertySchema(t, agentSchema, "mcp_servers").Items.Value, name).WriteOnly {
						t.Fatalf("create MCP %s must be write-only", name)
					}
				}
				assertPropertyAbsent(t, agentSchema, "hooks")

				responseSchema := jsonResponseSchema(t, createAgent, 201)
				assertRequired(t, responseSchema, "agent")
			},
		},
		{
			name: "ShouldDescribeAgentDefinitionMutationContracts",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				for _, operationSpec := range agentDefinitionMutationOperations() {
					operation := operationFor(t, doc, operationSpec.Path, operationSpec.Method)
					assertParameter(t, operation, specProfileKey, openapi3.ParameterInQuery, false)
					assertParameterAbsent(t, operation, "all_profiles", openapi3.ParameterInQuery)
				}
				assertParameter(
					t,
					operationFor(t, doc, "/api/agents", "POST"),
					specProfileKey,
					openapi3.ParameterInQuery,
					false,
				)

				update := operationFor(t, doc, "/api/agents/{name}", "PUT")
				assertParameter(t, update, "name", openapi3.ParameterInPath, true)
				assertResponseStatus(t, update, 409)
				updateSchema := jsonRequestSchema(t, update)
				assertRequired(t, updateSchema, "agent", "expected_digest")
				updateAgentSchema := propertySchema(t, updateSchema, "agent")
				assertNotRequired(t, updateAgentSchema, "mcp_servers")
				for _, name := range []string{"secret_header_values", "secret_env_values"} {
					if !propertySchema(
						t,
						propertySchema(t, updateAgentSchema, "mcp_servers").Items.Value,
						name,
					).WriteOnly {
						t.Fatalf("update MCP %s must be write-only", name)
					}
				}

				deleteAgent := operationFor(t, doc, "/api/agents/{name}", "DELETE")
				assertResponseStatus(t, deleteAgent, 403)
				assertParameter(t, deleteAgent, "workspace", openapi3.ParameterInQuery, false)
				deleteSchema := jsonResponseSchema(t, deleteAgent, 200)
				assertRequired(t, deleteSchema, "name", "origin")
				assertNotRequired(t, deleteSchema, "unshadowed_origin")

				duplicate := operationFor(t, doc, "/api/agents/{name}/duplicate", "POST")
				assertResponseStatus(t, duplicate, 201)
				assertResponseStatus(t, duplicate, 409)
				duplicateSchema := jsonRequestSchema(t, duplicate)
				assertRequired(t, duplicateSchema, "name")
				assertNotRequired(t, duplicateSchema, "scope", "workspace", "overrides")
				assertEnumValues(t, propertySchema(t, duplicateSchema, "scope"), "workspace", "global")

				for _, path := range []string{"/api/agents", "/api/agents/catalog", "/api/agents/{name}"} {
					read := operationFor(t, doc, path, "GET")
					assertParameter(t, read, specProfileKey, openapi3.ParameterInQuery, false)
					assertParameterAbsent(t, read, "all_profiles", openapi3.ParameterInQuery)
				}

				getAgent := operationFor(t, doc, "/api/agents/{name}", "GET")
				getSchema := jsonResponseSchema(t, getAgent, 200)
				agentSchema := propertySchema(t, getSchema, "agent")
				assertRequired(
					t,
					agentSchema,
					"name",
					"provider",
					"origin",
					"definition_digest",
					"prompt",
				)
				assertEnumValues(t, propertySchema(t, agentSchema, "origin"), "global", "workspace")
			},
		},
		{
			name: "ShouldDescribeProviderModelCatalogAndOpenAIProjection",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				for _, route := range []struct{ path, method string }{
					{"/api/providers", http.MethodGet},
					{"/api/model-catalog/models", http.MethodGet},
					{"/api/model-catalog/models/refresh", http.MethodPost},
					{"/api/model-catalog/sources/status", http.MethodGet},
				} {
					operation := operationFor(t, doc, route.path, route.method)
					assertParameter(t, operation, specProfileKey, openapi3.ParameterInQuery, false)
				}

				listModels := operationFor(t, doc, "/api/model-catalog/providers/{provider_id}/models", "GET")
				assertTagsContain(t, listModels, "providers")
				assertParameter(t, listModels, "provider_id", openapi3.ParameterInPath, true)
				assertParameter(t, listModels, "view", openapi3.ParameterInQuery, false)
				assertParameter(t, listModels, "source_id", openapi3.ParameterInQuery, false)
				assertParameter(t, listModels, "refresh", openapi3.ParameterInQuery, false)
				assertParameter(t, listModels, "include_stale", openapi3.ParameterInQuery, false)
				listSchema := jsonResponseSchema(t, listModels, 200)
				assertRequired(t, listSchema, "models")

				refresh := operationFor(t, doc, "/api/model-catalog/providers/{provider_id}/models/refresh", "POST")
				if refresh.RequestBody == nil || refresh.RequestBody.Value == nil ||
					refresh.RequestBody.Value.Required {
					t.Fatalf("refresh request body required = %#v, want optional body", refresh.RequestBody)
				}
				assertResponseStatus(t, refresh, 503)
				for _, path := range []string{
					"/api/model-catalog/models/refresh",
					"/api/model-catalog/providers/{provider_id}/models/refresh",
				} {
					for _, status := range []int{500, 503} {
						schema := jsonResponseSchema(t, operationFor(t, doc, path, "POST"), status)
						for _, body := range []map[string]any{
							{"error": "catalog unavailable"},
							{
								"error": "catalog refresh failed",
								"sources": []any{map[string]any{
									"source_id": "provider_live:cursor", "source_kind": "provider_live",
									"provider_id": "cursor", "priority": float64(110),
									"refresh_state": "failed", "row_count": float64(0), "stale": false,
									"failure_reason": "auth_required",
								}},
							},
						} {
							if err := schema.VisitJSON(body); err != nil {
								t.Fatalf("%s status %d rejects refresh error payload: %v", path, status, err)
							}
						}
					}
				}

				curate := operationFor(
					t,
					doc,
					"/api/model-catalog/providers/{provider_id}/models/curate",
					"POST",
				)
				assertParameter(t, curate, "provider_id", openapi3.ParameterInPath, true)
				assertRequired(t, jsonRequestSchema(t, curate), "model_id")
				effortSchema := propertySchema(t, jsonRequestSchema(t, curate), "default_effort")
				assertSchemaIncludesType(t, effortSchema, openapi3.TypeString)
				if err := effortSchema.VisitJSON("provider-next"); err != nil {
					t.Fatalf("provider effort rejected by wire schema: %v", err)
				}

				assertResponseStatus(t, curate, 422)
				assertResponseStatus(t, curate, 503)

				status := operationFor(t, doc, "/api/model-catalog/sources/status", "GET")
				statusSchema := jsonResponseSchema(t, status, 200)
				assertRequired(t, statusSchema, "sources")

				openAI := operationFor(t, doc, "/api/openai/v1/models", "GET")
				assertTagsContain(t, openAI, "openai")
				assertParameter(t, openAI, "provider_id", openapi3.ParameterInQuery, false)
				openAISchema := jsonResponseSchema(t, openAI, 200)
				assertRequired(t, openAISchema, "object", "data")
				assertResponseStatus(t, openAI, 403)
				assertResponseStatus(t, openAI, 503)
				openAIForbidden := jsonResponseSchema(t, openAI, 403)
				assertRequired(t, openAIForbidden, "error")
				assertRequired(t, propertySchema(t, openAIForbidden, "error"), "code", "message")
				openAIUnavailable := jsonResponseSchema(t, openAI, 503)
				assertRequired(t, openAIUnavailable, "error")
				assertRequired(t, propertySchema(t, openAIUnavailable, "error"), "code", "message")
			},
		},
		{
			name: "ShouldDescribeApproveSessionRequiredFields",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				approveSession := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/approve",
					"POST",
				)
				approveSchema := jsonRequestSchema(t, approveSession)
				assertRequired(t, approveSchema, "request_id", "turn_id", "decision")
			},
		},
		{
			name: "ShouldDescribeClarificationAnswerWithoutCallerOwnedScope",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				answer := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications/{request_id}/answer",
					"POST",
				)
				request := jsonRequestSchema(t, answer)
				assertNotRequired(t, request, "workspace_id", "agent_name", "fallback")
				response := jsonResponseSchema(t, answer, 200)
				assertRequired(t, response, "choice", "choice_indices", "text", "fallback")
				assertSchemaIncludesType(t, propertySchema(t, request, "cancel"), "boolean")
				assertSchemaIncludesType(t, propertySchema(t, response, "canceled"), "boolean")
				items := propertySchema(t, request, "answers").Items.Value
				assertSchemaIncludesType(t, propertySchema(t, items, "choice_index"), "integer")
				assertSchemaIncludesType(t, propertySchema(t, items, "choice_indices"), "array")
				assertSchemaIncludesType(t, propertySchema(t, items, "text"), "string")
				assertRequired(
					t,
					propertySchema(t, response, "answers").Items.Value,
					"choice",
					"choice_indices",
					"text",
				)
				assertResponseStatus(t, answer, 400)
				assertResponseStatus(t, answer, 404)
				assertResponseStatus(t, answer, 409)
			},
		},
		{
			name: "ShouldDescribeAutomationJobSchemasAndEnums",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				for _, operation := range []*openapi3.Operation{
					operationFor(t, doc, "/api/automation/jobs", "GET"),
					operationFor(t, doc, "/api/automation/triggers", "GET"),
				} {
					assertParameter(t, operation, "q", openapi3.ParameterInQuery, false)
					assertParameter(t, operation, "cursor", openapi3.ParameterInQuery, false)
					assertParameter(t, operation, "enabled", openapi3.ParameterInQuery, false)
					assertEnumValues(
						t,
						parameterSchema(t, operation, "source", openapi3.ParameterInQuery),
						"config",
						"package",
						"dynamic",
					)
					pageSchema := propertySchema(t, jsonResponseSchema(t, operation, 200), "page")
					assertRequired(t, pageSchema, "has_more", "total", "limit")
					assertNotRequired(t, pageSchema, "next_cursor")
				}

				createJob := operationFor(t, doc, "/api/automation/jobs", "POST")
				createJobSchema := jsonRequestSchema(t, createJob)
				assertRequired(t, createJobSchema, "scope", "name", "agent_name", "schedule")
				assertNotRequired(t, createJobSchema, "prompt", "required_reads", "target_kind")
				propertySchema(t, createJobSchema, "prompt")
				propertySchema(t, createJobSchema, "required_reads")
				jobs := operationFor(t, doc, "/api/automation/jobs", "GET")
				assertParameter(t, jobs, "agent_name", openapi3.ParameterInQuery, false)
				assertEnumValues(t, parameterSchema(t, jobs, "target", openapi3.ParameterInQuery),
					"agent", "loop", "task", "agent_instance")
				assertNotRequired(t, createJobSchema, "workspace_id", "enabled", "retry", "fire_limit")
				assertEnumValues(
					t,
					propertySchema(t, createJobSchema, "scope"),
					"global",
					"workspace",
					"user",
					workspaceaccess.UserSelector,
				)

				scheduleSchema := propertySchema(t, createJobSchema, "schedule")
				assertRequired(t, scheduleSchema, "mode")
				assertEnumValues(t, propertySchema(t, scheduleSchema, "mode"), "at", "cron", "every")

				retrySchema := propertySchema(t, createJobSchema, "retry")
				assertRequired(t, retrySchema, "strategy", "max_retries", "base_delay")
				assertEnumValues(t, propertySchema(t, retrySchema, "strategy"), "backoff", "none")
			},
		},
		{
			name: "ShouldDescribeAutomationTriggerAndHealthSchemas",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				createTrigger := operationFor(t, doc, "/api/automation/triggers", "POST")
				createTriggerSchema := jsonRequestSchema(t, createTrigger)
				assertRequired(t, createTriggerSchema, "scope", "name", "agent_name", "event")
				// The prompt is optional for an agent_instance target; agent targets still need it.
				assertNotRequired(t, createTriggerSchema, "prompt")
				assertNotRequired(
					t,
					createTriggerSchema,
					"workspace_id",
					"filter",
					"enabled",
					"retry",
					"fire_limit",
					"webhook_id",
					"endpoint_slug",
					"webhook_secret_value",
				)
				assertEnumValues(
					t,
					propertySchema(t, createTriggerSchema, "scope"),
					"global",
					"workspace",
					"user",
					workspaceaccess.UserSelector,
				)

				healthOperation := operationFor(t, doc, "/api/status", "GET")
				healthSchema := jsonResponseSchema(t, healthOperation, 200)
				assertRequired(t, healthSchema, "daemon", "health", "automation", "config", "log_tail")

				automationSchema := propertySchema(t, healthSchema, "automation")
				assertRequired(t, automationSchema, "enabled", "jobs", "triggers", "scheduler_running")
				assertNotRequired(t, automationSchema, "next_fire")
			},
		},
		{
			name: "ShouldDescribeConsentFirstAutomationSuggestionOperations",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				list := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/automation/suggestions",
					"GET",
				)
				if list.OperationID != "listAutomationSuggestions" {
					t.Fatalf("list operation id = %q, want listAutomationSuggestions", list.OperationID)
				}
				assertParameter(t, list, "workspace_id", openapi3.ParameterInPath, true)
				assertEnumValues(
					t,
					parameterSchema(t, list, "status", openapi3.ParameterInQuery),
					"accepted",
					"dismissed",
					"pending",
				)
				listSchema := jsonResponseSchema(t, list, 200)
				assertRequired(t, listSchema, "suggestions")

				accept := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/automation/suggestions/{suggestion_id}/accept",
					"POST",
				)
				if accept.OperationID != "acceptAutomationSuggestion" {
					t.Fatalf("accept operation id = %q, want acceptAutomationSuggestion", accept.OperationID)
				}
				assertParameter(t, accept, "workspace_id", openapi3.ParameterInPath, true)
				assertParameter(t, accept, "suggestion_id", openapi3.ParameterInPath, true)
				propertySchema(t, jsonRequestSchema(t, accept), "job")
				if accept.RequestBody.Value.Required {
					t.Fatal("catalog acceptance must permit an empty body")
				}
				propertySchema(t, propertySchema(t, jsonResponseSchema(t, accept, 200), "suggestion"), "evidence")
				jsonResponseSchema(t, accept, 403)
				assertRequired(t, jsonResponseSchema(t, accept, 200), "suggestion", "job")

				dismiss := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/automation/suggestions/{suggestion_id}/dismiss",
					"POST",
				)
				if dismiss.OperationID != "dismissAutomationSuggestion" {
					t.Fatalf("dismiss operation id = %q, want dismissAutomationSuggestion", dismiss.OperationID)
				}
				assertParameter(t, dismiss, "workspace_id", openapi3.ParameterInPath, true)
				assertParameter(t, dismiss, "suggestion_id", openapi3.ParameterInPath, true)
				assertRequired(t, jsonResponseSchema(t, dismiss, 200), "suggestion")
			},
		},
		{
			name: "ShouldDescribeWebhookHeadersAndAutomationRunEnums",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				webhookOperation := operationFor(t, doc, "/api/webhooks/global/{endpoint}", "POST")
				assertParameter(t, webhookOperation, "endpoint", openapi3.ParameterInPath, true)
				assertParameter(t, webhookOperation, "X-Compozy-Webhook-Timestamp", openapi3.ParameterInHeader, true)
				assertParameter(t, webhookOperation, "X-Compozy-Webhook-Signature", openapi3.ParameterInHeader, true)

				runOperation := operationFor(t, doc, "/api/automation/runs/{id}", "GET")
				runSchema := jsonResponseSchema(t, runOperation, 200)
				runPayloadSchema := propertySchema(t, runSchema, "run")
				assertEnumValues(
					t,
					propertySchema(t, runPayloadSchema, "status"),
					"canceled",
					"completed",
					"delegated",
					"failed",
					"running",
					"scheduled",
				)
			},
		},
		{
			name: "ShouldDescribeSkillOperationsAgentAwareQueryParams",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				listSkills := operationFor(t, doc, "/api/skills", "GET")
				assertParameter(t, listSkills, "workspace", openapi3.ParameterInQuery, false)
				assertParameter(t, listSkills, "for_agent", openapi3.ParameterInQuery, false)
				listSkillsSchema := jsonResponseSchema(t, listSkills, 200)
				skillSchema := propertySchema(t, listSkillsSchema, "skills").Items.Value
				assertRequired(t, skillSchema, "activation", "origin")
				activationSchema := propertySchema(t, skillSchema, "activation")
				assertRequired(t, activationSchema, "active")
				activationReasonSchema := propertySchema(t, activationSchema, "reasons").Items.Value
				assertRequired(t, activationReasonSchema, "gate", "code", "message")
				assertEnumValues(
					t,
					propertySchema(t, activationReasonSchema, "code"),
					"capability_context_unavailable",
					"environment_context_unavailable",
					"environment_mismatch",
					"missing_capability",
					"missing_tool",
					"platform_mismatch",
					"tool_context_unavailable",
				)
				provenanceSchema := propertySchema(t, skillSchema, "provenance")
				assertRequired(t, provenanceSchema, "precedence_tier")
				shadowEntrySchema := propertySchema(t, provenanceSchema, "shadowed_by").Items.Value
				assertRequired(t, shadowEntrySchema, "path", "tier", "resolved_to_winner", "detected_at")
				skillDiagnosticsSchema := propertySchema(t, skillSchema, "diagnostics").Items.Value
				assertRequired(t, skillDiagnosticsSchema, "name", "state", "verification_status")
				assertEnumValues(
					t,
					propertySchema(t, skillDiagnosticsSchema, "state"),
					"inactive",
					"shadowed",
					"valid",
					"verification_failed",
				)
				assertEnumValues(
					t,
					propertySchema(t, skillDiagnosticsSchema, "verification_status"),
					"failed",
					"passed",
					"warning",
				)
				failureSchema := propertySchema(t, skillDiagnosticsSchema, "failure")
				assertRequired(t, failureSchema, "code", "message")
				assertNotRequired(t, failureSchema, "expected_hash", "actual_hash")

				getSkill := operationFor(t, doc, "/api/skills/{name}", "GET")
				assertParameter(t, getSkill, "workspace_id", openapi3.ParameterInQuery, false)
				assertParameter(t, getSkill, "for_agent", openapi3.ParameterInQuery, false)
				getSkillSchema := propertySchema(t, jsonResponseSchema(t, getSkill, 200), "skill")
				assertRequired(t, getSkillSchema, "origin")
				exposureSchema := propertySchema(t, getSkillSchema, "exposures").Items.Value
				assertRequired(t, exposureSchema, "target", "path", "status")
				assertEnumValues(t, propertySchema(t, exposureSchema, "status"),
					"broken", "foreign_conflict", "healthy", "missing")

				exposeSkill := operationFor(t, doc, "/api/skills/{name}/expose", "POST")
				assertParameter(t, exposeSkill, "profile", openapi3.ParameterInQuery, false)
				assertParameter(t, exposeSkill, "for_agent", openapi3.ParameterInQuery, false)
				exposeRequestSchema := jsonRequestSchema(t, exposeSkill)
				assertRequired(t, exposeRequestSchema, "targets")
				assertNotRequired(t, exposeRequestSchema, "workspace_id")
				exposeSuccessSchema := jsonResponseSchema(t, exposeSkill, 200)
				assertRequired(t, exposeSuccessSchema, "name", "results", "rolled_back")
				assertNotRequired(t, exposeSuccessSchema, "workspace_id")
				exposeFailureSchema := jsonResponseSchema(t, exposeSkill, 409)
				assertRequired(t, exposeFailureSchema, "error", "name", "results")
				assertNotRequired(t, exposeFailureSchema, "workspace_id", "rolled_back")
				failureErrorSchema := propertySchema(t, exposeFailureSchema, "error")
				assertRequired(t, failureErrorSchema, "code", "message")

				unexposeSkill := operationFor(t, doc, "/api/skills/{name}/unexpose", "POST")
				unexposeSuccessSchema := jsonResponseSchema(t, unexposeSkill, 200)
				assertRequired(t, unexposeSuccessSchema, "name", "results")
				if _, hasRollback := unexposeSuccessSchema.Properties["rolled_back"]; hasRollback {
					t.Fatal("unexpose success schema unexpectedly exposes rolled_back")
				}

				getSkillContent := operationFor(t, doc, "/api/skills/{name}/content", "GET")
				assertParameter(t, getSkillContent, "workspace", openapi3.ParameterInQuery, false)
				assertParameter(t, getSkillContent, "for_agent", openapi3.ParameterInQuery, false)

				getSkillShadows := operationFor(t, doc, "/api/skills/{name}/shadows", "GET")
				assertParameter(t, getSkillShadows, "workspace", openapi3.ParameterInQuery, false)
				assertParameter(t, getSkillShadows, "for_agent", openapi3.ParameterInQuery, false)
				shadowsSchema := jsonResponseSchema(t, getSkillShadows, 200)
				assertRequired(t, shadowsSchema, "name", "winner", "shadows")
				winnerSchema := propertySchema(t, shadowsSchema, "winner")
				assertRequired(t, winnerSchema, "path", "tier", "resolved_to_winner", "detected_at")

				enableSkill := operationFor(t, doc, "/api/skills/{name}/enable", "POST")
				assertParameter(t, enableSkill, "workspace", openapi3.ParameterInQuery, false)
				assertParameter(t, enableSkill, "for_agent", openapi3.ParameterInQuery, false)

				disableSkill := operationFor(t, doc, "/api/skills/{name}/disable", "POST")
				assertParameter(t, disableSkill, "workspace", openapi3.ParameterInQuery, false)
				assertParameter(t, disableSkill, "for_agent", openapi3.ParameterInQuery, false)
			},
		},

		{
			name: "ShouldDescribeToolRegistryContractsAndRoutes",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				listTools := operationFor(t, doc, "/api/tools", "GET")
				assertTagsContain(t, listTools, "tools")
				assertParameter(t, listTools, "view", openapi3.ParameterInQuery, false)
				assertEnumValues(t, parameterSchema(t, listTools, "view", openapi3.ParameterInQuery), "summary", "full")
				assertResponseStatus(t, listTools, http.StatusNotModified)
				summary := responseSchema(t, listTools, http.StatusOK, contract.ToolSummaryMediaType)
				assertRequired(t, summary, "tools", "count", "total", "has_more")
				summaryItem := propertySchema(t, summary, "tools").Items.Value
				assertRequired(t, summaryItem, "descriptor", "availability", "decision")
				descriptor := propertySchema(t, summaryItem, "descriptor")
				assertRequired(t, descriptor, "tool_id", "backend", "access", "check_in_writable", "source")
				assertPropertyAbsent(t, descriptor, "input_schema")
				assertPropertyAbsent(t, descriptor, "output_schema")
				assertParameter(t, listTools, "workspace_id", openapi3.ParameterInQuery, false)
				profileScopedOperations := []struct {
					path   string
					method string
				}{
					{path: "/api/tools", method: "GET"},
					{path: "/api/tools/search", method: "POST"},
					{path: "/api/tools/{id}", method: "GET"},
					{path: "/api/tools/{id}/approvals", method: "POST"},
					{path: "/api/tools/{id}/invoke", method: "POST"},
					{path: "/api/toolsets", method: "GET"},
					{path: "/api/toolsets/{id}", method: "GET"},
				}
				for _, item := range profileScopedOperations {
					operation := operationFor(t, doc, item.path, item.method)
					assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
					assertResponseStatus(t, operation, http.StatusBadRequest)
					assertResponseStatus(t, operation, http.StatusNotFound)
					assertResponseStatus(t, operation, http.StatusConflict)
				}
				invoke := operationFor(t, doc, "/api/tools/{id}/invoke", "POST")
				errorVariants := []struct {
					status int
					names  []string
				}{
					{http.StatusBadRequest, []string{"ProfileErrorPayload", "ToolErrorResponse", "ErrorPayload"}},
					{http.StatusForbidden, []string{"ToolErrorResponse", "ErrorPayload"}},
				}
				for _, variant := range errorVariants {
					schema := jsonResponseSchema(t, invoke, variant.status)
					refs := make([]string, 0, len(schema.OneOf))
					for _, ref := range schema.OneOf {
						refs = append(refs, strings.TrimPrefix(ref.Ref, "#/components/schemas/"))
					}
					if !slices.Equal(refs, variant.names) {
						t.Fatalf("tool invoke HTTP %d variants = %v, want %v", variant.status, refs, variant.names)
					}
				}
				if schema := jsonResponseSchema(
					t,
					operationFor(t, doc, "/api/tools/{id}/invoke", "POST"),
					http.StatusConflict,
				); len(
					schema.OneOf,
				) != 2 {
					t.Fatalf("profile-scoped tool conflict variants = %d, want 2", len(schema.OneOf))
				}
				listSchema := jsonResponseSchema(t, listTools, 200)
				assertRequired(t, listSchema, "tools")
				toolsSchema := propertySchema(t, listSchema, "tools")
				if toolsSchema.Items == nil || toolsSchema.Items.Value == nil {
					t.Fatal("expected tools to define an items schema")
				}
				toolSchema := toolsSchema.Items.Value
				assertRequired(t, toolSchema, "descriptor", "availability", "decision")
				descriptorSchema := propertySchema(t, toolSchema, "descriptor")
				assertNotRequired(t, descriptorSchema, "remote_scope")
				assertSchemaIncludesType(t, propertySchema(t, descriptorSchema, "remote_scope"), "string")
				assertRequired(
					t,
					descriptorSchema,
					"tool_id",
					"backend",
					"description",
					"input_schema",
					"source",
					"visibility",
					"risk",
					"read_only",
					"destructive",
					"open_world",
					"requires_interaction",
					"concurrency_safe",
				)
				searchTools := operationFor(t, doc, "/api/tools/search", "POST")
				assertTagsContain(t, searchTools, "tools")
				searchRequest := jsonRequestSchema(t, searchTools)
				assertRequired(t, searchRequest, "query")
				assertNotRequired(t, searchRequest, "limit", "workspace_id", "session_id", "agent_name")
				searchSchema := jsonResponseSchema(t, searchTools, 200)
				assertRequired(t, searchSchema, "tools")
				assertEnumValues(
					t,
					propertySchema(t, propertySchema(t, descriptorSchema, "backend"), "kind"),
					"extension_host",
					"mcp",
					"native_go",
				)
				assertEnumValues(
					t,
					propertySchema(t, descriptorSchema, "visibility"),
					"internal",
					"model",
					"operator",
					"session",
				)
				assertEnumValues(
					t,
					propertySchema(t, descriptorSchema, "risk"),
					"destructive",
					"mutating",
					"open_world",
					"read",
				)

				assertResponseStatus(t, invoke, 202)
				assertResponseStatus(t, invoke, 507)
				invokeRequest := jsonRequestSchema(t, invoke)
				assertRequired(t, invokeRequest, "input")
				assertNotRequired(t, invokeRequest, "approval_token", "session_id", "workspace_id")
				errorSchema := jsonResponseSchema(t, invoke, 202)
				errorPayload := propertySchema(t, errorSchema, "error")
				assertRequired(t, errorPayload, "code", "message")
				propertySchema(t, errorPayload, "input_schema")
				assertNotRequired(t, errorPayload, "input_schema")
				assertEnumValues(
					t,
					propertySchema(t, errorPayload, "code"),
					toolErrorCodeValues()...,
				)
				persistenceError := jsonResponseSchema(t, invoke, 507)
				persistencePayload := propertySchema(t, persistenceError, "error")
				assertRequired(t, persistencePayload, "code", "message")
				assertNotRequired(t, persistencePayload, "partial_result")

				approval := operationFor(t, doc, "/api/tools/{id}/approvals", "POST")
				approvalSchema := jsonResponseSchema(t, approval, 201)
				assertRequired(
					t,
					propertySchema(t, approvalSchema, "approval"),
					"approval_token",
					"expires_at",
					"tool_id",
					"input_digest",
				)

				sessionTools := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/tools",
					"GET",
				)
				assertTagsContain(t, sessionTools, "sessions", "tools")
				assertParameter(t, sessionTools, "workspace_id", openapi3.ParameterInPath, true)
				assertParameter(t, sessionTools, "session_id", openapi3.ParameterInPath, true)
				assertResponseStatus(t, sessionTools, 200)
				sessionSearch := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/sessions/{session_id}/tools/search",
					"POST",
				)
				assertTagsContain(t, sessionSearch, "sessions", "tools")
				assertParameter(t, sessionSearch, "workspace_id", openapi3.ParameterInPath, true)
				assertParameter(t, sessionSearch, "session_id", openapi3.ParameterInPath, true)
				sessionSearchRequest := jsonRequestSchema(t, sessionSearch)
				assertRequired(t, sessionSearchRequest, "query")
				assertNotRequired(t, sessionSearchRequest, "limit", "workspace_id", "session_id", "agent_name")
				sessionSearchSchema := jsonResponseSchema(t, sessionSearch, 200)
				assertRequired(t, sessionSearchSchema, "tools")

				artifactRead := operationFor(
					t,
					doc,
					"/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
					"GET",
				)
				assertTagsContain(t, artifactRead, "tools")
				assertParameter(t, artifactRead, "workspace_id", openapi3.ParameterInPath, true)
				assertParameter(t, artifactRead, "artifact_id", openapi3.ParameterInPath, true)
				assertParameter(t, artifactRead, "offset", openapi3.ParameterInQuery, false)
				assertParameter(t, artifactRead, "limit", openapi3.ParameterInQuery, false)
				assertParameter(t, artifactRead, "profile", openapi3.ParameterInQuery, false)
				artifactPage := jsonResponseSchema(t, artifactRead, 200)
				assertRequired(
					t,
					artifactPage,
					"artifact",
					"offset",
					"bytes",
					"total_bytes",
					"data_base64",
					"next_offset",
					"eof",
				)
				assertRequired(t, propertySchema(t, artifactPage, "artifact"), "uri")
				assertResponseStatus(t, artifactRead, 400)
				assertResponseStatus(t, artifactRead, 404)
				assertResponseStatus(t, artifactRead, 502)
				assertResponseStatus(t, artifactRead, 503)

				toolsets := operationFor(t, doc, "/api/toolsets", "GET")
				assertTagsContain(t, toolsets, "toolsets")
				toolsetsSchema := jsonResponseSchema(t, toolsets, 200)
				assertRequired(t, toolsetsSchema, "toolsets")
				toolsetsItems := propertySchema(t, toolsetsSchema, "toolsets")
				if toolsetsItems.Items == nil || toolsetsItems.Items.Value == nil {
					t.Fatal("expected toolsets to define an items schema")
				}
				toolsetSchema := toolsetsItems.Items.Value
				assertRequired(t, toolsetSchema, "id", "status")
				assertNotRequired(t, toolsetSchema, "reason_codes", "expanded_tools")
				toolset := operationFor(t, doc, "/api/toolsets/{id}", "GET")
				assertTagsContain(t, toolset, "toolsets")
				assertParameter(t, toolset, "id", openapi3.ParameterInPath, true)
				toolsetResponse := jsonResponseSchema(t, toolset, 200)
				assertRequired(t, propertySchema(t, toolsetResponse, "toolset"), "id", "status")
			},
		},

		{
			name: "ShouldRegisterLoopExecutionAndObserveOperations",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				operations := []struct {
					path   string
					method string
				}{
					{path: "/api/loop-executions", method: "GET"},
					{path: "/api/loop-executions/summary", method: "GET"},
					{path: "/api/loop-nodes", method: "GET"},
					{path: "/api/sessions/finished-summary", method: "GET"},
					{path: "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions", method: "GET"},
					{
						path:   "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}",
						method: "GET",
					},
					{
						path:   "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}/result",
						method: "GET",
					},
					{path: "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/requeue", method: "POST"},
					{path: "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/cancel", method: "POST"},
					{path: "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/amend", method: "POST"},
				}

				for _, operation := range operations {
					t.Run(operation.method+" "+operation.path, func(t *testing.T) {
						t.Parallel()
						operationFor(t, doc, operation.path, operation.method)
					})
				}

				for _, retiredPath := range []string{
					"/api/tasks",
					"/api/task-runs/{id}",
					"/api/observe/tasks/dashboard",
					"/api/observe/tasks/inbox",
					"/api/scheduler/backlog",
					"/api/agent/coordinator/config",
				} {
					if doc.Paths.Value(retiredPath) != nil {
						t.Fatalf("retired path %q must not be present in OpenAPI spec", retiredPath)
					}
				}
			},
		},
		{
			name: "ShouldRegisterAgentAutonomyOperationsAndSchemas",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				operations := []struct {
					path   string
					method string
				}{
					{path: "/api/agent/me", method: "GET"},
					{path: "/api/agent/context", method: "GET"},
					{path: "/api/agent/spawn", method: "POST"},
					{path: "/api/agent/notify", method: "POST"},
				}
				for _, operation := range operations {
					t.Run(operation.method+" "+operation.path, func(t *testing.T) {
						t.Parallel()
						spec := operationFor(t, doc, operation.path, operation.method)
						assertTagsContain(t, spec, "agent")
						assertParameter(
							t,
							spec,
							agentidentity.HeaderSessionID,
							openapi3.ParameterInHeader,
							true,
						)
						assertParameter(
							t,
							spec,
							agentidentity.HeaderAgent,
							openapi3.ParameterInHeader,
							true,
						)
						assertParameterAbsent(
							t,
							spec,
							"X-Compozy-Workspace-ID",
							openapi3.ParameterInHeader,
						)
					})
				}

				contextOperation := operationFor(t, doc, "/api/agent/context", "GET")
				contextSchema := jsonResponseSchema(t, contextOperation, 200)
				assertRequired(t, contextSchema, "context")
				contextPayload := propertySchema(t, contextSchema, "context")
				assertRequired(
					t,
					contextPayload,
					"self",
					"workspace",
					"session",
					"loop_execution",
					"capabilities",
					"limits",
					"provenance",
				)
				assertPropertyAbsent(t, contextPayload, "task")

				spawnOperation := operationFor(t, doc, "/api/agent/spawn", "POST")
				spawnSchema := jsonRequestSchema(t, spawnOperation)
				assertRequired(
					t,
					spawnSchema,
					"agent_name",
					"spawn_role",
					"ttl_seconds",
					"auto_stop_on_parent",
					"permissions",
				)
				assertEnumValues(t, propertySchema(t, spawnSchema, "speed"), "normal", "fast")
				spawnResponse := jsonResponseSchema(t, spawnOperation, 201)
				lineageSchema := propertySchema(t, propertySchema(t, spawnResponse, "spawn"), "lineage")
				assertRequired(
					t,
					lineageSchema,
					"spawn_depth",
					"auto_stop_on_parent",
					"spawn_budget",
					"permission_policy",
				)
			},
		},
		{
			name: "ShouldDescribeSchedulerControlSchemas",
			check: func(t *testing.T, doc *openapi3.T) {
				t.Helper()

				status := operationFor(t, doc, "/api/scheduler", "GET")
				assertTagsContain(t, status, "scheduler")
				assertParameterAbsent(t, status, "profile", openapi3.ParameterInQuery)
				assertParameterAbsent(t, status, "all_profiles", openapi3.ParameterInQuery)
				statusResponse := jsonResponseSchema(t, status, 200)
				assertRequired(t, statusResponse, "scheduler")
				schedulerSchema := propertySchema(t, statusResponse, "scheduler")
				assertRequired(
					t,
					schedulerSchema,
					"paused",
					"active_claim_count",
					"queued_run_count",
					"needs_attention_run_count",
					"as_of",
				)
				assertNotRequired(t, schedulerSchema, "paused_by", "paused_at", "paused_reason")
				assertPropertyAbsent(t, schedulerSchema, "paused_task_count")
				assertPropertyAbsent(t, schedulerSchema, "starved_run_count")

				pauseScheduler := operationFor(t, doc, "/api/scheduler/pause", "POST")
				if pauseScheduler.RequestBody == nil || pauseScheduler.RequestBody.Value == nil {
					t.Fatal("pause scheduler missing optional request body schema")
				}
				if pauseScheduler.RequestBody.Value.Required {
					t.Fatal("pause scheduler request body is required, want optional")
				}
				pauseSchema := jsonRequestSchema(t, pauseScheduler)
				assertNotRequired(t, pauseSchema, "reason")
				assertRequired(t, jsonResponseSchema(t, pauseScheduler, 200), "scheduler")
				assertResponseStatus(t, pauseScheduler, 403)
				assertResponseStatus(t, pauseScheduler, 422)

				resumeScheduler := operationFor(t, doc, "/api/scheduler/resume", "POST")
				if resumeScheduler.RequestBody == nil || resumeScheduler.RequestBody.Value == nil {
					t.Fatal("resume scheduler missing optional request body schema")
				}
				if resumeScheduler.RequestBody.Value.Required {
					t.Fatal("resume scheduler request body is required, want optional")
				}
				resumeSchema := jsonRequestSchema(t, resumeScheduler)
				assertNotRequired(t, resumeSchema, "reason")
				assertRequired(t, jsonResponseSchema(t, resumeScheduler, 200), "scheduler")
				assertResponseStatus(t, resumeScheduler, 403)
				assertResponseStatus(t, resumeScheduler, 422)

				drainScheduler := operationFor(t, doc, "/api/scheduler/drain", "POST")
				if drainScheduler.RequestBody == nil || drainScheduler.RequestBody.Value == nil {
					t.Fatal("drain scheduler missing optional request body schema")
				}
				if drainScheduler.RequestBody.Value.Required {
					t.Fatal("drain scheduler request body is required, want optional")
				}
				drainSchema := jsonRequestSchema(t, drainScheduler)
				assertNotRequired(t, drainSchema, "reason", "timeout_seconds")
				timeoutSeconds := propertySchema(t, drainSchema, "timeout_seconds")
				if timeoutSeconds.Format != specFormatInt64 {
					t.Fatalf("scheduler timeout_seconds format = %q, want %q", timeoutSeconds.Format, specFormatInt64)
				}
				if timeoutSeconds.Min == nil || *timeoutSeconds.Min != 0 {
					t.Fatalf("scheduler timeout_seconds minimum = %v, want 0", timeoutSeconds.Min)
				}
				if timeoutSeconds.Max == nil ||
					*timeoutSeconds.Max != float64(contract.SchedulerDrainTimeoutMaxSeconds) {
					t.Fatalf(
						"scheduler timeout_seconds maximum = %v, want %d",
						timeoutSeconds.Max,
						contract.SchedulerDrainTimeoutMaxSeconds,
					)
				}
				drainResponse := jsonResponseSchema(t, drainScheduler, 200)
				assertRequired(
					t,
					drainResponse,
					"scheduler",
					"completed",
					"remaining_claims",
					"started_at",
					"completed_at",
				)
				assertResponseStatus(t, drainScheduler, 403)
				assertResponseStatus(t, drainScheduler, 400)
				assertResponseStatus(t, drainScheduler, 422)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, doc)
		})
	}
}

func TestWriteFileAndEnumHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should render the document in memory with the same bytes as WriteFile", func(t *testing.T) {
		t.Parallel()

		rendered, err := Render()
		if err != nil {
			t.Fatalf("Render() error = %v", err)
		}
		if !json.Valid(rendered) {
			t.Fatalf("Render() output is not valid JSON: %s", string(rendered))
		}
		if !strings.HasSuffix(string(rendered), "\n") {
			t.Fatalf("Render() output must end with newline: %q", string(rendered))
		}

		path := filepath.Join(t.TempDir(), "openapi", "compozy.json")
		if err := WriteFile(path); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("os.ReadFile() error = %v", err)
		}
		if !bytes.Equal(written, rendered) {
			t.Fatalf("WriteFile() output must match Render()")
		}
	})
}

func TestSchemaCustomizerCoversAdditionalEnums(t *testing.T) {
	t.Run("Should accept only a decision for a held item", func(t *testing.T) {
		t.Parallel()
		doc := sharedSpecDocument(t)
		op := operationFor(t, doc, "/api/agent-instances/{id}/suspicious-content/{item_id}/release", "POST")
		schema := op.RequestBody.Value.Content.Get("application/json").Schema.Value
		for _, decision := range []string{"release", "dismiss"} {
			if err := schema.VisitJSON(map[string]any{"decision": decision}); err != nil {
				t.Fatalf("%s: %v", decision, err)
			}
		}
		for _, invalid := range []map[string]any{{}, {"decision": "approve"}, {"decision": "release", "text": "replacement"}} {
			if err := schema.VisitJSON(invalid); err == nil {
				t.Fatalf("accepted invalid decision: %v", invalid)
			}
		}
	})

	t.Parallel()

	tests := []struct {
		name string
		typ  any
	}{
		{name: "ActorKind", typ: actor.KindHuman},
		{name: "ActorOriginKind", typ: actor.OriginKindHTTP},
		{name: "LoopExecutionKind", typ: execution.KindWorker},
		{name: "LoopExecutionStatus", typ: execution.StatusQueued},
		{name: "LoopEnvironmentMode", typ: contract.LoopEnvironmentModePerRun},
		{name: "AutomationSchedulerCatchUpPolicy", typ: automationpkg.SchedulerCatchUpPolicySkipMissed},
		{name: "IssueSeverity", typ: contract.IssueSeverityError},
		{name: "HookSkillSource", typ: hooks.HookSkillSourceBundled},
		{name: "HookExecutorKind", typ: hooks.HookExecutorNative},
		{name: "ToolSource", typ: tools.ToolSourceBuiltin},
		{name: "HostAPIMethod", typ: extensionprotocol.HostAPIMethod("session.read")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := openapi3.NewStringSchema()
			if err := schemaCustomizer("", reflect.TypeOf(tt.typ), "", schema); err != nil {
				t.Fatalf("schemaCustomizer() error = %v", err)
			}
			if len(schema.Enum) == 0 {
				t.Fatalf("schemaCustomizer() enum = %v, want non-empty", schema.Enum)
			}
		})
	}
}

func TestStopWhenSpecSchemaShouldMatchTheDualWireFormat(t *testing.T) {
	t.Parallel()

	schema := openapi3.NewSchema()
	if err := schemaCustomizer("", reflect.TypeFor[dsl.StopWhenSpec](), "", schema); err != nil {
		t.Fatalf("schemaCustomizer() error = %v", err)
	}
	if got, want := len(schema.OneOf), 2; got != want {
		t.Fatalf("stop_when oneOf variants = %d, want %d", got, want)
	}
	if scalar := schema.OneOf[0].Value; scalar == nil || scalar.Type == nil || !scalar.Type.Is("string") {
		t.Fatalf("stop_when scalar schema = %#v, want string", scalar)
	}
	object := schema.OneOf[1].Value
	if object == nil || object.Type == nil || !object.Type.Is("object") ||
		object.AdditionalProperties.Has == nil || *object.AdditionalProperties.Has ||
		!slices.Equal(object.Required, []string{"expr"}) {
		t.Fatalf("stop_when object schema = %#v, want closed object requiring expr", object)
	}
	policy := object.Properties["on_eval_error"].Value
	if policy == nil || !reflect.DeepEqual(policy.Enum, []any{"fail", "exit"}) {
		t.Fatalf("stop_when on_eval_error enum = %#v, want fail and exit", policy)
	}
}

func TestExtensionAuthoringComponentSchemas(t *testing.T) {
	t.Parallel()

	t.Run("Should expose closed validation contracts", func(t *testing.T) {
		t.Parallel()

		document := sharedSpecDocument(t)
		severity := document.Components.Schemas["IssueSeverity"]
		if severity == nil || severity.Value == nil {
			t.Fatal("IssueSeverity component is missing")
		}
		if got, want := severity.Value.Enum, []any{"error", "warning", "warn", "info"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("IssueSeverity enum = %v, want %v", got, want)
		}
		payload := document.Components.Schemas["ExtensionValidatePayload"]
		if payload == nil || payload.Value == nil {
			t.Fatal("ExtensionValidatePayload component is missing")
		}
		for _, field := range []string{"status", "format", "issues"} {
			if !slices.Contains(payload.Value.Required, field) {
				t.Fatalf("ExtensionValidatePayload required = %v, want %q", payload.Value.Required, field)
			}
		}
	})
}

func TestEnumHelpersReturnStableValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "hook skill source values",
			got:  hookSkillSourceValues(),
			want: []string{"bundled", "marketplace", "user", "additional", "workspace"},
		},
		{
			name: "hook executor kind values",
			got:  hookExecutorKindValues(),
			want: []string{"native", "subprocess", "wasm"},
		},
		{
			name: "tool source values",
			got:  toolSourceValues(),
			want: []string{"builtin", "mcp", "extension", "dynamic"},
		},
		{
			name: "actor kind values",
			got:  actorKindValues(),
			want: []string{"human", "agent_session", "automation", "extension", "daemon"},
		},
		{
			name: "actor origin kind values",
			got:  actorOriginKindValues(),
			want: []string{
				"cli",
				"web",
				"uds",
				"http",
				"automation",
				"extension",
				"agent_session",
				"daemon",
			},
		},
		{
			name: "automation scheduler catch-up policy values",
			got:  automationSchedulerCatchUpPolicyValues(),
			want: []string{"skip_missed", "coalesce", "replay", "run_once_on_catchup"},
		},
		{
			name: "loop run status values",
			got:  loopRunStatusValues(),
			want: contract.LoopRunStatusValues(),
		},
		{
			name: "loop run event kind values",
			got:  loopRunEventKindValues(),
			want: contract.LoopRunEventKindValues(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !slices.Equal(tt.got, tt.want) {
				t.Fatalf("values = %v, want %v", tt.got, tt.want)
			}
		})
	}

	t.Run("Should include config path failures in tool reason codes", func(t *testing.T) {
		t.Parallel()

		if got := toolReasonCodeValues(); !slices.Contains(got, string(tools.ReasonConfigPathNotFound)) {
			t.Fatalf("toolReasonCodeValues() = %v, want %q", got, tools.ReasonConfigPathNotFound)
		}
	})

	t.Run("Should host api method values", func(t *testing.T) {
		t.Parallel()

		got := hostAPIMethodValues()
		if !slices.IsSorted(got) {
			t.Fatalf("values are not sorted: %v", got)
		}
		for _, want := range []string{"loops/executions/list", "sessions/health/get", "agents/soul/get"} {
			if !contains(got, want) {
				t.Fatalf("expected %q in host api method values %v", want, got)
			}
		}
	})
}

func operationFor(t *testing.T, doc *openapi3.T, path string, method string) *openapi3.Operation {
	t.Helper()

	pathItem := doc.Paths.Value(path)
	if pathItem == nil {
		t.Fatalf("missing path %q", path)
	}
	operation := pathItem.GetOperation(method)
	if operation == nil {
		t.Fatalf("missing operation %s %s", method, path)
	}
	return operation
}

func jsonResponseSchema(t *testing.T, operation *openapi3.Operation, status int) *openapi3.Schema {
	t.Helper()

	return responseSchema(t, operation, status, "application/json")
}

func responseSchema(t *testing.T, operation *openapi3.Operation, status int, contentType string) *openapi3.Schema {
	t.Helper()

	responseRef := operation.Responses.Status(status)
	if responseRef == nil || responseRef.Value == nil {
		t.Fatalf("missing %d response", status)
	}
	mediaType := responseRef.Value.Content.Get(contentType)
	if mediaType == nil || mediaType.Schema == nil || mediaType.Schema.Value == nil {
		t.Fatalf("missing %s schema for %d response", contentType, status)
	}
	return mediaType.Schema.Value
}

func jsonRequestSchema(t *testing.T, operation *openapi3.Operation) *openapi3.Schema {
	t.Helper()

	if operation.RequestBody == nil || operation.RequestBody.Value == nil {
		t.Fatal("missing request body")
	}
	mediaType := operation.RequestBody.Value.Content.Get("application/json")
	if mediaType == nil || mediaType.Schema == nil || mediaType.Schema.Value == nil {
		t.Fatal("missing application/json request schema")
	}
	return mediaType.Schema.Value
}

func propertySchema(t *testing.T, schema *openapi3.Schema, name string) *openapi3.Schema {
	t.Helper()
	schema = resolvedTestSchema(schema)

	propertyRef := schema.Properties[name]
	if propertyRef == nil || propertyRef.Value == nil {
		t.Fatalf("missing property %q", name)
	}
	return resolvedTestSchema(propertyRef.Value)
}

func assertAgentNameRequestSchema(t *testing.T, owner string, schema *openapi3.Schema, pattern string) {
	t.Helper()

	if schema.Type == nil || !schema.Type.Is("string") {
		t.Fatalf("%s type = %#v, want string", owner, schema.Type)
	}
	if schema.Pattern != pattern {
		t.Fatalf("%s pattern = %q, want %q", owner, schema.Pattern, pattern)
	}
	if schema.MaxLength == nil || *schema.MaxLength != uint64(compozyconfig.AgentNameMaxLength) {
		t.Fatalf("%s maxLength = %v, want %d", owner, schema.MaxLength, compozyconfig.AgentNameMaxLength)
	}
}

func assertPropertyAbsent(t *testing.T, schema *openapi3.Schema, name string) {
	t.Helper()

	if propertyRef := schema.Properties[name]; propertyRef != nil {
		t.Fatalf("expected property %q to be absent", name)
	}
}

func assertParameter(t *testing.T, operation *openapi3.Operation, name string, in string, required bool) {
	t.Helper()

	parameterSchema(t, operation, name, in)
	for _, ref := range operation.Parameters {
		if ref == nil || ref.Value == nil {
			continue
		}
		if ref.Value.Name == name && ref.Value.In == in {
			if ref.Value.Required != required {
				t.Fatalf("parameter %s in %s required = %v, want %v", name, in, ref.Value.Required, required)
			}
			return
		}
	}
	t.Fatalf("missing parameter %q in %s", name, in)
}

func assertParameterAbsent(t *testing.T, operation *openapi3.Operation, name string, in string) {
	t.Helper()

	for _, ref := range operation.Parameters {
		if ref == nil || ref.Value == nil {
			continue
		}
		if ref.Value.Name == name && ref.Value.In == in {
			t.Fatalf("expected parameter %q in %s to be absent", name, in)
		}
	}
}

func parameterSchema(t *testing.T, operation *openapi3.Operation, name string, in string) *openapi3.Schema {
	t.Helper()

	for _, ref := range operation.Parameters {
		if ref == nil || ref.Value == nil {
			continue
		}
		if ref.Value.Name == name && ref.Value.In == in {
			if ref.Value.Schema == nil || ref.Value.Schema.Value == nil {
				t.Fatalf("missing schema for parameter %q in %s", name, in)
			}
			return ref.Value.Schema.Value
		}
	}
	t.Fatalf("missing parameter %q in %s", name, in)
	return nil
}

func assertResponseStatus(t *testing.T, operation *openapi3.Operation, status int) {
	t.Helper()

	if ref := operation.Responses.Status(status); ref == nil || ref.Value == nil {
		t.Fatalf("missing %d response", status)
	}
}

func assertTagsContain(t *testing.T, operation *openapi3.Operation, tags ...string) {
	t.Helper()

	for _, tag := range tags {
		if !contains(operation.Tags, tag) {
			t.Fatalf("expected tags %v to contain %q", operation.Tags, tag)
		}
	}
}

func assertRequired(t *testing.T, schema *openapi3.Schema, names ...string) {
	t.Helper()
	for _, name := range names {
		if !contains(schema.Required, name) {
			t.Fatalf("expected %q to be required, got %v", name, schema.Required)
		}
	}
}

func assertNotRequired(t *testing.T, schema *openapi3.Schema, names ...string) {
	t.Helper()
	for _, name := range names {
		if contains(schema.Required, name) {
			t.Fatalf("expected %q to be optional, got %v", name, schema.Required)
		}
	}
}

func assertEnumValues(t *testing.T, schema *openapi3.Schema, values ...string) {
	t.Helper()

	got := make([]string, 0, len(schema.Enum))
	for idx, value := range schema.Enum {
		text, ok := value.(string)
		if !ok {
			t.Fatalf("expected enum[%d] to be string, got %T", idx, value)
		}
		got = append(got, text)
	}

	want := append([]string(nil), values...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected enum values %v, got %v", want, got)
	}
}

func assertSchemaIncludesType(t *testing.T, schema *openapi3.Schema, want string) {
	t.Helper()

	if !schemaIncludesType(schema, want) {
		t.Fatalf("expected schema types to include %q, got %#v", want, schema.Type)
	}
}

func assertSchemaHasAdditionalProperties(t *testing.T, schema *openapi3.Schema, want bool) {
	t.Helper()

	if want {
		if schema.AdditionalProperties.Schema == nil &&
			(schema.AdditionalProperties.Has == nil || !*schema.AdditionalProperties.Has) {
			t.Fatalf("expected additionalProperties to be allowed, got %#v", schema.AdditionalProperties)
		}
		return
	}
	if schema.AdditionalProperties.Has == nil {
		t.Fatalf("expected additionalProperties=%v, got nil", want)
	}
	if got := *schema.AdditionalProperties.Has; got != want {
		t.Fatalf("expected additionalProperties=%v, got %v", want, got)
	}
}

func assertAdditionalPropertiesSchemaIncludesType(t *testing.T, schema *openapi3.Schema, want string) {
	t.Helper()

	additional := schema.AdditionalProperties.Schema
	if additional == nil || additional.Value == nil {
		t.Fatalf("expected typed additionalProperties schema, got %#v", schema.AdditionalProperties)
	}
	assertSchemaIncludesType(t, additional.Value, want)
}

func contains(values []string, target string) bool {
	return slices.Contains(values, target)
}

func TestDocumentSchemaComponents(t *testing.T) {
	t.Parallel()
	doc := sharedSpecDocument(t)
	t.Run("Should publish named components and retain the existing component names", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"SessionPayload", "WorkspacePayload", "SendPromptResultPayload", "SessionCompactRequest", "OptionalStringList"} {
			if doc.Components.Schemas[name] == nil {
				t.Errorf("missing component %s", name)
			}
		}
		baseline := readSchemaBaseline(t)
		components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
		removeRetiredWindowManagerComponents(t, components)
		for name := range components {
			if doc.Components.Schemas[name] == nil {
				t.Errorf("removed existing component %s", name)
			}
		}
		for _, target := range []struct{ path, method, status string }{
			{"/api/sessions", http.MethodPost, "201"},
			{"/api/workspaces/{workspace_id}/sessions/{session_id}", http.MethodGet, "200"},
		} {
			body := operationFor(t, doc, target.path, target.method).Responses.Value(target.status).Value.Content["application/json"].Schema
			if body.Ref == "" {
				t.Errorf("%s response must reference its named response component", target.path)
			}
			if body.Value.Properties["session"].Ref != "#/components/schemas/SessionPayload" {
				t.Errorf("%s session payload was inlined", target.path)
			}
		}
	})
	t.Run("Should pass the OpenAPI and generator compatibility checks", func(t *testing.T) {
		t.Parallel()
		if err := doc.Validate(t.Context()); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if err := lintDocumentSchemas(doc); err != nil {
			t.Fatalf("lint: %v", err)
		}
	})
	t.Run("Should describe both prompt outcomes and experimental app token operations", func(t *testing.T) {
		t.Parallel()
		prompt := operationFor(t, doc, "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt", http.MethodPost)
		content := prompt.Responses.Status(200).Value.Content
		if content["application/json"] == nil || content[specContentTypeEventStream] == nil {
			t.Fatal("prompt lacks JSON or event-stream media")
		}
		header := prompt.Responses.Status(200).Value.Headers["x-vercel-ai-ui-message-stream"]
		if header == nil || header.Value == nil {
			t.Fatal("prompt lacks stream version header")
		}
		assertEnumValues(t, header.Value.Schema.Value, "v1")
		if prompt.Extensions["x-compozy-stream"] != "ai-sdk-ui-message-stream-v1" {
			t.Fatal("prompt lacks stream protocol marker")
		}
		for _, operation := range appTokenOperations() {
			rendered := operationFor(t, doc, operation.Path, operation.Method)
			if rendered.Extensions["x-stability"] != schemaStabilityExperimental {
				t.Errorf("%s lacks experimental marker", operation.OperationID)
			}
			if !reflect.DeepEqual(
				rendered.Extensions["x-compozy-transports"],
				[]Transport{TransportHTTP, TransportUDS},
			) {
				t.Errorf("%s transport mismatch", operation.OperationID)
			}
		}
	})
}

func TestDocumentSchemaLint(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, suffix string
		schema       *openapi3.Schema
		named        bool
	}{
		{
			name:   "Should reject an OpenAPI 3.1 type array",
			suffix: "/type",
			schema: &openapi3.Schema{Type: &openapi3.Types{"string", "array"}},
		},
		{
			name:   "Should reject integer bounds outside int64",
			suffix: "/maximum",
			schema: openapi3.NewIntegerSchema().WithMax(18446744073709551615),
		},
		{
			name:   "Should reject an inline named component",
			suffix: "named struct SessionPayload",
			schema: openapi3.NewObjectSchema(),
			named:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names := make(map[*openapi3.Schema]string)
			if tc.named {
				tc.schema.Origin = &openapi3.Origin{Key: &openapi3.Location{Name: "SessionPayload"}}
			}
			err := lintSchemaRef(&openapi3.SchemaRef{Value: tc.schema}, "#/fixture/schema", names, false)
			if err == nil || !strings.Contains(err.Error(), "#/fixture/schema") ||
				!strings.Contains(err.Error(), tc.suffix) {
				t.Fatalf("lint error = %v", err)
			}
		})
	}
}

func TestDocumentPreservesSchemaSemantics(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve every existing request response and component schema", func(t *testing.T) {
		t.Parallel()
		baseline := readSchemaBaseline(t)
		correctLegacySessionStreamSchemas(t, baseline)
		applyApprovedAdditiveSchemaChanges(t, baseline)
		addExtensionTranscriptComponentSchemas(t, baseline)
		addSessionSentReplySchema(t, baseline)
		// #1867: side is appended to the existing lineage/derivation vocabulary.
		if addSideChatLineageKind(baseline) == 0 {
			t.Fatal("approved side lineage addition: no historical lineage schemas found")
		}
		if addMCPErrorFields(baseline) == 0 {
			t.Fatal("approved MCP error fields: no historical error schemas found")
		}
		// #1845: extension operation errors name refused input ids and the invalid ones among them.
		if addExtensionInputErrorFields(baseline) == 0 {
			t.Fatal("approved extension input error fields: no historical extension error schemas found")
		}
		// #1845: extension input status items gain the optional setup state classification.
		if addExtensionInputStateField(baseline) == 0 {
			t.Fatal("approved extension input state field: no historical extension input schemas found")
		}
		addNativeReadPagingSchemas(t, baseline)
		addLogsPageSchemas(t, baseline)
		addManualJobWaitParameters(t, baseline)
		if addToolDescriptorSchemaFields(baseline) == 0 {
			t.Fatal("approved output_views and remote_scope additions: no historical tool descriptors found")
		}
		addRemoteToolInvokeResponses(baseline)
		addComputerPlacementSchemas(t, baseline)
		addSettingsMCPHeaderPresence(t, baseline)
		addSettingsHTTPEnabled(t, baseline)
		addMCPFailureClass(t, baseline)
		removeRetiredWindowManagerSettings(t, baseline)
		correctSessionTimeoutRemovalRelease(t, baseline)
		deprecateObservabilityTranscriptSettings(t, baseline)
		removeRetiredWindowManagerWireFields(t, baseline)
		addWindowManagerValidationDocument(t, baseline)
		addWindowManagerTabHookSchemas(t, baseline)
		if addSessionLinkedWorkSchemas(baseline) == 0 {
			t.Fatal("approved linked_work addition: no historical session schemas found")
		}
		addAgentIdentitySchemas(t, baseline)
		addAgentMCPAttachmentSchemas(t, baseline)
		addInstanceReadSchemas(t, baseline)
		addProfileRemovalInstanceCounts(t, baseline)
		addAttentionSummaryFields(t, baseline)
		correctProviderSettingsCommandAuthorship(t, baseline)
		addProviderAndAlwaysOnSettingsSections(t, baseline)
		addAlwaysOnHardeningSchemas(t, baseline)
		addPermanentExtensionRemoveParameter(t, baseline)
		// #1845: extension error unions overlap because every alternative carries `error`.
		relaxOverlappingExtensionErrorUnions(t, baseline)
		// #1195: instance payloads label their owner profile.
		if addAgentInstanceProfileName(baseline) == 0 {
			t.Fatal("approved instance profile_name addition: no historical instance schemas found")
		}
		addSessionRouteProfileSelectors(t, baseline)
		addModelCatalogProfileSelector(t, baseline)
		addRuntimeRecoveryReason(baseline)
		if addApprovalAccessScope(baseline) == 0 {
			t.Fatal("approved access_scope addition: no historical approval grant schemas found")
		}
		// #1249: settings provider auth status reports when its sign-in was last verified live.
		if addSettingsProviderLastProbeAt(baseline) == 0 {
			t.Fatal("approved settings last_probe_at addition: no historical provider auth status schema found")
		}
		// #1265: agent effective runtime reports the effective permission level and its source.
		if addAgentEffectivePermissions(baseline) == 0 {
			t.Fatal("approved effective_runtime permissions addition: no historical agent runtime schema found")
		}
		// #1424: agent effective runtime names the inherited ACP options permission policy excludes.
		if addAgentPolicyExcludedACPOptions(baseline) == 0 {
			t.Fatal("approved policy_excluded_acp_options addition: no historical agent runtime schema found")
		}
		// #1928: agent effective runtime reports the effective fallback chain and its source.
		if addAgentEffectiveFallbackChain(baseline) == 0 {
			t.Fatal("approved effective_runtime fallback_chain addition: no historical agent runtime schema found")
		}
		// #1251: restart status reports a replacement daemon's data-migration progress.
		addRestartProgressComponent(baseline)
		if addRestartMigrationProgress(baseline) == 0 {
			t.Fatal("approved restart progress addition: no historical restart status schema found")
		}
		// #1292: fallback steering exposes its boundary wait and after-turn queue decisions.
		if addBoundarySteerDelivery(baseline) == 0 {
			t.Fatal("approved boundary delivery addition: no historical steering schemas found")
		}
		// #1388: attention notification session rows carry the session's origin.
		if addAttentionNotificationSessionOrigin(baseline) == 0 {
			t.Fatal("approved notification session origin addition: no historical notification schema found")
		}
		// #1326: provider inventory and settings payloads report the always-present enabled state.
		if addProviderEnabledFields(baseline) == 0 {
			t.Fatal("approved provider enabled addition: no historical provider payload schemas found")
		}
		// Provider summaries describe the ACP adapter that CompozyOS installs.
		if addProviderAdapterField(baseline) == 0 {
			t.Fatal("approved provider adapter addition: no historical provider summary schema found")
		}
		// #1326: launches on a disabled provider return their own tool error code.
		if addToolErrorCode(baseline, string(tools.ErrorCodeProviderDisabled)) == 0 {
			t.Fatal("approved provider_disabled tool error: no historical tool error enums found")
		}
		// #1778: boot admission adds a retryable code without changing draining errors.
		if addToolErrorCode(baseline, admission.StartingCode) == 0 {
			t.Fatal("approved daemon_starting tool error: no historical tool error enums found")
		}
		// #2239: a workspace caller without a readable extension log stream gets a distinct tool error.
		if addToolErrorCode(baseline, "extension_logs_scope_unavailable") == 0 {
			t.Fatal("approved extension_logs_scope_unavailable tool error: no historical tool error enums found")
		}
		// otel-telemetry-export: status reports per-signal OpenTelemetry export health.
		addOTelStatusSchema(t, baseline)
		// clarify-text: the pending clarification payload discloses whether free text is accepted.
		addClarifyChoicesOnlyField(t, baseline)
		doc := sharedSpecDocument(t)
		assertAgentReachDocument(t, doc)
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var current map[string]any
		if err := json.Unmarshal(data, &current); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		oldComponents := baseline["components"].(map[string]any)["schemas"].(map[string]any)
		newComponents := current["components"].(map[string]any)["schemas"].(map[string]any)
		addAttentionBellSchemas(t, baseline, current)
		addTranscriptViewBlockField(t, baseline, newComponents)
		removeRetiredGatewaySchemas(t, baseline)
		addMCPHotActivationSchemas(t, baseline, current)
		addMarketplacePluginCatalogSchemas(baseline)
		oldComponents["ExtensionValidatePayload"].(map[string]any)["properties"].(map[string]any)["inputs"] = map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object", "required": []any{"binding", "id", "prompt", "required", "type"},
				"properties": map[string]any{
					"binding": map[string]any{
						"type":     "object",
						"required": []any{"name", "type"},
						"properties": map[string]any{
							"name": map[string]any{"type": "string"},
							"type": map[string]any{"type": "string"},
						},
					},
					"default": map[string]any{}, "id": map[string]any{"type": "string"},
					"prompt": map[string]any{"type": "string"}, "required": map[string]any{"type": "boolean"},
					"type": map[string]any{"type": "string"},
				},
			},
		}
		// The install and preview requests gain the optional replace flag.
		replaceProperty := map[string]any{
			"type": "boolean",
			"description": "Replace the installed extension of the same name. Applies to local_path installs only, " +
				"since published sources replace implicitly. The previous version stays installed only when the " +
				"replacement fails before the reinstall transaction completes; a failure after it returns, such as " +
				"enable failing, does not restore it. A marketplace-owned name is refused with " +
				"extension_name_conflict. Replacing a package attached outside the caller's workspace requires " +
				"operator authority.",
		}
		for _, path := range []string{"/api/extensions", "/api/extensions/preview-install"} {
			requestProperties := baseline
			for _, key := range []string{
				"paths", path, "post", "requestBody", "content", "application/json", "schema", "properties",
			} {
				requestProperties = requestProperties[key].(map[string]any)
			}
			requestProperties["replace"] = replaceProperty
		}

		// Only the installation response gains the optional enable outcome.
		installProperties := baseline
		for _, key := range []string{
			"paths", "/api/extensions", "post", "responses", "201", "content", "application/json", "schema", "properties",
		} {
			installProperties = installProperties[key].(map[string]any)
		}
		installProperties["enable_error"] = map[string]any{
			"type":     "object",
			"nullable": true,
			"properties": map[string]any{
				"error": map[string]any{"type": "string"},
				"code":  map[string]any{"type": "string"},
			},
			"required": []any{"code", "error"},
		}

		oldBrowse := baseline["paths"].(map[string]any)["/api/marketplace"].(map[string]any)["get"].(map[string]any)
		newBrowse := current["paths"].(map[string]any)["/api/marketplace"].(map[string]any)["get"].(map[string]any)
		for index, parameter := range newBrowse["parameters"].([]any) {
			if parameter.(map[string]any)["name"] == "category" {
				oldBrowse["parameters"] = slices.Insert(oldBrowse["parameters"].([]any), index, parameter)
			}
		}

		browseSchema := oldBrowse
		for _, key := range []string{"responses", "200", "content", "application/json", "schema"} {
			browseSchema = browseSchema[key].(map[string]any)
		}
		browseSchema["properties"].(map[string]any)["categories"] = map[string]any{
			"type": "array", "items": map[string]any{
				"type": "object", "properties": map[string]any{
					"count": map[string]any{"type": "integer"},
					"id":    map[string]any{"type": "string"},
					"label": map[string]any{"type": "string"},
				}, "required": []any{"count", "id", "label"},
			},
		}
		browseSchema["required"] = append([]any{"categories"}, browseSchema["required"].([]any)...)

		addCheckInToolSchemaFields(baseline)
		addSessionCatalogExcludeRootParameter(t, baseline)
		addSessionCatalogFolderParameter(t, baseline)
		addSessionCatalogAncestorsSchema(t, baseline)
		// A session list and a search accept a choice to leave out the repeated capabilities of each row.
		addSessionCatalogCapabilitiesParameter(t, baseline, current)
		// #1926: the session list page counts its running sessions beside its total.
		addSessionCatalogPageWorkingSchema(t, baseline)
		addDaemonReadinessSchema(t, baseline, current)
		// #2127: MCP auth status gains the optional last_refresh_failure record.
		addMCPAuthLastRefreshFailureSchema(t, baseline, newComponents)
		// #1644: session payloads name the parent a continued child is listed under.
		if addSessionTreeParentSchema(baseline) == 0 {
			t.Fatal("approved tree_parent_session_id addition: no historical session schemas found")
		}
		// Loop run outcomes explain a terminal decision with optional reason_code, node_id, and message.
		if addLoopRunOutcomeDiagnosticSchemas(baseline) == 0 {
			t.Fatal("approved Loop run outcome diagnostics: no historical outcome schemas found")
		}
		// Authored gate terminal status arrives as the constrained on_result route map.
		if addLoopOnResultSchemas(baseline) == 0 {
			t.Fatal("approved Loop on_result grammar: no historical gate or contract schemas found")
		}
		// Loop run reads add the optional settled terminal cause.
		if addLoopRunTerminalSchemas(baseline, current) == 0 {
			t.Fatal("approved Loop terminal read projection: no historical run payload schemas found")
		}
		// #1943: automation Loop targets carry the optional fire-time input command.
		if addAutomationLoopInputCommandSchema(baseline) == 0 {
			t.Fatal("approved automation Loop input command: no historical Loop target schemas found")
		}
		// #1943: the job update request can patch only the fire-time command.
		if addAutomationJobUpdateLoopInputCommandSchema(baseline) == 0 {
			t.Fatal("approved automation job update command: no historical update request schemas found")
		}
		// #1845: install requests, previews, responses and operation errors gain the experimental dependency fields.
		if added := addExtensionDependencyFields(baseline, newComponents); added < 5 {
			t.Fatalf("approved extension dependency fields: matched %d historical schema kinds, want 5", added)
		}
		// #1845 S7: the experimental dependency guard adds force, dependents and unmet_dependencies.
		addExtensionDependencyGuardFields(t, baseline, current, newComponents)
		addAgentExtensionAndForgeFields(t, baseline)
		// #2154 & #2135: daemon status/identity add optional os; settings endpoints and error payloads
		// add optional revision, expected_revision, and current_revision.
		addDaemonOSAndSettingsRevisionSchemas(t, baseline, newComponents)
		addSwarmSessionSchemaFields(t, baseline, oldComponents)
		addSwarmViewTransportSchemas(t, baseline, oldComponents, newComponents)
		assertExtensionAssetDocument(t, doc)
		addBrowserAndLoopHookEvents(t, baseline)
		addCredentialHookEvents(t, baseline)
		applyLoopSubstrateSpecCutover(t, baseline, current)
		addSessionComputerMoveSchemas(t, baseline, newComponents)
		assertAlwaysOnHardeningFields(t, current)
		// #2471: catalog reads accept instance_threads and echo the applied mode. It runs
		// before the facet parameters, which insert at their index in the current document.
		addSessionCatalogInstanceThreads(t, baseline)
		addSessionCatalogListFacetParameters(t, baseline, current)
		// #2471: the session detail read names the main of the always-on thread that holds it.
		addSessionInstanceThreadMainField(t, baseline, newComponents)
		addSessionQuestionnaireFields(t, baseline, newComponents)
		addSessionLabelFields(t, baseline, newComponents)
		addSessionRewindFields(t, baseline)
		addSessionRestartFields(t, baseline, newComponents)
		// #2586: a side chat reports its first message until its agent gets it.
		addSideFirstMessageField(t, baseline, newComponents)
		addTranscriptSearchWords(t, baseline, current)
		// Insert the resume cursor first. It shifts the historical index of limit.
		addOptionalStreamUpgrades(t, baseline, current)
		addTranscriptPartPatches(t, baseline, current)
		addTranscriptToolMode(t, baseline, current, "tool_images")
		addTranscriptToolMode(t, baseline, current, "tool_details")
		addOptionalQueryFlag(t, baseline, current,
			"/api/workspaces/{workspace_id}/worktrees/{worktree_id}", "delete", "force", "confirm_submodules")
		addBrowserAnnotationFields(t, baseline, newComponents)
		addBrowserUXSchemas(t, baseline, newComponents)
		addUnifiedToolCallFields(t, baseline, newComponents)
		addTerminalActivityClose(t, baseline, newComponents)
		addTerminalScreenModes(t, baseline)
		assertTerminalJournalOutputSchema(t, newComponents)
		addTerminalAppearance(t, baseline)
		addTerminalOwnershipContext(t, baseline)
		addTerminalBackgroundCleanup(t, baseline)
		addTerminalRuns(t, baseline, current)
		addMobileAppSchemas(t, baseline)
		addToolReadAgentNotFoundBody(t, baseline)
		addToolAndMCPReadParameters(t, baseline)
		if addCredentialSchemas(t, baseline) == 0 {
			t.Fatal("approved credential count: no historical session schemas found")
		}
		if addPacmanInstallMethod(baseline) == 0 {
			t.Fatal("approved pacman install method: no historical install_method enums found")
		}
		addProviderQuotaWaitSchemas(t, baseline)
		compareDocumentSchemas(t, baseline["paths"], current["paths"], "#/paths", oldComponents, newComponents)
		for name, oldSchema := range oldComponents {
			compareSchemaContract(
				t,
				oldSchema,
				newComponents[name],
				"#/components/schemas/"+name,
				oldComponents,
				newComponents,
				make(map[string]bool),
			)
		}
	})
}

// compareDocumentSchemas compares parameter schemas. Pin the flag name, location and optional state as well.
func addOptionalQueryFlag(
	t *testing.T, baseline, current map[string]any, path, method, after, flag string,
) {
	t.Helper()
	op := nodeAt(t, baseline, "paths", path, method)
	before := op["parameters"].([]any)
	index := slices.IndexFunc(before, func(value any) bool {
		return value.(map[string]any)["name"] == after
	}) + 1
	parameters := nodeAt(t, current, "paths", path, method)["parameters"].([]any)
	if index == 0 || index >= len(parameters) {
		t.Fatalf("%s %s: missing query flag %s after %s", method, path, flag, after)
	}
	got := maps.Clone(parameters[index].(map[string]any))
	delete(got, "description")
	want := map[string]any{"name": flag, "in": "query", "schema": map[string]any{"type": "boolean"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s %s: expected optional flag %s after %s, got %#v", method, path, flag, after, got)
	}
	op["parameters"] = slices.Insert(before, index, any(want))
}

// A tool read answers 404 with a tool error for an unknown agent. The profile error stays the first body.
func addToolReadAgentNotFoundBody(t *testing.T, baseline map[string]any) {
	t.Helper()
	for _, read := range []struct{ path, method string }{
		{"/api/tools", "get"}, {"/api/tools/search", "post"}, {"/api/toolsets", "get"},
	} {
		responses := nodeAt(t, baseline, "paths", read.path, read.method, "responses")
		notFound := nodeAt(t, responses, "404", "content", "application/json")
		toolError := nodeAt(t, responses, "500", "content", "application/json", "schema")
		notFound["schema"] = map[string]any{"oneOf": []any{notFound["schema"], toolError}}
	}
}

// Marketplace catalog metadata and discovery notices are approved additive contracts.
func addMarketplacePluginCatalogSchemas(value any) {
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			addMarketplacePluginCatalogSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			addMarketplacePluginCatalogSchemas(child)
		}
		if reflect.DeepEqual(node["enum"], []any{"error", "warning", "warn"}) {
			node["enum"] = []any{"error", "warning", "warn", "info"}
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["allow_unverified"] != nil && properties["ref"] != nil && properties["source"] != nil {
			properties["enable"] = map[string]any{"type": "boolean", "default": false,
				"description": "Enable after installation under the same operation lock. " +
					"Activation failure returns 201 with enable_error and retains the installed package and inputs."}
		}
		if ok && properties["severity"] != nil && properties["message"] != nil && properties["path"] != nil {
			properties["code"] = map[string]any{"type": "string"}
		}
		if !ok || properties["install_slug"] == nil || properties["entry_id"] == nil {
			return
		}
		properties["category"] = map[string]any{"type": "string"}
		properties["category_label"] = map[string]any{"type": "string"}
		properties["featured"] = map[string]any{"type": "boolean"}
		required, _ := node["required"].([]any)
		required = append(required, "category", "category_label", "featured")
		slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		node["required"] = required
	}
}

// The historical Window Manager schemas predate the Browser API.
// Pin the new Browser fields on the current document without changing historical request requirements.
func addBrowserUXSchemas(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	old := nodeAt(t, baseline, "components", "schemas")
	nodeAt(t, old, "WindowManagerOpenWindowPayload", "properties")["activate"] = map[string]any{
		"type": "boolean", "nullable": true,
	}
	nodeAt(t, old, "WindowManagerWindowSpecPayload", "properties")["beside_window_id"] = map[string]any{
		"type": "string", "nullable": true,
	}
	// The historical catalog stream defines the attention event inline.
	if matched := addSchemaPropertiesBySignature(
		nodeAt(t, baseline, "paths", "/api/sessions/catalog-stream"),
		[]string{"session_id", "from", "to", "class", "at"},
		0,
		[]string{"source_session_id"},
		map[string]any{"source_session_id": map[string]any{"type": "string"}},
		current,
	); matched != 1 {
		t.Fatalf("matched %d historical session attention schemas, want 1", matched)
	}
	for _, addition := range []struct {
		schema, fields string
		required       bool
	}{
		{"BrowserAnnotationElementDetail", "component_name source", false},
		{"MediaDetail", "component_name source", false},
		{"BrowserError", "awake cause held_by limit own_tab_ids release_after_seconds scope", false},
		{"OpenRequest", "background session_id", false},
		{"WaitRequest", "control_available", false},
		{"SettingsBrowserPayload", "finished_tab_timeout human_control_timeout idle_tab_timeout", false},
		{"CloseResult", "tab", false},
		{"LoginResult", "close_reason", false},
		{"SaveScreenshotResult", "title url", false},
		{"SessionAttentionEventPayload", "source_session_id", false},
		{"TabOrigin", "creator_id session_id", false},
		{"TabSnapshot", "attach_cause closed_at", false},
		{"TabSnapshot", "audible group home_session_id life muted pinned position use", true},
		{"TabPage", "agents_active audible awake catalog pending_logins total", true},
		{"StatusResult", "asleep awake limit", true},
		{"WaitResult", "condition", true},
	} {
		schema := nodeAt(t, current, addition.schema)
		required, _ := schema["required"].([]any)
		for field := range strings.FieldsSeq(addition.fields) {
			nodeAt(t, schema, "properties", field)
			if slices.Contains(required, any(field)) != addition.required {
				t.Fatalf("%s.%s must have required=%t", addition.schema, field, addition.required)
			}
		}
	}
}

// Prompt and steer requests and queued input payloads accept optional browser annotations.
func addBrowserAnnotationFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	for _, change := range []struct {
		component string
		signature []string
	}{
		{"SendPromptRequest", []string{"attachments", "messages", "message_id", "idempotency_key"}},
		{"SteerPromptRequest", []string{"attachments", "text", "expected_turn_id", "message_id", "idempotency_key"}},
		{"SessionInputPayload", []string{"queue_generation", "enqueued_at", "delivery", "session_id"}},
	} {
		source := nodeAt(t, components, change.component, "properties")
		field := nodeAt(t, source, "browser_annotations")
		if field["type"] != "array" ||
			nodeAt(t, field, "items")["$ref"] != "#/components/schemas/PromptBrowserAnnotation" {
			t.Fatalf("%s.browser_annotations must be an array of PromptBrowserAnnotation", change.component)
		}
		if addSchemaPropertiesBySignature(
			baseline,
			change.signature,
			0,
			[]string{"browser_annotations"},
			source,
			components,
		) == 0 {
			t.Fatalf("no historical match for browser annotations on %s", change.component)
		}
	}
}

// Unified tool calls add optional canonical identity, outcome, visibility, and presentation fields to UIMessagePart.
func addUnifiedToolCallFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	source := nodeAt(t, components, "UIMessagePart", "properties")
	presentation := nodeAt(t, source, "toolPresentation")
	oneOf, _ := presentation["oneOf"].([]any)
	var ref string
	if len(oneOf) == 2 {
		if first, ok := oneOf[0].(map[string]any); ok {
			ref, _ = first["$ref"].(string)
		}
	}
	if ref != "#/components/schemas/ToolPresentationPart" {
		t.Fatal("UIMessagePart.toolPresentation must reference ToolPresentationPart")
	}
	fields := []string{
		"details",
		"canonicalToolId",
		"mcpServer",
		"mcpTool",
		"toolCategory",
		"toolIdentityStrength",
		"toolKind",
		"toolOutcome",
		"toolPresentation",
		"toolTarget",
		"toolVisibility",
	}
	if addSchemaPropertiesBySignature(
		baseline,
		[]string{"toolCallId", "toolName", "parentToolCallId", "preliminary"},
		0,
		fields,
		source,
		components,
	) == 0 {
		t.Fatal("no historical match for unified tool call fields on UIMessagePart")
	}
}

func addSessionLabelFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	for _, c := range []struct {
		component         string
		signature, fields []string
	}{
		{"SessionPayload", []string{"id", "agent_name", "attachable", "runtime", "state"}, []string{
			"label_root_id", "session_labels", "label_revision", "label_sort_key", "label_last_activity_at",
		}},
		{"SessionCatalogResponse", []string{"sessions", "page", "ancestors"}, []string{"label_buckets", "label_catalog_revision"}},
		{"SessionCatalogPagePayload", []string{"has_more", "next_cursor", "working", "needs_you"}, []string{"unit"}},
		{"SessionCatalogFacetsResponse", []string{"by_profile", "by_workspace", "facets"}, []string{"label_buckets", "label_catalog_revision"}},
		{"ProfileRemovalSummary", []string{"palette_pins", "palette_usage"}, []string{"session_label_groups", "session_labels", "session_label_assignments"}},
	} {
		source := components[c.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(baseline, c.signature, 0, c.fields, source, components) == 0 {
			t.Fatalf("missing historical %s schema for session labels", c.component)
		}
	}
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions"} {
		op := baseline["paths"].(map[string]any)[path].(map[string]any)["get"].(map[string]any)
		for _, v := range op["parameters"].([]any) {
			p := v.(map[string]any)
			if p["name"] == "sort" {
				s := p["schema"].(map[string]any)
				s["enum"] = append(s["enum"].([]any), "label")
			}
		}
	}
}

func addSessionQuestionnaireFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	metadata := []string{"mode", "questions", "description", "recommended", "choice_descriptions"}
	for _, change := range []struct {
		component string
		signature []string
		fields    []string
	}{
		{"PendingInteractionPayload", []string{"interaction_id", "provider_request_id", "kind"}, append(slices.Clone(metadata), "choices_only")},
		{"ClarificationPendingPayload", []string{"asked_at", "question", "request_id"}, metadata},
		{"ClarificationAnswerRequest", []string{"choice_index", "text"}, []string{"cancel", "answers"}},
		{"ClarifyAnswer", []string{"choice", "text", "fallback"}, []string{
			"answers", "canceled", "outcome", "interaction_id", "request_id", "resolved_answer",
		}},
	} {
		source := components[change.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(baseline, change.signature, 0, change.fields, source, components) == 0 {
			t.Fatalf("no historical match for additive fields on %s", change.component)
		}
	}
}

// addClarifyChoicesOnlyField approves the always-present flag that tells the operator
// whether a pending clarification accepts free text or only a listed choice.
func addClarifyChoicesOnlyField(t *testing.T, baseline map[string]any) {
	t.Helper()
	node := baseline
	for _, key := range []string{
		"paths", "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications", "get",
		"responses", "200", "content", "application/json", "schema", "properties", "clarifications", "items",
	} {
		next, ok := node[key].(map[string]any)
		if !ok {
			t.Fatalf("approved choices_only addition: missing object %q", key)
		}
		node = next
	}
	properties, ok := node["properties"].(map[string]any)
	if !ok {
		t.Fatal("approved choices_only addition: clarification item has no properties")
	}
	if _, exists := properties["choices_only"]; exists {
		t.Fatal("choices_only already exists in the historical clarification baseline")
	}
	properties["choices_only"] = map[string]any{"type": "boolean"}
	properties["multiple"] = map[string]any{"type": "boolean"}
	properties["truncated_choices"] = map[string]any{"type": "integer"}
	required, _ := node["required"].([]any)
	required = append(required, "choices_only", "multiple", "truncated_choices")
	slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	node["required"] = required

	answerRequest := nodeAt(t,
		baseline,
		"paths", "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications/{request_id}/answer",
		"post", "requestBody", "content", "application/json", "schema",
	)
	answerProperties, ok := answerRequest["properties"].(map[string]any)
	if !ok {
		t.Fatal("approved choice_indices addition: answer request has no properties")
	}
	answerProperties["choice_indices"] = map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "integer"},
	}

	answerResponse := nodeAt(t,
		baseline,
		"paths", "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications/{request_id}/answer",
		"post", "responses", "200", "content", "application/json", "schema",
	)
	answerResponseProperties, ok := answerResponse["properties"].(map[string]any)
	if !ok {
		t.Fatal("approved choice_indices addition: answer response has no properties")
	}
	answerResponseProperties["choice_indices"] = map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "integer"},
	}
	answerRequired, _ := answerResponse["required"].([]any)
	answerRequired = append(answerRequired, "choice_indices")
	slices.SortFunc(answerRequired, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	answerResponse["required"] = answerRequired
}

// nodeAt walks nested object keys and fails the test when a key is missing.
func nodeAt(t *testing.T, root map[string]any, keys ...string) map[string]any {
	t.Helper()
	node := root
	for _, key := range keys {
		next, ok := node[key].(map[string]any)
		if !ok {
			t.Fatalf("approved schema addition: missing object %q", key)
		}
		node = next
	}
	return node
}

func addBoundarySteerDelivery(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addBoundarySteerDelivery(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addBoundarySteerDelivery(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			return count
		}
		delivery, ok := properties["steer_delivery"].(map[string]any)
		if ok && reflect.DeepEqual(delivery["enum"], []any{"injected", "pending_injection", "interrupt_fallback"}) {
			delivery["enum"] = []any{
				"injected",
				"pending_injection",
				"pending_boundary",
				"after_turn",
				"interrupt_fallback",
			}
			count++
		}
	}
	return count
}

func addAttentionNotificationSessionOrigin(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAttentionNotificationSessionOrigin(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAttentionNotificationSessionOrigin(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["source_id"] == nil || properties["request_kind"] == nil ||
			properties["terminal_id"] == nil {
			return count
		}
		// Optional fields; the required set stays unchanged.
		properties["session_type"] = map[string]any{"type": "string"}
		properties["instance_id"] = map[string]any{"type": "string"}
		count++
	}
	return count
}

func addAttentionSummaryFields(t *testing.T, baseline map[string]any) {
	t.Helper()
	properties := baseline
	for _, key := range []string{
		"paths", "/api/sessions/attention-summary", "get", "responses", "200", "content",
		"application/json", "schema", "properties",
	} {
		next, ok := properties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved attention summary addition: missing object %q", key)
		}
		properties = next
	}
	if _, exists := properties["working_profile_ids"]; exists {
		t.Fatal("working_profile_ids already exists in the historical summary baseline")
	}
	properties["working_profile_ids"] = map[string]any{
		"type": "array", "items": map[string]any{"type": "string"},
	}
	if _, exists := properties["terminal_approvals"]; exists {
		t.Fatal("terminal_approvals already exists in the historical summary baseline")
	}
	// Optional exact workspace/profile groups; existing fields and required sets remain unchanged.
	properties["terminal_approvals"] = map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"workspace_id": map[string]any{"type": "string"},
				"profile_id":   map[string]any{"type": "string"},
				"count":        map[string]any{"type": "integer"},
			},
			"required": []any{"count", "profile_id", "workspace_id"},
		},
	}
}

func addAttentionBellSchemas(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	const path = "/api/notifications/attention"
	operation := nodeAt(t, baseline, "paths", path, "get")
	parameters := operation["parameters"].([]any)
	want := map[string]any{
		"in": "query", "name": "bell_page",
		"schema": map[string]any{"type": "integer", "format": "int32"},
	}
	// The schema walk compares parameter schemas. Pin the name, location and optionality here.
	actual, ok := nodeAt(t, current, "paths", path, "get")["parameters"].([]any)
	if !ok || len(actual) != len(parameters)+1 {
		t.Fatalf("attention GET has %d parameters, want %d with bell_page", len(actual), len(parameters)+1)
	}
	page := maps.Clone(actual[len(parameters)].(map[string]any))
	delete(page, "description")
	if page["required"] == false {
		delete(page, "required")
	}
	if !reflect.DeepEqual(page, want) {
		t.Fatalf("attention page parameter = %#v, want %#v", page, want)
	}
	operation["parameters"] = append(parameters, want)

	schema := nodeAt(t, operation, "responses", "200", "content", "application/json", "schema")
	properties := nodeAt(t, schema, "properties", "items", "items", "properties")
	if _, exists := properties["unread_failures"]; exists {
		t.Fatal("historical attention items already contain unread_failures")
	}
	properties["unread_failures"] = map[string]any{"type": "integer"}
}

func addOTelStatusSchema(t *testing.T, baseline map[string]any) {
	t.Helper()
	properties := baseline
	for _, key := range []string{
		"paths", "/api/status", "get", "responses", "200", "content", "application/json", "schema", "properties",
	} {
		next, ok := properties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved status otel addition: missing object %q", key)
		}
		properties = next
	}
	if _, exists := properties["otel"]; exists {
		t.Fatal("otel already exists in the historical status baseline")
	}
	signal := func() map[string]any {
		return map[string]any{
			"type": "object",
			"properties": map[string]any{
				"enabled":          map[string]any{"type": "boolean"},
				"last_export_at":   map[string]any{"type": "string", "format": "date-time"},
				"last_error_class": map[string]any{"type": "string"},
				"failed_exports":   map[string]any{"type": "integer", "format": "int64"},
			},
			"required": []any{"enabled", "failed_exports"},
		}
	}
	// Optional and absent from older daemons; existing fields and the required set remain unchanged.
	properties["otel"] = map[string]any{
		"type":     "object",
		"nullable": true,
		"properties": map[string]any{
			"state":                map[string]any{"type": "string"},
			"protocol":             map[string]any{"type": "string"},
			"endpoint_host":        map[string]any{"type": "string"},
			"sample_ratio":         map[string]any{"type": "number", "format": "double"},
			"forward_to_providers": map[string]any{"type": "boolean"},
			"traces":               signal(),
			"metrics":              signal(),
			"dropped_spans":        map[string]any{"type": "integer", "format": "int64"},
		},
		"required": []any{"dropped_spans", "forward_to_providers", "metrics", "sample_ratio", "state", "traces"},
	}
}

func readSchemaBaseline(t *testing.T) map[string]any {
	t.Helper()
	baseline := readSchemaBaselineFile(t, "testdata/openapi-pre-components.json.gz")
	// Window-manager ADR-004 freezes the replacement contract before the scheduled removals.
	v6 := readSchemaBaselineFile(t, "testdata/window-manager-v6.json.gz")
	paths := baseline["paths"].(map[string]any)
	maps.Copy(paths, v6["paths"].(map[string]any))
	schemas := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	for name := range schemas {
		if strings.HasPrefix(name, "WindowManager") {
			delete(schemas, name)
		}
	}
	maps.Copy(schemas, v6["components"].(map[string]any)["schemas"].(map[string]any))
	return baseline
}

func readSchemaBaselineFile(t *testing.T, path string) map[string]any {
	t.Helper()
	compressed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read schema baseline: %v", err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("open schema baseline: %v", err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read compressed schema baseline: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close schema baseline: %v", err)
	}
	var baseline map[string]any
	if err := json.Unmarshal(data, &baseline); err != nil {
		t.Fatalf("decode schema baseline: %v", err)
	}
	return baseline
}

func compareDocumentSchemas(
	t *testing.T,
	oldValue, newValue any,
	pointer string,
	oldComponents, newComponents map[string]any,
) {
	t.Helper()
	switch old := oldValue.(type) {
	case map[string]any:
		next, ok := newValue.(map[string]any)
		if !ok {
			t.Fatalf("%s: missing document node", pointer)
		}
		for key, value := range old {
			if key == "schema" {
				compareSchemaContract(
					t,
					value,
					next[key],
					pointer+"/schema",
					oldComponents,
					newComponents,
					make(map[string]bool),
				)
			} else if key != "example" && key != "examples" {
				compareDocumentSchemas(
					t,
					value,
					next[key],
					pointer+"/"+schemaPointerEscape(key),
					oldComponents,
					newComponents,
				)
			}
		}
	case []any:
		next, ok := newValue.([]any)
		if !ok || len(next) != len(old) {
			t.Fatalf("%s: document sequence differs", pointer)
		}
		for i, value := range old {
			compareDocumentSchemas(t, value, next[i], pointer, oldComponents, newComponents)
		}
	}
}

func compareSchemaContract(
	t *testing.T,
	oldValue, newValue any,
	pointer string,
	oldComponents, newComponents map[string]any,
	active map[string]bool,
) {
	t.Helper()
	old, oldRef := normalizeSchemaNode(oldValue, oldComponents)
	next, newRef := normalizeSchemaNode(newValue, newComponents)
	if oldRef != "" && newRef != "" {
		key := oldRef + "|" + newRef
		if active[key] {
			return
		}
		active[key] = true
		defer delete(active, key)
	}
	switch expected := old.(type) {
	case map[string]any:
		actual, ok := next.(map[string]any)
		if !ok {
			t.Fatalf("%s: expected schema object, got %T", pointer, next)
		}
		if len(actual) != len(expected) {
			t.Fatalf("%s: schema keys differ: old=%v new=%v", pointer, schemaMapKeys(expected), schemaMapKeys(actual))
		}
		for key, value := range expected {
			compareSchemaContract(
				t,
				value,
				actual[key],
				pointer+"/"+schemaPointerEscape(key),
				oldComponents,
				newComponents,
				active,
			)
		}
	case []any:
		actual, ok := next.([]any)
		if !ok || len(actual) != len(expected) {
			t.Fatalf("%s: schema sequence differs", pointer)
		}
		for i, value := range expected {
			compareSchemaContract(t, value, actual[i], pointer, oldComponents, newComponents, active)
		}
	default:
		if !reflect.DeepEqual(old, next) {
			t.Fatalf("%s: schema value changed from %v to %v", pointer, old, next)
		}
	}
}

func normalizeSchemaNode(value any, components map[string]any) (any, string) {
	object, ok := value.(map[string]any)
	if !ok {
		return value, ""
	}
	reference, _ := object["$ref"].(string)
	if reference != "" {
		object = components[strings.TrimPrefix(reference, "#/components/schemas/")].(map[string]any)
	}
	normalized := make(map[string]any, len(object))
	maps.Copy(normalized, object)
	if alternatives, ok := normalized["oneOf"].([]any); ok && len(alternatives) == 2 {
		if null, ok := alternatives[1].(map[string]any); ok && reflect.DeepEqual(null["enum"], []any{nil}) {
			target, ref := normalizeSchemaNode(alternatives[0], components)
			normalized = target.(map[string]any)
			normalized["nullable"] = true
			if reference == "" {
				reference = ref
			}
		}
	}
	if types, ok := normalized["type"].([]any); ok && reflect.DeepEqual(types, []any{"array", "string"}) {
		delete(normalized, "type")
		delete(normalized, "items")
		normalized["oneOf"] = []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}
	}
	if maximum, ok := normalized["maximum"].(float64); ok && maximum == float64(^uint64(0)) {
		delete(normalized, "maximum")
		normalized["format"] = "uint64"
	}
	return normalized, reference
}

func schemaMapKeys(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestSchemaComponentNameCollisions(t *testing.T) {
	t.Parallel()
	t.Run("Should prefix colliding type names with their package names", func(t *testing.T) {
		t.Parallel()
		fixture := struct {
			Session sessionfixture.State `json:"session"`
			Task    taskfixture.State    `json:"task"`
		}{}
		names, err := componentNamesForTypes(reflect.TypeOf(fixture))
		if err != nil {
			t.Fatalf("component names: %v", err)
		}
		schemas := openapi3.Schemas{}
		root, err := schemaRefForValueWithNames(fixture, schemas, names)
		if err != nil {
			t.Fatalf("schema: %v", err)
		}
		for property, name := range map[string]string{"session": "SessionState", "task": "TaskState"} {
			if schemas[name] == nil || root.Value.Properties[property].Ref != "#/components/schemas/"+name {
				t.Errorf("%s did not reference %s", property, name)
			}
		}
	})
	t.Run("Should reject a remaining collision after package prefixing", func(t *testing.T) {
		t.Parallel()
		_, err := componentNamesForTypes(
			reflect.TypeFor[sessionfixture.State](),
			reflect.TypeFor[collisionfixture.State](),
		)
		if err == nil || !strings.Contains(err.Error(), "SessionState") {
			t.Fatalf("collision error = %v", err)
		}
	})
}

func TestSchemaComponentReleasedNames(t *testing.T) {
	t.Parallel()
	t.Run("Should keep released names on their types when a case type has the same name", func(t *testing.T) {
		t.Parallel()
		names, err := operationComponentNames()
		if err != nil {
			t.Fatalf("component names: %v", err)
		}
		owners := map[string]string{}
		for typeOf, name := range names {
			owners[name] = typeOf.PkgPath() + "." + typeOf.Name()
		}
		const internal = "github.com/compozy/compozy/internal/"
		for name, casesName := range map[string]string{
			"AgentRef": "CaseAgentRef", "Change": "CaseChange", "Event": "CaseEvent", "Graph": "CaseGraph",
		} {
			if owner := owners[name]; owner == "" || strings.HasPrefix(owner, internal+"cases.") {
				t.Errorf("%s belongs to %q, want its released type", name, owner)
			}
			if owner := owners[casesName]; owner != internal+"cases."+name {
				t.Errorf("%s belongs to %q", casesName, owner)
			}
		}
	})
}

func streamVariantSchema(t *testing.T, schema *openapi3.Schema, name string) *openapi3.Schema {
	t.Helper()
	for _, variant := range schema.AnyOf {
		if variant.Ref == "#/components/schemas/"+name {
			return variant.Value
		}
	}
	t.Fatalf("missing raw stream frame component %s", name)
	return nil
}

func addModelCatalogProfileSelector(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	item := paths["/api/model-catalog/models"].(map[string]any)
	operation := item["get"].(map[string]any)
	parameters := operation["parameters"].([]any)
	operation["parameters"] = append(parameters, map[string]any{
		"name": specProfileKey, "in": "query", "schema": map[string]any{"type": "string"},
	})
}

// #1193: every route that names one session documents its optional profile selector; reads also
// offer the all-profiles lens. Existing parameters keep their order and meaning.
func addSessionRouteProfileSelectors(t *testing.T, baseline map[string]any) {
	t.Helper()
	const prefix = "/api/workspaces/{workspace_id}/sessions/{session_id}"
	added := 0
	for path, item := range baseline["paths"].(map[string]any) {
		if path != "/api/sessions/{session_id}/owner" && path != prefix && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		for method, rawOperation := range item.(map[string]any) {
			operation, ok := rawOperation.(map[string]any)
			if !ok {
				continue
			}
			parameters, _ := operation["parameters"].([]any)
			if slices.ContainsFunc(parameters, func(parameter any) bool {
				return parameter.(map[string]any)["name"] == "profile"
			}) {
				continue
			}
			parameters = append(parameters, map[string]any{
				"in": "query", "name": "profile", "schema": map[string]any{"type": "string"},
			})
			if method == "get" {
				parameters = append(parameters, map[string]any{
					"in": "query", "name": "all_profiles", "schema": map[string]any{"type": "boolean"},
				})
			}
			operation["parameters"] = parameters
			added++
		}
	}
	if added == 0 {
		t.Fatal("approved session profile selectors: no historical session routes without a selector")
	}
}

// #1467: approved read controls and page metadata; existing row schemas stay unchanged.
func addNativeReadPagingSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	parameter := func(name, kind string) map[string]any {
		return map[string]any{"in": "query", "name": name, "schema": map[string]any{"type": kind}}
	}
	for _, path := range []string{"/api/automation/jobs/{id}/runs", "/api/automation/triggers/{id}/runs"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		index := slices.IndexFunc(parameters, func(value any) bool { return value.(map[string]any)["name"] == "limit" })
		if index < 0 {
			t.Fatalf("approved history cursor: no limit parameter at %s", path)
		}
		operation["parameters"] = slices.Insert(parameters, index, any(parameter("cursor", "string")))
	}
	directSession := paths["/api/sessions/{session_id}"].(map[string]any)["get"].(map[string]any)
	params := directSession["parameters"].([]any)
	profileIndex := slices.IndexFunc(params, func(v any) bool { return v.(map[string]any)["name"] == "profile" })
	if profileIndex < 0 {
		t.Fatal("session metadata read: historical profile selector missing")
	}
	directSession["parameters"] = slices.Insert(params, profileIndex, any(parameter("skip_mcp_summary", "boolean")))
	worktrees := paths["/api/workspaces/{workspace_id}/worktrees"].(map[string]any)["get"].(map[string]any)
	worktrees["parameters"] = append(worktrees["parameters"].([]any), parameter("include_removed", "boolean"))
	workspace := paths["/api/workspaces/{id}"].(map[string]any)["get"].(map[string]any)
	// GH-2142 and GH-2192 add optional detail controls before the profile selectors.
	workspace["parameters"] = append(workspace["parameters"].([]any),
		parameter("registration_only", "boolean"),
		parameter("include_profile_providers", "boolean"),
		parameter("include_sessions", "boolean"),
		parameter("profile", "string"), parameter("all_profiles", "boolean"))
	workspace404 := workspace["responses"].(map[string]any)["404"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	profile404 := paths["/api/profiles/{name}"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["404"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	workspace404["schema"] = map[string]any{"oneOf": []any{workspace404["schema"], profile404["schema"]}}

	for _, endpoint := range []struct{ path, method string }{
		{"/api/tools", "get"}, {"/api/tools/search", "post"},
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/tools", "get"},
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/tools/search", "post"},
	} {
		operation := paths[endpoint.path].(map[string]any)[endpoint.method].(map[string]any)
		response := operation["responses"].(map[string]any)["200"].(map[string]any)
		body := response["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		properties := body["properties"].(map[string]any)
		for _, field := range []string{"offset", "count", "total", "next_offset"} {
			properties[field] = map[string]any{"type": "integer"}
		}
		properties["has_more"] = map[string]any{"type": "boolean"}
		body["required"] = []any{"count", "has_more", "tools", "total"}
		if endpoint.method == "post" {
			request := operation["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
			request["properties"].(map[string]any)["offset"] = map[string]any{"type": "integer"}
		}
	}
}

func applyApprovedAdditiveSchemaChanges(t *testing.T, baseline map[string]any) {
	t.Helper()
	// Project hooks can report their approval state. The required fields stay unchanged.
	hookProperties := nodeAt(t, baseline, "paths", "/api/hooks/catalog", "get", "responses", "200",
		"content", "application/json", "schema", "properties", "hooks", "items", "properties")
	hookProperties["approval_state"] = map[string]any{"type": "string"}

	// Queue confirmation precedes the profile selector added by addSessionRouteProfileSelectors.
	const queuePath = "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue"
	clearQueue := baseline["paths"].(map[string]any)[queuePath].(map[string]any)["delete"].(map[string]any)
	clearQueue["parameters"] = append(clearQueue["parameters"].([]any), map[string]any{
		"in": "query", "name": "expected_queued_ids", "schema": map[string]any{"type": "string"},
	})
	addNavigationOriginSchema(t, baseline)
	if addComponentPromptOriginSchema(baseline) == 0 {
		t.Fatal("approved component origin variant: no historical prompt origin schemas found")
	}
	addRuntimeRestartSchemas(baseline)
	addKeepAwakeSchemas(t, baseline)
	artifactRead := baseline["paths"].(map[string]any)["/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}"].(map[string]any)["get"].(map[string]any)
	parameters := artifactRead["parameters"].([]any)
	artifactRead["parameters"] = append(parameters, map[string]any{
		"in": "query", "name": "profile", "schema": map[string]any{"type": "string"},
	})
	// #1195: terminal detail, catalog stream and downloads document the owner-labeled aggregate.
	addAllProfilesReadParameter(baseline, []string{
		terminalPath + "/{id}", terminalPath + "/stream",
		terminalPath + "/recordings/{id}", terminalPath + "/artifacts/{id}",
	})
	// #1076: optional Later state on session payloads; existing fields and required sets stay unchanged.
	if addSessionLaterSchemas(baseline) == 0 {
		t.Fatal("approved Later addition: no historical session schemas found")
	}
	if addPromptDispositionValue(baseline, "later") == 0 {
		t.Fatal("approved Later disposition: no historical prompt dispositions found")
	}
	addSessionCatalogLaterParameter(t, baseline)
	// #1076: optional Later total on catalog facets; existing fields and required sets stay unchanged.
	if addSessionCatalogFacetsLater(baseline) == 0 {
		t.Fatal("approved facets Later total: no historical session catalog facets schemas found")
	}
	// #1827: optional pinned_at on session payloads, the pinned catalog filter and the pinned sort.
	if addSessionPinSchemas(baseline) == 0 {
		t.Fatal("approved pin addition: no historical session schemas found")
	}
	addSessionCatalogPinnedParameter(t, baseline)
	// #1859: the session reorder request gains the optional pinned flag that orders Pinned.
	addSessionReorderPinnedProperty(t, baseline)
	for _, code := range []tools.ErrorCode{
		tools.ErrorCodeSessionInLater,
		tools.ErrorCodeSubagentLaterFollowsParent,
		tools.ErrorCodeSessionLaterStopFailed,
	} {
		if addToolErrorCode(baseline, string(code)) == 0 {
			t.Fatal("approved Later tool errors: no historical tool error enums found")
		}
	}
	// #1202: optional attention_dismissible flag on session payloads and the mark-seen refusal code.
	if addSessionAttentionDismissibleSchema(baseline) == 0 {
		t.Fatal("approved attention_dismissible addition: no historical session schemas found")
	}
	if addToolErrorCode(baseline, string(tools.ErrorCodeAttentionRequiresAction)) == 0 {
		t.Fatal("approved mark-seen tool error: no historical tool error enums found")
	}
	// A tool scope that names an unknown agent has its own code; existing codes stay unchanged.
	if addToolErrorCode(baseline, string(tools.ErrorCodeAgentNotFound)) == 0 {
		t.Fatal("approved unknown agent tool error: no historical tool error enums found")
	}
	// #1149: additive Goal wait status and attention reasons; no existing value is removed.
	if addGoalWaitSchemas(baseline) == 0 {
		t.Fatal("approved Goal wait additions: no historical Goal enums found")
	}
	// #1015: optional Goal control/telemetry state and an additive Stop command.
	if addGoalControlSchemas(baseline) == 0 {
		t.Fatal("approved Goal control additions: no historical Goal schemas found")
	}
	// Workspace options and provider summaries expose the same optional live apply timing.
	if addProviderRuntimeLiveApplySchemas(baseline) == 0 {
		t.Fatal("approved runtime_live_apply addition: no historical provider schemas found")
	}
	// #1167: optional machine-only desktop block on general settings; omitted keeps the current value.
	if addSettingsGeneralDesktop(baseline) == 0 {
		t.Fatal("approved desktop settings addition: no historical general settings config schemas found")
	}
	// #1167: optional read-only session working_dir; existing fields and required sets stay unchanged.
	if addSessionWorkingDir(baseline) == 0 {
		t.Fatal("approved session working_dir addition: no historical session schemas found")
	}
	// #1154: optional wake count on queued input; existing fields and required sets stay unchanged.
	if addSessionInputCoalescedWakes(baseline) == 0 {
		t.Fatal("approved coalesced_wakes addition: no historical session input schemas found")
	}
	// #1078: optional worktree creation failure cause; existing fields stay unchanged.
	if addWorktreeCreateErrorSchemas(baseline) == 0 {
		t.Fatal("approved worktree create_error addition: no historical worktree schemas found")
	}
	// #1011: optional typed diagnostics; existing fields and required sets stay unchanged.
	addMissingWorkspaceDiagnosticsSchemas(t, baseline)

	// Workspace archive metadata, busy blockers, and normalized repository identity are additive.
	if addWorkspaceSchemaFields(baseline) == 0 {
		t.Fatal("no historical workspace/error schemas found")
	}
	for _, code := range []tools.ErrorCode{tools.ErrorCodeWorkspaceBusy, tools.ErrorCodeWorkspaceArchived, tools.ErrorCodeWorkspaceRootMissing} {
		if addToolErrorCode(baseline, string(code)) == 0 {
			t.Fatal("no historical tool error codes found")
		}
	}
	// #1008: optional browser registration partition; existing parameters retain their meaning.
	addTerminalClientPartitionHeader(t, baseline)
	addTerminalCatalogStreamCursor(t, baseline)
	// #992: optional execution-environment availability; existing fields remain unchanged.
	if addSessionWorktreeBindingSchemas(baseline) == 0 {
		t.Fatal("approved session binding addition: no historical session schemas found")
	}
	for _, code := range []tools.ErrorCode{tools.ErrorCodeSessionWorktreeConflict,
		tools.ErrorCodeWorktreeNotFound,
		tools.ErrorCodeWorktreeNotReady,
		tools.ErrorCodeWorktreeMissing,
		tools.ErrorCodeWorktreeOperationInProgress,
		tools.ErrorCodeWorktreeSessionActive,
	} {
		if addToolErrorCode(baseline, string(code)) == 0 {
			t.Fatal("approved session binding error: no historical tool error enums found")
		}
	}
	// #1026: worktree terminal refusals extend the terminal vocabulary without changing existing codes.
	for _, code := range []terminalpkg.ErrorCode{
		terminalpkg.ErrorCodeWorktreeNotFound,
		terminalpkg.ErrorCodeWorktreeNotReady,
		terminalpkg.ErrorCodeWorktreeMissing,
	} {
		if addTerminalErrorCode(baseline, string(code)) == 0 {
			t.Fatal("approved worktree terminal error: no historical terminal error enums found")
		}
	}
	if addTerminalCreateWorktree(baseline) == 0 {
		t.Fatal("approved worktree terminal create: no historical terminal create schemas found")
	}
	addTerminalExecWorktree(t, baseline)
	// #1072: optional inherited marker on MCP auth status; existing fields and required sets stay unchanged.
	if addMCPAuthStatusInherited(baseline) == 0 {
		t.Fatal("approved MCP auth inherited addition: no historical MCP auth status schemas found")
	}
	// #888: optional daemon host zone; existing config fields and required fields stay unchanged.
	automationProperties := baseline
	for _, key := range []string{
		"paths", "/api/settings/automation", "get", "responses", "200", "content", "application/json",
		"schema", "properties", "runtime", "properties",
	} {
		next, ok := automationProperties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved automation schema addition: missing object %q", key)
		}
		automationProperties = next
	}
	if _, exists := automationProperties["host_timezone"]; exists {
		t.Fatal("host_timezone already exists in the historical baseline")
	}
	automationProperties["host_timezone"] = map[string]any{"type": "string"}
	// #864: optional workspace-config error details; required fields stay unchanged.
	if addWorkspaceConfigErrorSchema(baseline) == 0 {
		t.Fatal("approved workspace config error additions: no historical error schemas found")
	}
	if addDeclaredEnvironmentSchemas(baseline) == 0 {
		t.Fatal("approved environment additions: no historical declaration owners found")
	}
	// Spawn orchestration: optional worktree, inheritance, toolset, and first-prompt fields on the
	// agent spawn request and payload, plus the spawn_budget_exhausted tool reason code.
	addSpawnOrchestrationSchemas(t, baseline)
	// #908: tool error code for a failed stop-first archive; existing codes stay unchanged.
	if addToolErrorCode(baseline, string(tools.ErrorCodeSessionArchiveStopFailed)) == 0 {
		t.Fatal("approved tool error code addition: no historical tool error code enums found")
	}
	// Session-scoped tools report a missing caller session as session_required; existing reasons stay unchanged.
	if added := addToolReasonCode(baseline, string(tools.ReasonSessionRequired)); added == 0 {
		t.Fatal("approved tool reason addition: no historical tool reason enums found")
	}
	// #832: last_known has the existing optional RuntimeSelectionPayload contract.
	// #914: requested has the existing optional PromptRuntimeSelectionPayload contract.
	// provider-proxy: provider_route reports the optional direct/proxy session routing indicator.
	if addSessionRuntimeReadSchemas(baseline) == 0 {
		t.Fatal("approved session runtime addition: no historical runtime schemas found")
	}
	// #1046: agent limits report the caller's own spawn allowance; existing fields stay unchanged.
	if addAgentSpawnAllowanceLimits(baseline) == 0 {
		t.Fatal("approved agent limits addition: no historical limits schemas found")
	}
	// #804: optional additive field; no required/type/removal change.
	// The pre-components fixture inlines SettingsUpdateRuntimePayload in the GET response.
	properties := baseline
	for _, key := range []string{
		"paths", "/api/settings/update", "get", "responses", "200", "content", "application/json",
		"schema", "properties", "runtime", "properties",
	} {
		next, ok := properties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved update schema addition: missing object %q", key)
		}
		properties = next
	}
	if _, exists := properties["checked_at"]; exists {
		t.Fatal("approved update schema addition: checked_at already exists in the historical baseline")
	}
	properties["checked_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
	// #2686: the app track reports the desktop's optional Linux package type; additive only.
	appProperties := baseline
	for _, key := range []string{
		"paths", "/api/settings/update", "get", "responses", "200", "content", "application/json",
		"schema", "properties", "app", "properties",
	} {
		next, ok := appProperties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved app package type addition: missing object %q", key)
		}
		appProperties = next
	}
	if _, exists := appProperties["package_type"]; exists {
		t.Fatal("approved app package type addition: package_type already exists in the historical baseline")
	}
	appProperties["package_type"] = map[string]any{"type": "string"}

	// #788: optional additive field; no required/type/removal change.
	paths := baseline["paths"].(map[string]any)
	prefix := "/api/workspaces/{workspace_id}/sessions/{session_id}"
	// #920: optional own-turn work aggregate; existing usage fields remain unchanged.
	usageProperties := paths
	for _, key := range []string{
		prefix + "/usage", "get", "responses", "200", "content", "application/json",
		"schema", "properties", "usage", "properties",
	} {
		next, ok := usageProperties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved work-time addition: missing object %q", key)
		}
		usageProperties = next
	}
	if _, exists := usageProperties["work_time"]; exists {
		t.Fatal("approved work-time addition: work_time already exists in the historical baseline")
	}
	usageProperties["work_time"] = map[string]any{"oneOf": []any{
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"active_duration_ms":     map[string]any{"type": "integer", "format": "int64"},
				"turn_count":             map[string]any{"type": "integer", "format": "int64"},
				"last_completed_turn_id": map[string]any{"type": "string"},
			},
			"required": []any{"active_duration_ms", "turn_count"},
		},
		map[string]any{"enum": []any{nil}, "nullable": true},
	}}
	prompt := paths[prefix+"/prompt"].(map[string]any)["post"].(map[string]any)
	steer := paths[prefix+"/steer"].(map[string]any)["post"].(map[string]any)
	promptBody := prompt["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	steerBody := steer["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	promptProperties := promptBody["schema"].(map[string]any)["properties"].(map[string]any)
	steerProperties := steerBody["schema"].(map[string]any)["properties"].(map[string]any)
	steerProperties["attachments"] = promptProperties["attachments"]

	// #814: optional additive session-runtime defaults; no required/type/removal change.
	persona := paths["/api/settings/persona"].(map[string]any)
	personaConfigs := []map[string]any{
		persona["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any),
		persona["patch"].(map[string]any)["requestBody"].(map[string]any),
		persona["patch"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any),
	}
	for _, body := range personaConfigs {
		schema := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		config, ok := schema["properties"].(map[string]any)["config"].(map[string]any)
		if !ok {
			continue
		}
		configProperties := config["properties"].(map[string]any)
		for _, field := range []string{"model", "reasoning_effort"} {
			if _, exists := configProperties[field]; exists {
				t.Fatalf("approved persona schema addition: %s already exists in the historical baseline", field)
			}
			configProperties[field] = map[string]any{"type": "string"}
		}
	}

	// Session monitors: optional additive `monitor_summary` on session payloads; no
	// required/type/removal change.
	addSessionMonitorSummary(t, baseline)
	addSessionProcessSummary(t, baseline)
	// #1100: the summary gains an optional count of process trees; per-process counts stay.
	schemas := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	summary := schemas["SessionProcessSummaryPayload"].(map[string]any)["properties"].(map[string]any)
	summary["trees"] = map[string]any{"type": "integer"}
	addSessionProcessPolicyParameters(t, baseline)
	addSessionsKanbanSchemas(t, baseline)
	// #1075: the board gains a Waiting column; existing columns and counts keep their meaning.
	if addSessionBoardWaitingColumn(baseline) == 0 {
		t.Fatal("approved Waiting column: no historical board column schemas found")
	}

	// Composer mentions: optional additive `mentions` on queued-input payloads; no
	// required/type/removal change.
	addQueuedInputMentions(t, baseline)

	addShellSettingsSchemaFields(t, baseline)

	// #993: optional additive delegated-child liveness on subagent rows; no
	// required/type/removal change.
	if addSubagentChildActivity(baseline) == 0 {
		t.Fatal("approved subagent child activity addition: no historical subagent row schemas found")
	}
	// Optional additive provider usage on subagent rows; no required/type/removal change.
	if addSubagentUsage(baseline) == 0 {
		t.Fatal("approved subagent usage addition: no historical subagent row schemas found")
	}
	// Optional additive task labels on subagent rows; no required/type/removal change.
	if addSubagentLabelsSchema(baseline) == 0 {
		t.Fatal("approved subagent labels addition: no historical subagent row schemas found")
	}
	// Optional additive count of the delegations that Mark seen can clear; no required/type/removal change.
	if addSubagentSummaryUnseen(baseline) == 0 {
		t.Fatal("approved subagent summary unseen addition: no historical subagent summaries found")
	}
	addSubagentLifecycleSchemaFields(t, baseline)

	// #993: optional urgency order on one parent's subagent list; the default
	// order and existing parameters keep their meaning.
	subagentList := paths["/api/workspaces/{workspace_id}/sessions/{session_id}/subagents"].(map[string]any)["get"].(map[string]any)
	subagentList["parameters"] = append(subagentList["parameters"].([]any), map[string]any{
		"in": "query", "name": "order", "schema": map[string]any{"type": "string", "enum": []any{"newest", "urgency"}},
	})

	// #813: optional opt-in query parameters on worktree cleanup, inserted before
	// the trailing profile selector; existing parameters keep their meaning.
	boolQuery := func(name string) map[string]any {
		return map[string]any{"in": "query", "name": name, "schema": map[string]any{"type": "boolean"}}
	}
	worktreePath := "/api/workspaces/{workspace_id}/worktrees/{worktree_id}"
	for _, change := range []struct {
		path, method string
		added        []any
	}{
		{worktreePath, "delete", []any{boolQuery("delete_branch")}},
		{worktreePath + "/dismiss", "post", []any{boolQuery("delete_branch"), boolQuery("force")}},
		// #908: optional stop-first opt-in on session archive.
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/archive", "post", []any{boolQuery("stop")}},
		// #1130: optional child-session opt-in on session archive and delete.
		{"/api/workspaces/{workspace_id}/sessions/{session_id}/archive", "post", []any{boolQuery("with_children")}},
		{"/api/workspaces/{workspace_id}/sessions/{session_id}", "delete", []any{boolQuery("with_children")}},
	} {
		operation := paths[change.path].(map[string]any)[change.method].(map[string]any)
		parameters := operation["parameters"].([]any)
		last := len(parameters) - 1
		if parameters[last].(map[string]any)["name"] != "profile" {
			t.Fatalf(
				"approved worktree cleanup addition: %s %s no longer ends with profile",
				change.method, change.path,
			)
		}
		operation["parameters"] = append(
			append(append([]any{}, parameters[:last]...), change.added...),
			parameters[last],
		)
	}

	// #953: optional human-readable reason on worktree removal refusals; the
	// code and risk inventory keep their meaning.
	refusalProperties := paths[worktreePath].(map[string]any)
	for _, key := range []string{
		"delete", "responses", "409", "content", "application/json", "schema", "properties",
	} {
		refusalProperties = refusalProperties[key].(map[string]any)
	}
	if _, exists := refusalProperties["error"]; exists {
		t.Fatal("approved removal refusal addition: error already exists in the historical baseline")
	}
	refusalProperties["error"] = map[string]any{"type": "string"}
	riskSchema := refusalProperties["risk"].(map[string]any)
	riskSchema["properties"].(map[string]any)["leftover_files"] = map[string]any{"type": "integer"}
	if required, ok := riskSchema["required"].([]any); ok {
		required = append(required, "leftover_files")
		slices.SortFunc(required, func(left, right any) int {
			return strings.Compare(left.(string), right.(string))
		})
		riskSchema["required"] = required
	}

	// All projects (AP BR-12): optional breadth parameters inserted right after the
	// existing workspace selector; existing parameters keep their meaning.
	workspaceIDs := map[string]any{
		"in": "query", "name": "workspace_ids",
		"schema": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}
	for _, change := range []struct {
		path, method string
		added        []any
	}{
		{"/api/notifications/attention", "get", []any{boolQuery("all_workspaces")}},
		{"/api/notifications/attention/acknowledge", "post", []any{boolQuery("all_workspaces")}},
		{"/api/observe/tasks/inbox", "get", []any{boolQuery("all_workspaces"), workspaceIDs}},
	} {
		operation := paths[change.path].(map[string]any)[change.method].(map[string]any)
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "workspace"
		})
		if at < 0 {
			t.Fatalf("approved All projects addition: %s %s has no workspace parameter", change.method, change.path)
		}
		operation["parameters"] = slices.Concat(parameters[:at+1], change.added, parameters[at+1:])
	}
	// All projects: the owning workspace of each Home attention item (empty for User rows).
	attentionItem := paths["/api/observe/overview"].(map[string]any)
	for _, key := range []string{
		"get", "responses", "200", "content", "application/json", "schema", "properties", "overview",
		"properties", "attention", "properties", "items", "items",
	} {
		attentionItem = attentionItem[key].(map[string]any)
	}
	attentionItem["properties"].(map[string]any)["workspace_id"] = map[string]any{"type": "string"}
	attentionItem["required"] = append(attentionItem["required"].([]any), "workspace_id")
	interactions := baseline["paths"].(map[string]any)["/api/workspaces/{workspace_id}/sessions/{session_id}/interactions"].(map[string]any)["get"].(map[string]any)
	interactions["parameters"] = slices.Insert(
		interactions["parameters"].([]any),
		2,
		any(
			map[string]any{
				"name":        "descendants",
				"in":          "query",
				"description": "Include descendant sessions in the same workspace and profile",
				"schema":      map[string]any{"type": "boolean"},
			},
		),
	)
	// #1196: attached palette clients belong to one profile, so the client list takes the
	// optional profile selector and aggregate; the workspace parameter keeps its meaning.
	paletteClients := paths["/api/cmd-palette/clients"].(map[string]any)["get"].(map[string]any)
	paletteClients["parameters"] = append(paletteClients["parameters"].([]any),
		map[string]any{
			"description": "Read one profile's rows by name", "in": "query", "name": "profile",
			"schema": map[string]any{"type": "string"},
		},
		map[string]any{
			"description": "Read the owner-labeled all-profiles aggregate", "in": "query", "name": "all_profiles",
			"schema": map[string]any{"type": "boolean"},
		},
	)
	for _, method := range []string{"get", "patch"} {
		operation := paths["/api/settings/window-manager"].(map[string]any)[method].(map[string]any)
		operation["parameters"] = append(
			operation["parameters"].([]any),
			map[string]any{
				"name":        "client_id",
				"in":          "query",
				"description": "Select the shell attachment for shortcut statuses",
				"schema":      map[string]any{"type": "string"},
			},
			map[string]any{
				"name":        "client_profile",
				"in":          "query",
				"description": "Select the shell profile without changing settings scope",
				"schema":      map[string]any{"type": "string"},
			},
		)
	}
	for path, item := range paths {
		if !strings.HasSuffix(path, "/heartbeat") {
			continue
		}
		put, ok := item.(map[string]any)["put"].(map[string]any)
		if !ok {
			continue
		}
		body := put["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		body["properties"].(map[string]any)["approve_authority_sha256"] = map[string]any{"type": "string"}
	}
	addAlwaysOnAdditiveSchemas(baseline)
	// #1826: optional additive `insert_edge` on window.open; existing fields stay unchanged.
	if addWindowOpenInsertEdge(baseline) == 0 {
		t.Fatal("approved insert_edge addition: no historical window spec schemas found")
	}
}

// Only full status can report an active sleep assertion. Both settings directions accept the optional mode.
// The historical required sets remain unchanged. Spell out the exact wire types independently of the generator.
func addKeepAwakeSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	daemon := nodeAt(t, baseline, "paths", "/api/status", "get", "responses", "200", "content",
		"application/json", "schema", "properties", "daemon", "properties")
	daemon["keep_awake_active"] = map[string]any{"type": "boolean", "nullable": true}
	general := nodeAt(t, baseline, "paths", "/api/settings/general")
	for _, body := range []map[string]any{
		nodeAt(t, general, "get", "responses", "200"),
		nodeAt(t, general, "patch", "requestBody"),
	} {
		properties := nodeAt(t, body, "content", "application/json", "schema", "properties",
			"config", "properties", "daemon", "properties")
		properties["keep_awake"] = map[string]any{"type": "string"}
	}
}

// Daemon status, update status, and update apply expose optional restart fields while a replacement is pending.
func addRuntimeRestartSchemas(baseline map[string]any) {
	paths := baseline["paths"].(map[string]any)
	status := paths["/api/status"].(map[string]any)["get"].(map[string]any)
	update := paths["/api/settings/update"].(map[string]any)["get"].(map[string]any)
	apply := paths["/api/settings/update/apply"].(map[string]any)["post"].(map[string]any)
	for _, key := range []string{"responses", "200", "content", "application/json", "schema", "properties"} {
		status = status[key].(map[string]any)
		update = update[key].(map[string]any)
		apply = apply[key].(map[string]any)
	}
	daemon := status["daemon"].(map[string]any)["properties"].(map[string]any)
	for _, properties := range []map[string]any{daemon, update} {
		properties["runtime_restart"] = map[string]any{
			"type": "object", "nullable": true, "required": []any{"replacement_available"},
			"properties": map[string]any{
				"installed_version":     map[string]any{"type": "string"},
				"replacement_available": map[string]any{"type": "boolean"},
			},
		}
	}
	apply["restart_operation_id"] = map[string]any{"type": "string"}
}

func addWindowOpenInsertEdge(value any) int {
	added := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			added += addWindowOpenInsertEdge(child)
		}
	case map[string]any:
		for _, child := range node {
			added += addWindowOpenInsertEdge(child)
		}
		props, ok := node["properties"].(map[string]any)
		if ok && props["insert_tiled"] != nil && props["stack_target_window_id"] != nil {
			props["insert_edge"] = map[string]any{
				"type": "string",
				"enum": []any{"left", "right", "top", "bottom"},
			}
			added++
		}
	}
	return added
}

// Match historical generic error fields, including payloads that embed them.
func addWorkspaceConfigErrorSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addWorkspaceConfigErrorSchema(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addWorkspaceConfigErrorSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["code"] == nil || properties["current_turn_id"] == nil ||
			properties["details"] == nil || properties["diagnostic"] == nil || properties["error"] == nil {
			return count
		}
		properties["config_path"] = map[string]any{"type": "string"}
		properties["unknown_keys"] = map[string]any{
			"type": "array", "items": map[string]any{"type": "string"},
		}
		count++
	}
	return count
}

// The historical baseline inlines SessionRuntimePayload at every response site.
// Preserve its complete existing shape and add only the explicitly approved field.
func addDeclaredEnvironmentSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addDeclaredEnvironmentSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addDeclaredEnvironmentSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			return count
		}
		runtime := properties["sources"] != nil && properties["provider"] != nil && properties["acp_options"] != nil
		declarations := properties["command"] != nil && properties["provider"] != nil &&
			properties["acp_options"] != nil
		if runtime || declarations || properties["credential_slots"] != nil {
			properties["session_env"] = map[string]any{
				"type": "object",
				"additionalProperties": map[string]any{
					"type":     "object",
					"required": []any{"ref", "required"},
					"properties": map[string]any{
						"ref":      map[string]any{"type": "string"},
						"required": map[string]any{"type": "boolean"},
					},
				},
			}
			count++
		}
		providerDetail := properties["auth_status"] != nil && properties["runtime_strategy"] != nil &&
			properties["display_name"] != nil
		if runtime || providerDetail || properties["command_available"] != nil && properties["credentials"] != nil {
			properties["session_env_status"] = map[string]any{
				"type": "array", "items": map[string]any{
					"type": "object", "required": []any{"name", "present", "required", "secret_ref", "target_env"},
					"properties": map[string]any{
						"name": map[string]any{"type": "string"}, "target_env": map[string]any{"type": "string"},
						"secret_ref": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"},
						"source": map[string]any{"type": "string"}, "required": map[string]any{"type": "boolean"},
						"present": map[string]any{"type": "boolean"},
					},
				},
			}
			count++
		}
	}
	return count
}

func addSpawnOrchestrationSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	stringSchema := func() map[string]any { return map[string]any{"type": "string"} }
	added := map[string]map[string]any{
		"SpawnNewWorktreeRequest": {
			"type": "object",
			"properties": map[string]any{
				"name": stringSchema(), "base_ref": stringSchema(), "branch": stringSchema(),
			},
		},
		"SpawnWorktreePayload": {
			"type": "object",
			"properties": map[string]any{
				"id": stringSchema(), "name": stringSchema(), "branch": stringSchema(), "path": stringSchema(),
				"base_sha": stringSchema(), "created": map[string]any{"type": "boolean"},
			},
			"required": []any{"branch", "created", "id", "name", "path"},
		},
		// The request's permission lists become optional so inherit_permissions can omit them.
		"SpawnPermissionRequestPayload": {
			"type": "object",
			"properties": map[string]any{
				"tools":           map[string]any{"type": "array", "items": stringSchema()},
				"skills":          map[string]any{"type": "array", "items": stringSchema()},
				"mcp_servers":     map[string]any{"type": "array", "items": stringSchema()},
				"workspace_paths": map[string]any{"type": "array", "items": stringSchema()},
			},
		},
		"SpawnPromptPayload": {
			"type": "object",
			"properties": map[string]any{
				"message_id": stringSchema(), "status": stringSchema(),
				"reply_watch_id": stringSchema(), "reply_watch_state": stringSchema(), "error": stringSchema(),
			},
			"required": []any{"message_id", "status"},
		},
	}
	for name, schema := range added {
		if _, exists := components[name]; exists {
			t.Fatalf("approved spawn orchestration addition: %s already exists in the historical baseline", name)
		}
		components[name] = schema
	}
	nullableRef := func(name string) map[string]any {
		return map[string]any{"oneOf": []any{
			map[string]any{"$ref": "#/components/schemas/" + name},
			map[string]any{"enum": []any{nil}, "nullable": true},
		}}
	}
	requests, payloads, enums := 0, 0, 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for key, child := range node {
				if values, ok := child.([]any); ok && slices.Contains(values, any(string(tools.ReasonConflictedID))) {
					node[key] = insertReasonCode(values, string(tools.ReasonSpawnBudgetExhausted))
					enums++
					continue
				}
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["ttl_seconds"] != nil && properties["spawn_role"] != nil && properties["agent_name"] != nil {
				properties["inherit_permissions"] = map[string]any{"type": "boolean"}
				properties["toolsets"] = map[string]any{"type": "array", "items": stringSchema()}
				properties["worktree"] = stringSchema()
				properties["new_worktree"] = nullableRef("SpawnNewWorktreeRequest")
				properties["prompt"] = stringSchema()
				properties["permissions"] = map[string]any{"$ref": "#/components/schemas/SpawnPermissionRequestPayload"}
				requests++
			}
			if properties["lineage"] != nil && properties["permissions"] != nil && properties["session"] != nil &&
				len(properties) == 3 {
				properties["worktree"] = nullableRef("SpawnWorktreePayload")
				properties["prompt"] = nullableRef("SpawnPromptPayload")
				payloads++
			}
		}
	}
	walk(baseline)
	if requests == 0 || payloads == 0 || enums == 0 {
		t.Fatalf("approved spawn orchestration additions: requests=%d payloads=%d enums=%d", requests, payloads, enums)
	}
}

// insertReasonCode adds code where the generator places it: sorted enums keep their order.
func insertReasonCode(values []any, code string) []any {
	codes := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return append(slices.Clone(values), code)
		}
		codes = append(codes, text)
	}
	if !slices.IsSorted(codes) {
		return append(slices.Clone(values), code)
	}
	index, _ := slices.BinarySearch(codes, code)
	return slices.Insert(slices.Clone(values), index, any(code))
}

// addToolErrorCode inserts code into every tool error code enum, identified by
// the compaction_unsupported member only tool error codes carry.
func addToolErrorCode(value any, code string) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addToolErrorCode(child, code)
		}
	case map[string]any:
		for key, child := range node {
			if values, ok := child.([]any); ok &&
				slices.Contains(values, any(string(tools.ErrorCodeCompactionUnsupported))) {
				node[key] = insertReasonCode(values, code)
				count++
				continue
			}
			count += addToolErrorCode(child, code)
		}
	}
	return count
}

// addToolReasonCode inserts code into every tools.ReasonCode enum, identified by
// the session_denied member only tool reason enums carry.
func addToolReasonCode(value any, code string) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addToolReasonCode(child, code)
		}
	case map[string]any:
		for key, child := range node {
			if values, ok := child.([]any); ok &&
				slices.Contains(values, any(string(tools.ReasonSessionDenied))) {
				node[key] = insertReasonCode(values, code)
				count++
				continue
			}
			count += addToolReasonCode(child, code)
		}
	}
	return count
}

// addSessionBoardWaitingColumn inserts `waiting` after `working` in every board column enum and
// adds the required `waiting` count to every per-column count object (facets and child rollups).
func addSessionBoardWaitingColumn(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionBoardWaitingColumn(child)
		}
	case map[string]any:
		for key, child := range node {
			values, ok := child.([]any)
			if ok && key == "enum" && slices.Contains(values, any("in_review")) &&
				slices.Contains(values, any("needs_you")) && !slices.Contains(values, any("waiting")) {
				index := slices.Index(values, any("working")) + 1
				node[key] = slices.Insert(slices.Clone(values), index, any("waiting"))
				count++
				continue
			}
			count += addSessionBoardWaitingColumn(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["in_review"] != nil && properties["working"] != nil && properties["waiting"] == nil {
			properties["waiting"] = maps.Clone(properties["working"].(map[string]any))
			if required, ok := node["required"].([]any); ok {
				next := append(slices.Clone(required), "waiting")
				slices.SortFunc(next, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
				node["required"] = next
			}
			count++
		}
	}
	return count
}

// addTerminalErrorCode inserts code into every enum carrying the terminal
// vocabulary, identified by its journal_unavailable member.
func addTerminalErrorCode(value any, code string) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addTerminalErrorCode(child, code)
		}
	case map[string]any:
		for key, child := range node {
			if values, ok := child.([]any); ok &&
				slices.Contains(values, any(string(terminalpkg.ErrorCodeJournalUnavailable))) {
				if !slices.Contains(values, any(code)) {
					node[key] = insertReasonCode(values, code)
				}
				count++
				continue
			}
			count += addTerminalErrorCode(child, code)
		}
	}
	return count
}

func addTerminalActivityClose(t *testing.T, baseline, currentComponents map[string]any) {
	t.Helper()
	// The activity read postdates the baseline. Pin its additive display field separately.
	activity := nodeAt(t, currentComponents, "TerminalActivityPayload")
	required, _ := activity["required"].([]any)
	if nodeAt(t, activity, "properties", "command")["type"] != "string" || slices.Contains(required, any("command")) {
		t.Fatal("terminal activity command must be an optional string")
	}
	if addTerminalErrorCode(baseline, string(terminalpkg.ErrorCodeActivityChanged)) == 0 {
		t.Fatal("approved terminal activity conflict: no historical terminal error enums found")
	}
	closeOp := nodeAt(t, baseline, "paths", terminalPath+"/{id}", "delete")
	// The existing 409 response covers activity conflicts. Only the optional body field is new.
	nodeAt(t, closeOp, "responses", "409")
	properties := nodeAt(t, closeOp, "requestBody", "content", "application/json", "schema", "properties")
	if _, exists := properties["if_idle_revision"]; exists {
		t.Fatal("terminal close already has if_idle_revision in historical baseline")
	}
	properties["if_idle_revision"] = map[string]any{"type": "string"}
}

func addTerminalExecWorktree(t *testing.T, baseline map[string]any) {
	t.Helper()
	properties := baseline
	for _, key := range []string{
		"paths", terminalPath + "/exec", "post", "requestBody", "content", "application/json", "schema", "properties",
	} {
		next, ok := properties[key].(map[string]any)
		if !ok {
			t.Fatalf("approved terminal exec worktree addition: missing object %q", key)
		}
		properties = next
	}
	if _, exists := properties["worktree"]; exists {
		t.Fatal("approved terminal exec worktree addition: property already exists in historical baseline")
	}
	properties["worktree"] = map[string]any{"type": "string"}
}

// addTerminalCreateWorktree adds the optional worktree reference to every
// terminal create body, identified by its client_id and shell fields.
func addTerminalCreateWorktree(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addTerminalCreateWorktree(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addTerminalCreateWorktree(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["client_id"] != nil && properties["shell"] != nil && properties["command"] == nil {
			properties["worktree"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

func addAgentSpawnAllowanceLimits(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAgentSpawnAllowanceLimits(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAgentSpawnAllowanceLimits(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["max_spawn_depth"] == nil || properties["max_active_task_leases"] == nil {
			return count
		}
		properties["can_spawn_children"] = map[string]any{"type": "boolean"}
		properties["governed_spawn_depth"] = map[string]any{"type": "integer"}
		properties["max_active_per_workspace"] = map[string]any{"type": "integer"}
		properties["spawn_blocked_reason"] = map[string]any{"type": "string"}
		if required, ok := node["required"].([]any); ok {
			required = append(required, "can_spawn_children", "governed_spawn_depth")
			slices.SortFunc(required, func(left, right any) int {
				return strings.Compare(left.(string), right.(string))
			})
			node["required"] = required
		}
		count++
	}
	return count
}

func addSessionRuntimeReadSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionRuntimeReadSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionRuntimeReadSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["acp_session_id"] == nil || properties["selection_revision"] == nil {
			return count
		}
		if effective, exists := properties["effective"]; exists {
			properties["last_known"] = effective
			count++
		}
		if selected, exists := properties["selected"]; exists {
			properties["requested"] = selected
		}
		properties["provider_route"] = map[string]any{"type": "string"}
	}
	return count
}

// Sessions Kanban DX: add only the declared response fields and query filters.
// Keep historical properties and required fields so the comparator still detects drift.
func addSessionsKanbanSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	var additions map[string]any
	if err := json.Unmarshal([]byte(`{
		"SessionPullRequestChecksPayload": {
			"type":"object", "required":["failed","failed_names","passed","pending","state"],
			"properties": {
				"state":{"type":"string","enum":["passing","failing","pending","none","unknown"]},
				"passed":{"type":"integer"},"failed":{"type":"integer"},"pending":{"type":"integer"},
				"failed_names":{"type":"array","items":{"type":"string"}}
			}
		},
		"SessionPullRequestPayload": {
			"type":"object",
			"required":["checks","draft","head_sha","mergeable","number","provider","ready_to_merge","review_decision","state","url"],
			"properties": {
				"provider":{"type":"string"},"number":{"type":"integer"},"url":{"type":"string"},
				"state":{"type":"string","enum":["open","closed","merged"]},
				"draft":{"type":"boolean","nullable":true},"head_sha":{"type":"string"},
				"checks":{"$ref":"#/components/schemas/SessionPullRequestChecksPayload"},
				"review_decision":{"type":"string","enum":["approved","changes_requested","review_required","none","unknown"]},
				"mergeable":{"type":"string","enum":["mergeable","conflicting","unknown"]},
				"ready_to_merge":{"type":"boolean"}
			}
		},
		"SessionPullRequestLookupPayload": {
			"type":"object", "required":["cause","observed_at","stale","state"],
			"properties": {
				"state":{"type":"string","enum":["ok","pending","error","incomplete"]},
				"cause":{"type":"string","enum":[
					"rate_limited","access_denied","sso_required","repository_not_found","credential_expired",
					"unsupported_remote","credential_absent","","provider_disabled","provider_failed",
					"pr_identity_changed","repository_changed"
				]},
				"observed_at":{"type":"string","format":"date-time","nullable":true},
				"stale":{"type":"boolean"},
				"retry_after":{"type":"string","format":"date-time","nullable":true}
			}
		},
		"SessionBoardCountsPayload": {
			"type":"object", "required":["done","in_review","needs_you","working"],
			"properties": {
				"done":{"type":"integer"},"in_review":{"type":"integer"},
				"needs_you":{"type":"integer"},"working":{"type":"integer"}
			}
		},
		"SessionChildrenPayload": {
			"type":"object", "required":["done","in_review","needs_you","total","working"],
			"properties": {
				"done":{"type":"integer"},"in_review":{"type":"integer"},"needs_you":{"type":"integer"},
				"total":{"type":"integer"},"working":{"type":"integer"}
			}
		}
	}`), &additions); err != nil {
		t.Fatalf("decode approved Sessions Kanban schemas: %v", err)
	}
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	for name, schema := range additions {
		if components[name] != nil {
			t.Fatalf("approved Sessions Kanban schema %s already exists", name)
		}
		components[name] = schema
	}
	ref := func(name string) map[string]any {
		return map[string]any{"$ref": "#/components/schemas/" + name}
	}
	nullable := func(name string) map[string]any {
		return map[string]any{"oneOf": []any{ref(name), map[string]any{"enum": []any{nil}, "nullable": true}}}
	}
	enum := func(values ...string) map[string]any {
		items := make([]any, len(values))
		for i, value := range values {
			items[i] = value
		}
		return map[string]any{"type": "string", "enum": items}
	}
	badgeValues := enum(
		"running", "idle", "unhealthy", "hung", "waiting-for-auth", "waiting-for-input",
		"done", "stopped", "failed", "unknown", "needs-attention", "waiting",
	)["enum"]
	counts := make(map[string]int)
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["badge"] != nil && properties["attachable"] != nil {
				// The response now documents all existing badges plus the new waiting value.
				properties["badge"].(map[string]any)["enum"] = badgeValues
			}

			if properties["session_id"] != nil && properties["class"] != nil && properties["from"] != nil &&
				properties["to"] != nil {
				properties["from"].(map[string]any)["enum"] = badgeValues
				properties["to"].(map[string]any)["enum"] = badgeValues
			}

			switch {
			case properties["subagent_summary"] != nil && properties["badge"] != nil:
				properties["branch"] = map[string]any{"type": "string"}
				properties["parent_title"] = map[string]any{"type": "string"}
				properties["waiting_on"] = enum("sessions", "monitor")
				properties["board_column"] = enum("needs_you", "working", "in_review", "done")
				properties["children"] = nullable("SessionChildrenPayload")
				properties["pull_request"] = nullable("SessionPullRequestPayload")
				properties["pull_request_lookup"] = nullable("SessionPullRequestLookupPayload")

				node["required"] = append(
					node["required"].([]any),
					"board_column",
					"pull_request",
					"pull_request_lookup",
				)
				slices.SortFunc(
					node["required"].([]any),
					func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
				)
				counts["session"]++
			case properties["terminal_approvals"] != nil && properties["finished"] != nil:
				properties["board"] = ref("SessionBoardCountsPayload")
				node["required"] = append(node["required"].([]any), "board")
				slices.SortFunc(
					node["required"].([]any),
					func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
				)
				counts["facets"]++
			case properties["kind"] != nil && properties["ref"] != nil &&
				(properties["since"] != nil || properties["state"] != nil):
				kind := properties["kind"].(map[string]any)
				values, ok := kind["enum"].([]any)
				if ok && slices.Contains(values, any("awaiting_reply")) {
					kind["enum"] = append(values, "active_monitor")
					counts["work signal"]++
				}
			}
		}
	}
	walk(baseline)
	for _, name := range []string{"session", "facets", "work signal"} {
		if counts[name] == 0 {
			t.Fatalf("approved Sessions Kanban addition: no historical %s schemas", name)
		}
	}
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/sessions/facets", "/api/workspaces/{workspace_id}/sessions"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		var updated []any
		for _, parameter := range parameters {
			updated = append(updated, parameter)
			switch parameter.(map[string]any)["name"] {
			case "subagents":
				updated = append(
					updated,
					map[string]any{"in": "query", "name": "children", "schema": enum("include", "exclude")},
				)
			case "attention":
				if path != "/api/sessions/facets" {
					updated = append(
						updated,
						map[string]any{"in": "query", "name": "board_column", "schema": map[string]any{
							"type": "array", "items": map[string]any{"type": "string"},
						}},
					)
				}
			}
		}
		operation["parameters"] = updated
	}
	addSessionsKanbanRoutes(t, paths, nullable)
}

func addSessionsKanbanRoutes(t *testing.T, paths map[string]any, nullable func(string) map[string]any) {
	t.Helper()
	prefix := "/api/workspaces/{workspace_id}"
	plan := paths[prefix+"/worktrees/{worktree_id}/exit"].(map[string]any)["get"].(map[string]any)
	paths[prefix+"/worktrees/{worktree_id}/exit/prepare"] = map[string]any{"post": map[string]any{
		"parameters": plan["parameters"].([]any)[:2], "responses": plan["responses"],
	}}
	sessionRead := paths[prefix+"/sessions/{session_id}"].(map[string]any)["get"].(map[string]any)
	errorResponse := sessionRead["responses"].(map[string]any)["404"]
	errorSchema := errorResponse.(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	refreshError := maps.Clone(errorSchema)
	properties := maps.Clone(errorSchema["properties"].(map[string]any))
	properties["message"] = map[string]any{"type": "string"}
	properties["cause"] = map[string]any{"type": "string"}
	refreshError["properties"] = properties
	refreshError["required"] = append(slices.Clone(errorSchema["required"].([]any)), "message")
	slices.SortFunc(
		refreshError["required"].([]any),
		func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
	)
	response := func(schema any) map[string]any {
		return map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": schema}}}
	}
	paths["/api/sessions/{session_id}/pull-request/refresh"] = map[string]any{"post": map[string]any{
		"parameters": []any{
			map[string]any{
				"in":       "path",
				"name":     "session_id",
				"required": true,
				"schema":   map[string]any{"type": "string"},
			},
			map[string]any{"in": "query", "name": "profile", "schema": map[string]any{"type": "string"}},
		},
		"responses": map[string]any{
			"200": response(map[string]any{
				"type": "object", "required": []any{"branch", "pull_request", "pull_request_lookup", "session_id"},
				"properties": map[string]any{
					"session_id": map[string]any{"type": "string"}, "branch": map[string]any{"type": "string"},
					"pull_request":        nullable("SessionPullRequestPayload"),
					"pull_request_lookup": nullable("SessionPullRequestLookupPayload"),
				},
			}),
			"404": errorResponse, "409": response(refreshError), "502": response(refreshError),
		},
	}}
}

// addSessionMonitorSummary adds the approved nullable `monitor_summary` to every
// historical session payload schema (identified by subagent_summary + badge).
func addSessionMonitorSummary(t *testing.T, baseline map[string]any) {
	t.Helper()
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	if _, exists := components["SessionMonitorSummaryPayload"]; exists {
		t.Fatal("approved session monitor addition: summary schema already exists in the historical baseline")
	}
	components["SessionMonitorSummaryPayload"] = map[string]any{
		"type":       "object",
		"properties": map[string]any{"active": map[string]any{"type": "integer"}},
		"required":   []any{"active"},
	}
	var walk func(any) int
	walk = func(value any) int {
		count := 0
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				count += walk(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				count += walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok || properties["subagent_summary"] == nil || properties["badge"] == nil {
				return count
			}
			properties["monitor_summary"] = map[string]any{"oneOf": []any{
				map[string]any{"$ref": "#/components/schemas/SessionMonitorSummaryPayload"},
				map[string]any{"enum": []any{nil}, "nullable": true},
			}}
			count++
		}
		return count
	}
	if walk(baseline) == 0 {
		t.Fatal("approved session monitor addition: no historical session payload schemas found")
	}
}

func addSessionProcessSummary(t *testing.T, baseline map[string]any) {
	t.Helper()
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	if _, exists := components["SessionProcessSummaryPayload"]; exists {
		t.Fatal("approved session process addition: summary schema already exists in the historical baseline")
	}
	components["SessionProcessSummaryPayload"] = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"supported":  map[string]any{"type": "boolean"},
			"background": map[string]any{"type": "integer"},
			"terminals":  map[string]any{"type": "integer"},
			"total":      map[string]any{"type": "integer"},
			"ports":      map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
		},
		"required": []any{"background", "ports", "supported", "terminals", "total"},
	}
	var walk func(any) int
	walk = func(value any) int {
		count := 0
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				count += walk(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				count += walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok || properties["subagent_summary"] == nil || properties["badge"] == nil {
				return count
			}
			properties["process_summary"] = map[string]any{"oneOf": []any{
				map[string]any{"$ref": "#/components/schemas/SessionProcessSummaryPayload"},
				map[string]any{"enum": []any{nil}, "nullable": true},
			}}
			count++
		}
		return count
	}
	if walk(baseline) == 0 {
		t.Fatal("approved session process addition: no historical session payload schemas found")
	}
}

// addQueuedInputMentions adds the approved `mentions` array to every historical
// queued-input payload schema (identified by skill_invocations + queue_generation).
func addQueuedInputMentions(t *testing.T, baseline map[string]any) {
	t.Helper()
	mentionKind := map[string]any{"type": "string", "enum": []any{"file", "folder", "session"}}
	item := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind":   mentionKind,
			"token":  map[string]any{"type": "string"},
			"target": map[string]any{"type": "string"},
			"label":  map[string]any{"type": "string"},
			"start":  map[string]any{"type": "integer"},
			"end":    map[string]any{"type": "integer"},
		},
		"required": []any{"end", "kind", "label", "start", "target", "token"},
	}
	added := 0
	var walk func(node any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if properties, ok := value["properties"].(map[string]any); ok {
				_, skills := properties["skill_invocations"]
				_, generation := properties["queue_generation"]
				if _, exists := properties["mentions"]; skills && generation && !exists {
					properties["mentions"] = map[string]any{"type": "array", "items": item}
					added++
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(baseline)
	if added == 0 {
		t.Fatal("approved mentions addition: no queued-input payload schema found in the historical baseline")
	}
}

// correctProviderSettingsCommandAuthorship records the read-payload addition the baseline predates.
func correctProviderSettingsCommandAuthorship(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	addInherited := func(settings any) {
		properties := settings.(map[string]any)["properties"].(map[string]any)
		if _, ok := properties["command_inherited"]; !ok {
			properties["command_inherited"] = map[string]any{"type": "boolean"}
		}
	}
	listItems := paths["/api/settings/providers"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)["providers"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	addInherited(listItems["settings"])
	addInherited(listItems["fallback"].(map[string]any)["properties"].(map[string]any)["settings"])
	provider := paths["/api/settings/providers/{name}"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)["provider"].(map[string]any)["properties"].(map[string]any)
	addInherited(provider["settings"])
	addInherited(provider["fallback"].(map[string]any)["properties"].(map[string]any)["settings"])
}

// addSubagentRemovedStreamEvent records the parent stream's deleted-subagent event, which
// follows subagent_updated so a client can drop a row it can no longer read.
func addSubagentRemovedStreamEvent(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	newSchemas := current["components"].(map[string]any)["schemas"].(map[string]any)
	event, ok := newSchemas["SubagentRemovedEvent"].(map[string]any)
	if !ok {
		t.Fatal("approved subagent_removed event: no current component schema")
	}
	oldSchemas := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	if _, exists := oldSchemas["SubagentRemovedEvent"]; exists {
		t.Fatal("approved subagent_removed event: component already in the historical baseline")
	}
	oldSchemas["SubagentRemovedEvent"] = event
	streamSchema := func(document map[string]any, path string) map[string]any {
		operation := document["paths"].(map[string]any)[path].(map[string]any)["get"].(map[string]any)
		return operation["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)[specContentTypeEventStream].(map[string]any)["schema"].(map[string]any)
	}
	for _, path := range []string{
		"/api/sessions/{session_id}/stream",
		"/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
	} {
		oldSchema, newSchema := streamSchema(baseline, path), streamSchema(current, path)
		oldVariants, newVariants := oldSchema["anyOf"].([]any), newSchema["anyOf"].([]any)
		if len(newVariants) != len(oldVariants)+1 {
			t.Fatalf("%s: stream variants = %d, want %d", path, len(newVariants), len(oldVariants)+1)
		}
		oldSchema["anyOf"] = slices.Insert(oldVariants, 2, newVariants[2])
	}
}

func correctLegacySessionStreamSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	// The old pseudo-envelope described fields that the SSE writer never puts on the wire.
	for _, path := range []string{"/api/sessions/{session_id}/stream", "/api/workspaces/{workspace_id}/sessions/{session_id}/stream"} {
		operation := baseline["paths"].(map[string]any)[path].(map[string]any)["get"].(map[string]any)
		responses := operation["responses"].(map[string]any)
		media := responses["200"].(map[string]any)["content"].(map[string]any)[specContentTypeEventStream].(map[string]any)
		properties := media["schema"].(map[string]any)["properties"].(map[string]any)
		var variants []any
		for _, field := range []string{"subagents_snapshot", "subagent_updated", "session_usage_changed", "consumer_degraded", "raw", "transcript_snapshot", "transcript_delta", "goal_snapshot_changed", "session_commands_changed"} {
			schema := properties[field].(map[string]any)
			delete(schema, "nullable")
			variants = append(variants, schema)
		}
		failure := responses["500"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
		media["schema"] = map[string]any{"anyOf": append(variants, failure)}
	}
}

func TestSessionStreamRawFrameContract(t *testing.T) {
	t.Parallel()
	t.Run("Should validate the raw transcript frame emitted by the session stream writer", func(t *testing.T) {
		t.Parallel()
		document := sharedSpecDocument(t)
		for _, path := range []string{"/api/sessions/{session_id}/stream", "/api/workspaces/{workspace_id}/sessions/{session_id}/stream"} {
			schema := responseSchema(
				t,
				operationFor(t, document, path, http.MethodGet),
				200,
				specContentTypeEventStream,
			)
			if len(schema.AnyOf) != 11 {
				t.Fatalf("%s frame alternatives = %d, want 11", path, len(schema.AnyOf))
			}
			snapshot := streamVariantSchema(t, schema, "TranscriptSnapshotPayload")
			frame := map[string]any{
				"session_id":   "session-1",
				"epoch":        float64(1),
				"generation":   float64(1),
				"entries":      []any{},
				"max_sequence": float64(0),
				"has_older":    false,
				"reset":        false,
			}
			if err := snapshot.VisitJSON(frame); err != nil {
				t.Fatalf("raw transcript snapshot invalid: %v", err)
			}
			if err := schema.VisitJSON(frame); err != nil {
				t.Fatalf("raw session stream frame invalid: %v", err)
			}
			if err := snapshot.VisitJSON(map[string]any{"transcript_snapshot": frame}); err == nil {
				t.Fatal("pseudo-envelope must not validate as a raw transcript snapshot")
			}
		}
	})
}

func resolvedTestSchema(schema *openapi3.Schema) *openapi3.Schema {
	if len(schema.OneOf) == 2 {
		nullable := schema.OneOf[1].Value
		if nullable != nil && len(nullable.Enum) == 1 && nullable.Enum[0] == nil && schema.OneOf[0].Value != nil {
			resolved := *schema.OneOf[0].Value
			resolved.Nullable = true
			return &resolved
		}
	}
	return schema
}

func schemaIncludesType(schema *openapi3.Schema, want string) bool {
	if schema.Type.Includes(want) {
		return true
	}
	for _, alternatives := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf} {
		for _, alternative := range alternatives {
			if alternative.Value != nil && schemaIncludesType(alternative.Value, want) {
				return true
			}
		}
	}
	return false
}

// Provider usage adds one section and apply target without removing existing values.
// addSettingsGeneralDesktop adds the optional nullable `desktop` object to every historical
// general settings config schema and registers its component.
func addSettingsGeneralDesktop(baseline map[string]any) int {
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	components["SettingsDesktopPayload"] = map[string]any{
		"type":     "object",
		"required": []any{"editor_command"},
		"properties": map[string]any{
			"editor_command": map[string]any{"type": "string"},
			"close_behavior": map[string]any{"type": "string"},
		},
	}
	var walk func(any) int
	walk = func(value any) int {
		count := 0
		switch node := value.(type) {
		case map[string]any:
			if properties, ok := node["properties"].(map[string]any); ok &&
				properties["terminal"] != nil && properties["redact"] != nil && properties["session_timeout"] != nil &&
				properties["desktop"] == nil {
				properties["desktop"] = map[string]any{"oneOf": []any{
					map[string]any{"$ref": "#/components/schemas/SettingsDesktopPayload"},
					map[string]any{"enum": []any{nil}, "nullable": true},
				}}
				count++
			}
			for _, child := range node {
				count += walk(child)
			}
		case []any:
			for _, child := range node {
				count += walk(child)
			}
		}
		return count
	}
	return walk(baseline)
}

func addProviderAndAlwaysOnSettingsSections(t *testing.T, baseline map[string]any) {
	t.Helper()
	changes := 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if values, ok := node["enum"].([]any); ok && len(values) >= 12 && values[0] == "general" &&
				values[8] == "shell" &&
				values[9] == "observability" {
				next := append([]any{}, values[:9]...)
				next = append(next, "provider-usage", "provider-adapters", "always-on")
				node["enum"] = append(next, values[9:]...)
				changes++
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(baseline)
	if changes == 0 {
		t.Fatal("The historical settings enum is missing.")
	}
}

// #984: add the optional `appearance` object to every historical shell config schema.
func addSubagentChildActivity(node any) int {
	switch value := node.(type) {
	case map[string]any:
		count := 0
		if properties, ok := value["properties"].(map[string]any); ok &&
			properties["subagent_id"] != nil && properties["work_state"] != nil {
			properties["child_activity"] = map[string]any{
				"type": "string",
				"enum": []any{"working", "idle", "stopped"},
			}
			count++
		}
		for _, child := range value {
			count += addSubagentChildActivity(child)
		}
		return count
	case []any:
		count := 0
		for _, child := range value {
			count += addSubagentChildActivity(child)
		}
		return count
	default:
		return 0
	}
}

func addSubagentUsage(node any) int {
	switch value := node.(type) {
	case map[string]any:
		count := 0
		if properties, ok := value["properties"].(map[string]any); ok &&
			properties["subagent_id"] != nil && properties["work_state"] != nil {
			properties["usage"] = map[string]any{
				"type":     "object",
				"nullable": true,
				"required": []any{"tool_uses", "total_tokens"},
				"properties": map[string]any{
					"total_tokens": map[string]any{"type": "integer", "format": "int64"},
					"tool_uses":    map[string]any{"type": "integer", "format": "int64"},
				},
			}
			count++
		}
		for _, child := range value {
			count += addSubagentUsage(child)
		}
		return count
	case []any:
		count := 0
		for _, child := range value {
			count += addSubagentUsage(child)
		}
		return count
	default:
		return 0
	}
}

func addSubagentSummaryUnseen(node any) int {
	count := 0
	switch value := node.(type) {
	case map[string]any:
		if properties, ok := value["properties"].(map[string]any); ok &&
			properties["most_urgent"] != nil && properties["attention"] != nil {
			properties["unseen"] = map[string]any{"type": "integer"}
			count++
		}
		for _, child := range value {
			count += addSubagentSummaryUnseen(child)
		}
	case []any:
		for _, child := range value {
			count += addSubagentSummaryUnseen(child)
		}
	}
	return count
}

func addSubagentLabelsSchema(node any) int {
	switch value := node.(type) {
	case map[string]any:
		count := 0
		if properties, ok := value["properties"].(map[string]any); ok &&
			properties["subagent_id"] != nil && properties["work_state"] != nil {
			properties["labels"] = map[string]any{
				"type":                 "object",
				"additionalProperties": map[string]any{"type": "string"},
			}
			count++
		}
		for _, child := range value {
			count += addSubagentLabelsSchema(child)
		}
		return count
	case []any:
		count := 0
		for _, child := range value {
			count += addSubagentLabelsSchema(child)
		}
		return count
	default:
		return 0
	}
}

func addSubagentLifecycleSchemaFields(t *testing.T, baseline map[string]any) {
	t.Helper()
	if addSubagentArchiveFields(baseline) == 0 {
		t.Fatal("approved subagent lifecycle fields: no historical row schemas found")
	}
	paths := baseline["paths"].(map[string]any)
	const rosterPath = "/api/workspaces/{workspace_id}/sessions/{session_id}/subagents"
	roster := paths[rosterPath].(map[string]any)["get"].(map[string]any)
	parameters := roster["parameters"].([]any)
	origin := slices.IndexFunc(parameters, func(value any) bool {
		return value.(map[string]any)["name"] == "origin"
	})
	if origin < 0 {
		t.Fatal("approved archive filter: no historical origin parameter")
	}
	roster["parameters"] = slices.Insert(parameters, origin+1, any(map[string]any{
		"in": "query", "name": "archived",
		"schema": map[string]any{"type": "string", "enum": []any{"exclude", "include", "only"}},
	}))
}

func addSubagentArchiveFields(node any) int {
	switch schema := node.(type) {
	case map[string]any:
		count := 0
		if properties, ok := schema["properties"].(map[string]any); ok &&
			properties["subagent_id"] != nil && properties["work_state"] != nil {
			properties["archived_at"] = map[string]any{
				"type": "string", "format": "date-time", "nullable": true,
			}
			properties["attention_dismissible"] = map[string]any{"type": "boolean"}
			properties["failure_seen"] = map[string]any{"type": "boolean"}
			properties["attention_acknowledgeable"] = map[string]any{"type": "boolean"}
			properties["attention_acknowledged"] = map[string]any{"type": "boolean"}
			// The renderer sorts required names. Preserve the order of all existing entries.
			schema["required"] = slices.Insert(schema["required"].([]any), 0, any("archived_at"))
			count++
		}
		for _, child := range schema {
			count += addSubagentArchiveFields(child)
		}
		return count
	case []any:
		count := 0
		for _, child := range schema {
			count += addSubagentArchiveFields(child)
		}
		return count
	default:
		return 0
	}
}

func addShellSettingsSchemaFields(t *testing.T, baseline map[string]any) {
	t.Helper()
	var appearance map[string]any
	if err := json.Unmarshal([]byte(`{"oneOf":[
		{"type":"object","additionalProperties":false,"properties":{
			"ui_font":{"type":"string","nullable":true,"maxLength":128},
			"mono_font":{"type":"string","nullable":true,"maxLength":128},
			"text_size":{"type":"string","nullable":true,"enum":["small","default","large","larger"]},
			"letter_spacing":{"type":"string","nullable":true,"enum":["tight","default","relaxed","wide"]}
		}},
		{"enum":[null],"nullable":true}
	]}`), &appearance); err != nil {
		t.Fatalf("approved shell appearance addition: %v", err)
	}
	shell := baseline["paths"].(map[string]any)["/api/settings/shell"].(map[string]any)
	bodies := []map[string]any{
		shell["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any),
		shell["patch"].(map[string]any)["requestBody"].(map[string]any),
		shell["patch"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any),
	}
	for _, body := range bodies {
		schema := body["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		config := schema["properties"].(map[string]any)["config"].(map[string]any)
		configProperties := config["properties"].(map[string]any)
		if _, exists := configProperties["appearance"]; exists {
			t.Fatal("approved shell appearance addition: appearance already exists in the historical baseline")
		}
		configProperties["appearance"] = appearance
		sessions := configProperties["sessions"].(map[string]any)
		sessionProperties := sessions["properties"].(map[string]any)
		if _, exists := sessionProperties["computers"]; exists {
			t.Fatal("approved computer layout addition: computers already exists in the historical baseline")
		}
		sessionProperties["computers"] = map[string]any{
			"type": "string", "nullable": true, "enum": []any{"together", "separate"},
		}
		// #2471: the session list's always-on placement.
		if _, exists := sessionProperties["always_on"]; exists {
			t.Fatal("approved always-on placement addition: always_on already exists in the historical baseline")
		}
		sessionProperties["always_on"] = map[string]any{
			"type": "string", "nullable": true, "enum": []any{"inline", "strip", "drawer"},
		}
	}
}

func addWorkspaceSchemaFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addWorkspaceSchemaFields(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addWorkspaceSchemaFields(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			return count
		}
		if properties["id"] != nil && properties["root_dir"] != nil && properties["created_at"] != nil {
			properties["archived_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
			properties["root_missing"] = map[string]any{"type": "boolean"}
			properties["repository_key"] = map[string]any{"type": "string"}
			count++
		}
		if properties["error"] != nil && properties["current_turn_id"] != nil && properties["diagnostic"] != nil {
			properties["blockers"] = map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []any{"id", "kind", "name"}, "properties": map[string]any{
					"id": map[string]any{
						"type": "string",
					},
					"kind": map[string]any{"type": "string"},
					"name": map[string]any{"type": "string"},
				},
			}}
			count++
		}
	}
	return count
}

// The additive field is optional. The historical required fields remain intact.
func addMCPAuthStatusInherited(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addMCPAuthStatusInherited(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addMCPAuthStatusInherited(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["token_present"] != nil && properties["refreshable"] != nil &&
			properties["server_name"] != nil && properties["owner"] != nil {
			properties["inherited"] = map[string]any{"type": "boolean"}
			count++
		}
	}
	return count
}

func addSessionWorktreeBindingSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionWorktreeBindingSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionWorktreeBindingSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["kind"] != nil && properties["session_id"] != nil && properties["profile_name"] != nil {
			properties["execution_location_changed"] = map[string]any{"type": "boolean"}
			properties["name_changed"] = map[string]any{"type": "boolean"}
			count++
		}
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["workspace_id"] == nil ||
			properties["id"] == nil {
			return count
		}
		properties["worktree_binding"] = map[string]any{"oneOf": []any{
			map[string]any{"type": "object", "required": []any{"available"}, "properties": map[string]any{
				"available": map[string]any{"type": "boolean"}, "unavailable_reason": map[string]any{"type": "string"},
			}},
			map[string]any{"enum": []any{nil}, "nullable": true},
		}}
		count++
	}
	return count
}

// addSessionWorkingDir adds the optional directory and missing worktree details to historical session payloads.
func addSessionWorkingDir(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionWorkingDir(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionWorkingDir(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["badge"] != nil && properties["attachable"] != nil && properties["workspace_id"] != nil &&
			properties["worktree_id"] != nil && properties["id"] != nil && properties["working_dir"] == nil {
			properties["working_dir"] = map[string]any{"type": "string"}
			// #2595: only session detail reports a confirmed missing worktree and its display name.
			properties["worktree_missing"] = map[string]any{"type": "boolean"}
			properties["worktree_name"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

func addProviderRuntimeLiveApplySchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addProviderRuntimeLiveApplySchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addProviderRuntimeLiveApplySchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["runtime_strategy"] == nil {
			return count
		}
		workspaceOption := properties["runtime_provider"] != nil && properties["home_policy"] != nil
		providerSummary := properties["display_name"] != nil && properties["auth_status"] != nil
		if workspaceOption || providerSummary {
			properties["runtime_live_apply"] = map[string]any{
				"enum": []any{"next_step", "next_turn"},
				"type": "string",
			}
			count++
		}
	}
	return count
}

func addSessionInputCoalescedWakes(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionInputCoalescedWakes(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionInputCoalescedWakes(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["queue_generation"] != nil && properties["enqueued_at"] != nil {
			properties["coalesced_wakes"] = map[string]any{"type": "integer"}
			count++
		}
	}
	return count
}

func addWorktreeCreateErrorSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addWorktreeCreateErrorSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addWorktreeCreateErrorSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["setup_error"] != nil && properties["pending_phase"] != nil {
			properties["create_error"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

// addSessionCatalogLaterParameter inserts the optional Later visibility filter
// right after the archive filter of each session catalog read.
func addSessionCatalogFacetsLater(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionCatalogFacetsLater(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionCatalogFacetsLater(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["by_profile"] != nil && properties["by_workspace"] != nil &&
			properties["facets"] != nil {
			properties["later"] = map[string]any{"type": "integer"}
			count++
		}
	}
	return count
}

// addAllProfilesReadParameter documents all_profiles after the scoped profile selector on GETs
// that already existed in the baseline; paths absent from the baseline stay untouched.
func addAllProfilesReadParameter(baseline map[string]any, paths []string) {
	items := baseline["paths"].(map[string]any)
	for _, path := range paths {
		item, ok := items[path].(map[string]any)
		if !ok {
			continue
		}
		operation, ok := item["get"].(map[string]any)
		if !ok {
			continue
		}
		parameters, _ := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == specProfileKey
		})
		if at < 0 {
			continue
		}
		parameters[at].(map[string]any)["description"] = "Read one profile's rows by name"
		operation["parameters"] = slices.Concat(parameters[:at+1], []any{map[string]any{
			"description": "Read the owner-labeled all-profiles aggregate",
			"in":          "query", "name": "all_profiles",
			"schema": map[string]any{"type": "boolean"},
		}}, parameters[at+1:])
	}
}

func addAgentInstanceProfileName(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAgentInstanceProfileName(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAgentInstanceProfileName(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["held_wakes"] != nil && properties["main_session_id"] != nil &&
			properties["profile_name"] == nil {
			properties["profile_name"] = map[string]any{"type": "string"}
			if required, ok := node["required"].([]any); ok {
				required = append(required, "profile_name")
				slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
				node["required"] = required
			}
			count++
		}
	}
	return count
}

func addSessionCatalogLaterParameter(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	later := map[string]any{
		"description": "Visibility of sessions parked in Later; excluded by default",
		"in":          "query", "name": "later",
		"schema": map[string]any{"enum": []any{"exclude", "only", "include"}, "type": "string"},
	}
	for _, path := range []string{"/api/sessions", "/api/sessions/facets", "/api/workspaces/{workspace_id}/sessions"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "archive"
		})
		if at < 0 {
			t.Fatalf("approved Later filter: %s has no archive parameter", path)
		}
		operation["parameters"] = slices.Concat(parameters[:at+1], []any{later}, parameters[at+1:])
	}
}

func addSessionPinSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionPinSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionPinSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["workspace_id"] == nil ||
			properties["id"] == nil {
			return count
		}
		properties["pinned_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
		count++
	}
	return count
}

// addSessionReorderPinnedProperty adds the optional pinned flag to the session reorder request.
func addSessionReorderPinnedProperty(t *testing.T, baseline map[string]any) {
	t.Helper()
	schema := baseline
	for _, key := range []string{
		"paths", "/api/workspaces/{workspace_id}/session-order/sessions", "put", "requestBody", "content",
		"application/json", "schema",
	} {
		next, ok := schema[key].(map[string]any)
		if !ok {
			t.Fatalf("approved reorder pinned flag: baseline has no %s", key)
		}
		schema = next
	}
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		schema = baseline["components"].(map[string]any)["schemas"].(map[string]any)[name].(map[string]any)
	}
	schema["properties"].(map[string]any)["pinned"] = map[string]any{"type": "boolean"}
}

// addSessionCatalogPinnedParameter inserts the pinned filter after the Later
// filter of each session catalog read and the pinned value into its sort.
func addSessionCatalogPinnedParameter(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	pinned := map[string]any{
		"description": "Visibility of pinned sessions; included by default",
		"in":          "query", "name": "pinned",
		"schema": map[string]any{"enum": []any{"exclude", "only", "include"}, "type": "string"},
	}
	for _, path := range []string{"/api/sessions", "/api/sessions/facets", "/api/workspaces/{workspace_id}/sessions"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "later"
		})
		if at < 0 {
			t.Fatalf("approved pinned filter: %s has no later parameter", path)
		}
		operation["parameters"] = slices.Concat(parameters[:at+1], []any{pinned}, parameters[at+1:])
		for _, parameter := range operation["parameters"].([]any) {
			parameter := parameter.(map[string]any)
			if parameter["name"] != "sort" {
				continue
			}
			parameter["description"] = "Stable session ordering; pinned (pin order, oldest first) requires pinned=only"
			schema := parameter["schema"].(map[string]any)
			schema["enum"] = append(schema["enum"].([]any), "pinned")
		}
	}
}

// addSessionCatalogInstanceThreads inserts the always-on thread mode after
// exclude_instance_main on each catalog read and adds its optional echo to the
// page and facets responses.
func addSessionCatalogInstanceThreads(t *testing.T, baseline map[string]any) {
	t.Helper()
	mode := func() map[string]any {
		return map[string]any{"type": "string", "enum": []any{"include", "exclude", "only"}}
	}
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions", "/api/sessions/facets"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "exclude_instance_main"
		})
		if at < 0 {
			t.Fatalf("approved instance_threads: %s has no exclude_instance_main parameter", path)
		}
		operation["parameters"] = slices.Insert(parameters, at+1, any(map[string]any{
			"in": "query", "name": "instance_threads", "schema": mode(),
		}))
		schema := operation
		for _, key := range []string{"responses", "200", "content", "application/json", "schema", "properties"} {
			next, ok := schema[key].(map[string]any)
			if !ok {
				t.Fatalf("approved instance_threads: %s response has no %s", path, key)
			}
			schema = next
		}
		schema["instance_threads"] = mode()
	}
}

func addSessionRestartFields(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	for name, id := range map[string]string{"SessionPayload": "id", "SessionStatusResponse": "session_id"} {
		source := components[name].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(baseline, []string{id, "agent_name", "attachable", "runtime", "state"}, 0,
			[]string{"restart"}, source, components) == 0 {
			t.Fatalf("no historical %s schema for the restart field", name)
		}
	}
}

func addSessionInstanceThreadMainField(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	source := components["SessionPayload"].(map[string]any)["properties"].(map[string]any)
	if addSchemaPropertiesBySignature(baseline, []string{"id", "agent_name", "attachable", "runtime", "state"}, 0,
		[]string{"instance_thread_main_session_id"}, source, components) == 0 {
		t.Fatal("approved instance_thread_main_session_id: no historical session schemas found")
	}
}

func addSideFirstMessageField(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	source := components["SessionDerivationPayload"].(map[string]any)["properties"].(map[string]any)
	if addSchemaPropertiesBySignature(baseline,
		[]string{"kind", "source_session_id", "seed", "first_prompt", "inherited_message_count"}, 0,
		[]string{"first_message"}, source, components) == 0 {
		t.Fatal("approved derivation first_message: no historical derivation schemas found")
	}
}

func addSessionCatalogListFacetParameters(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	oldPaths := baseline["paths"].(map[string]any)
	newPaths := current["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions", "/api/sessions/facets"} {
		oldOperation := oldPaths[path].(map[string]any)["get"].(map[string]any)
		newOperation := newPaths[path].(map[string]any)["get"].(map[string]any)
		expected := expectedSessionCatalogListFacetParameters(path)
		parameters := oldOperation["parameters"].([]any)
		for index, parameter := range newOperation["parameters"].([]any) {
			actual := parameter.(map[string]any)
			name := actual["name"].(string)
			if path == "/api/workspaces/{workspace_id}/sessions" && name == "workspace_match" {
				t.Fatalf("%s advertises the aggregate workspace_match parameter", path)
			}
			want, ok := expected[name]
			if !ok {
				continue
			}
			actual = maps.Clone(actual)
			delete(actual, "description")
			if actual["required"] == false {
				delete(actual, "required")
			}
			if !reflect.DeepEqual(actual, want) {
				t.Fatalf("%s parameter %s = %#v, want %#v", path, name, actual, want)
			}
			parameters = slices.Insert(parameters, index, any(want))
			delete(expected, name)
		}
		if len(expected) != 0 {
			t.Fatalf("%s is missing facet parameters: %v", path, slices.Sorted(maps.Keys(expected)))
		}
		oldOperation["parameters"] = parameters
	}
}

func expectedSessionCatalogListFacetParameters(path string) map[string]map[string]any {
	match := map[string]any{"type": "string", "enum": []any{"is", "is_not"}, "default": "is"}
	parameters := map[string]map[string]any{}
	for _, name := range []string{"kind_match", "agents_match", "model_match", "workspace_match"} {
		if name != "workspace_match" || path != "/api/workspaces/{workspace_id}/sessions" {
			parameters[name] = map[string]any{"name": name, "in": "query", "schema": match}
		}
	}
	for _, name := range []string{"kind", "agents", "model"} {
		items := map[string]any{"type": "string"}
		if name == "kind" {
			items["enum"] = []any{"root", "child", "subagent", "always_on"}
		}
		parameters[name] = map[string]any{
			"name": name, "in": "query", "style": "form", "explode": true,
			"schema": map[string]any{"type": "array", "items": items},
		}
	}
	if path != "/api/sessions/facets" {
		parameters["ancestor_scope"] = map[string]any{
			"name": "ancestor_scope", "in": "query",
			"schema": map[string]any{"type": "string", "enum": []any{"matching", "thread"}, "default": "matching"},
		}
	}
	for _, name := range []string{"include_labels", "unlabeled", "label", "exclude_label", "without_label_group", "label_sort_group", "label_sort_order", "label_catalog_revision", "label_view", "label_group_by", "label_bucket", "folder", "q", "search_fields", "attention", "board_column", "badge", "sort"} {
		if name == "folder" && path != "/api/sessions/facets" {
			break
		}
		schema := map[string]any{"type": "string"}
		param := map[string]any{"name": name, "in": "query", "schema": schema}
		switch name {
		case "include_labels", "unlabeled", "attention":
			schema["type"] = "boolean"
		case "label", "exclude_label", "without_label_group", "label_sort_order", "board_column":
			schema["type"] = "array"
			schema["items"] = map[string]any{"type": "string"}
			param["style"] = "form"
			param["explode"] = true
		case "label_view":
			schema["enum"] = []any{"rows", "threads"}
		case "search_fields":
			schema["enum"] = []any{"title_agent"}
		case "sort":
			schema["enum"] = []any{
				"recent",
				"created",
				"name",
				"last_activity",
				"attention",
				"navigator",
				"manual",
				"pinned",
				"label",
			}
		}
		parameters[name] = param
	}
	return parameters
}

func addSessionCatalogAncestorsSchema(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := operation["parameters"].([]any)
		health := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "include_health"
		})
		if health < 0 {
			t.Fatalf("session ancestors: %s has no include_health parameter", path)
		}
		operation["parameters"] = slices.Insert(parameters, health+1, any(map[string]any{
			"in": "query", "name": "include_ancestors", "schema": map[string]any{"type": "boolean"},
		}))
		schema := operation
		for _, key := range []string{"responses", "200", "content", "application/json", "schema"} {
			schema = schema[key].(map[string]any)
		}
		properties := schema["properties"].(map[string]any)
		if properties["sessions"] == nil {
			t.Fatalf("session ancestors: %s has no sessions schema", path)
		}
		properties["ancestors"] = properties["sessions"]
	}
}

// addSessionCatalogCapabilitiesParameter inserts include_capabilities after include_health on each session
// list. The document comparison reads only the schema of a parameter, and it has no history of the search.
// So the helper also pins the parameter in the current document.
func addSessionCatalogCapabilitiesParameter(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	want := map[string]any{
		"in": "query", "name": "include_capabilities", "schema": map[string]any{"type": "boolean"},
	}
	named := func(name string) func(any) bool {
		return func(parameter any) bool { return parameter.(map[string]any)["name"] == name }
	}
	for _, path := range []string{
		"/api/sessions", "/api/workspaces/{workspace_id}/sessions", "/api/sessions/search",
	} {
		parameters, _ := nodeAt(t, current, "paths", path, "get")["parameters"].([]any)
		index := slices.IndexFunc(parameters, named("include_capabilities"))
		if index < 0 {
			t.Fatalf("%s: include_capabilities parameter is missing", path)
		}
		actual := maps.Clone(parameters[index].(map[string]any))
		delete(actual, "description")
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("%s: include_capabilities parameter = %#v, want %#v", path, actual, want)
		}
		if path == "/api/sessions/search" {
			badge := slices.IndexFunc(parameters, named("badge"))
			if badge < 0 {
				t.Fatal("session search lacks the badge query parameter")
			}
			filter := maps.Clone(parameters[badge].(map[string]any))
			delete(filter, "description")
			expected := map[string]any{"in": "query", "name": "badge", "schema": map[string]any{"type": "string"}}
			if !reflect.DeepEqual(filter, expected) {
				t.Fatalf("badge parameter = %#v, want %#v", filter, expected)
			}
			continue
		}
		operation := nodeAt(t, baseline, "paths", path, "get")
		historical, _ := operation["parameters"].([]any)
		health := slices.IndexFunc(historical, named("include_health"))
		if health < 0 {
			t.Fatalf("%s: historical list parameters are missing include_health", path)
		}
		operation["parameters"] = slices.Insert(historical, health+1, any(want))
	}
}

func addPromptDispositionValue(value any, disposition string) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addPromptDispositionValue(child, disposition)
		}
	case map[string]any:
		for key, child := range node {
			schema, ok := child.(map[string]any)
			if key != "disposition" || !ok {
				count += addPromptDispositionValue(child, disposition)
				continue
			}
			if values, ok := schema["enum"].([]any); ok && slices.Contains(values, any("interrupting")) {
				schema["enum"] = append(values, disposition)
				count++
			}
		}
	}
	return count
}

func addSessionLaterSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionLaterSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionLaterSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["workspace_id"] == nil ||
			properties["id"] == nil {
			return count
		}
		timestamp := map[string]any{"type": "string", "format": "date-time"}
		properties["later"] = map[string]any{"oneOf": []any{
			map[string]any{
				"type":     "object",
				"required": []any{"parked_at", "pending_messages"},
				"properties": map[string]any{
					"parked_at":        timestamp,
					"reason":           map[string]any{"type": "string"},
					"return_at":        map[string]any{"type": "string", "format": "date-time", "nullable": true},
					"pending_messages": map[string]any{"type": "integer"},
				},
			},
			map[string]any{"enum": []any{nil}, "nullable": true},
		}}
		properties["returned_from_later_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
		count++
	}
	return count
}

// addSessionTreeParentSchema adds the optional tree_parent_session_id to every session payload
// (the schemas carrying parent_title); existing fields and required sets stay unchanged.
func addMCPAuthLastRefreshFailureSchema(t *testing.T, baseline map[string]any, newComponents map[string]any) {
	t.Helper()
	const failureSchema = "SettingsMCPAuthRefreshFailurePayload"
	status, ok := newComponents["SettingsMCPAuthStatusPayload"].(map[string]any)
	if !ok || newComponents[failureSchema] == nil {
		t.Fatal("approved last_refresh_failure addition: current MCP auth status schemas not found")
	}
	field := status["properties"].(map[string]any)["last_refresh_failure"]
	baseline["components"].(map[string]any)["schemas"].(map[string]any)[failureSchema] = newComponents[failureSchema]
	if addMCPAuthStatusField(baseline, field) == 0 {
		t.Fatal("approved last_refresh_failure addition: no historical MCP auth status schemas found")
	}
}

func addMCPAuthStatusField(value any, field any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addMCPAuthStatusField(child, field)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addMCPAuthStatusField(child, field)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["token_present"] == nil || properties["refreshable"] == nil ||
			properties["server_name"] == nil {
			return count
		}
		properties["last_refresh_failure"] = field
		count++
	}
	return count
}

func addSessionTreeParentSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionTreeParentSchema(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionTreeParentSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["parent_title"] == nil || properties["badge"] == nil {
			return count
		}
		properties["tree_parent_session_id"] = map[string]any{"type": "string"}
		count++
	}
	return count
}

func addSessionAttentionDismissibleSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionAttentionDismissibleSchema(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionAttentionDismissibleSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["workspace_id"] == nil ||
			properties["id"] == nil {
			return count
		}
		properties["attention_dismissible"] = map[string]any{"type": "boolean"}
		properties["attention_acknowledgeable"] = map[string]any{"type": "boolean"}
		properties["attention_acknowledged"] = map[string]any{"type": "boolean"}
		count++
	}
	return count
}

func addGoalControlSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addGoalControlSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addGoalControlSchemas(child)
		}
		if properties, ok := node["properties"].(map[string]any); ok {
			if properties["objective"] != nil && properties["turns_used"] != nil && properties["live"] != nil {
				properties["pause_requested"] = map[string]any{"type": "boolean"}
				count++
			}
			if properties["nudge_ratio"] != nil && properties["reported_at"] != nil && properties["used"] != nil {
				properties["diagnostic"] = map[string]any{"type": "string"}
				count++
			}
		}
		if values, ok := node["enum"].([]any); ok {
			if slices.Equal(values, []any{"set", "replace", "status", "pause", "resume", "clear"}) {
				node["enum"] = slices.Insert(values, len(values)-1, "stop")
				count++
			}
			if slices.Equal(values, []any{"started", "replaced", "status", "paused", "resumed", "cleared", "error"}) {
				node["enum"] = slices.Insert(values, len(values)-1, "stopped")
				count++
			}
		}
	}
	return count
}

// Missing-root reads add diagnostics without changing the retained payload contract.
func addMissingWorkspaceDiagnosticsSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	properties := map[string]any{}
	for _, field := range []string{"category", "code", "data_freshness", "doc_url", "id", "message", "severity", "suggested_command", "title"} {
		properties[field] = map[string]any{"type": "string"}
	}
	properties["evidence"] = map[string]any{"type": "object", "additionalProperties": map[string]any{}}
	baseline["components"].(map[string]any)["schemas"].(map[string]any)["DiagnosticItem"] = map[string]any{
		"type": "object", "properties": properties,
		"required": []any{"category", "code", "data_freshness", "id", "message", "severity", "title"},
	}
	var walk func(any) int
	walk = func(value any) int {
		count := 0
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				count += walk(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				count += walk(child)
			}
			props, ok := node["properties"].(map[string]any)
			if !ok {
				return count
			}
			sessionPayload := props["badge"] != nil && props["attachable"] != nil && props["workspace_id"] != nil &&
				props["id"] != nil
			sessionStatus := props["badge"] != nil && props["session_id"] != nil && props["eligible_for_wake"] != nil
			agentCatalog := props["agents"] != nil && props["sessions_available"] != nil && props["facets"] != nil
			if sessionPayload || sessionStatus || agentCatalog {
				if props["diagnostics"] != nil {
					t.Fatal("diagnostics already exists in historical payload")
				}
				props["diagnostics"] = map[string]any{
					"type":  "array",
					"items": map[string]any{"$ref": "#/components/schemas/DiagnosticItem"},
				}
				count++
			}
		}
		return count
	}
	if walk(baseline) == 0 {
		t.Fatal("no historical missing-workspace read schemas found")
	}
}

func addToolAndMCPReadParameters(t *testing.T, baseline map[string]any) {
	t.Helper()
	responses := nodeAt(t, baseline, "paths", "/api/tools", "get", "responses")
	badRequest := nodeAt(t, responses, "400", "content", "application/json")
	toolError := nodeAt(t, responses, "500", "content", "application/json", "schema")
	badRequest["schema"] = map[string]any{"oneOf": []any{badRequest["schema"], toolError}}
	for _, spec := range []struct {
		path, name string
		values     []any
		first      bool
	}{
		{"/api/tools", "view", []any{"summary", "full"}, true},
		{"/api/settings/mcp-servers", "status", []any{"cached", "live"}, false},
	} {
		op := nodeAt(t, baseline, "paths", spec.path, "get")
		parameters := op["parameters"].([]any)
		index := len(parameters)
		if spec.first {
			index = 0
		}
		op["parameters"] = slices.Insert(parameters, index, any(map[string]any{
			"in": "query", "name": spec.name, "schema": map[string]any{"type": "string", "enum": spec.values},
		}))
	}
}

func addSessionProcessPolicyParameters(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	prefix := "/api/workspaces/{workspace_id}/sessions/{session_id}"

	stop := paths[prefix+"/stop"].(map[string]any)["post"].(map[string]any)
	delete(stop["responses"].(map[string]any), "204")
	stop["requestBody"].(map[string]any)["required"] = true
	body := stop["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	body["schema"].(map[string]any)["required"] = []any{"wait"}
	body["schema"].(map[string]any)["properties"].(map[string]any)["wait"] = map[string]any{"type": "boolean"}
	body["schema"].(map[string]any)["properties"].(map[string]any)["processes"] = map[string]any{
		"type": "string",
		"enum": []any{"keep", "terminate"},
	}
	// The optional flag also stops every live descendant; omission keeps the previous scope.
	body["schema"].(map[string]any)["properties"].(map[string]any)["include_children"] = map[string]any{
		"type": "boolean",
	}
	for _, target := range []struct{ path, method string }{{prefix, "delete"}, {prefix + "/archive", "post"}} {
		operation := paths[target.path].(map[string]any)[target.method].(map[string]any)
		operation["parameters"] = append([]any{
			map[string]any{
				"name":   "processes",
				"in":     "query",
				"schema": map[string]any{"type": "string", "enum": []any{"keep", "terminate"}},
			},
		}, operation["parameters"].([]any)...)
	}
}

func addAgentIdentitySchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	catalog := baseline["paths"].(map[string]any)["/api/agents/catalog"].(map[string]any)["get"].(map[string]any)
	parameters := catalog["parameters"].([]any)
	for i, raw := range parameters {
		parameter := raw.(map[string]any)
		if parameter["name"] == "q" {
			parameter["description"] = "Case-insensitive agent name, label or category search"
		}
		if parameter["name"] == "name" {
			catalog["parameters"] = slices.Insert[[]any, any](
				parameters,
				i,
				map[string]any{
					"name":        "group",
					"in":          "query",
					"description": "Group identical scoped definitions",
					"schema":      map[string]any{"type": "string", "enum": []any{"agent"}},
				},
			)
			break
		}
	}

	var agentSchema map[string]any
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for _, child := range node {
				walk(child)
			}
			props, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if props["category_path"] != nil && props["prompt"] != nil && props["provider"] != nil {
				text := func() map[string]any { return map[string]any{"type": "string"} }
				open := func() map[string]any {
					return map[string]any{"type": "object", "additionalProperties": map[string]any{}}
				}
				props["display_name"] = text()
				props["description"] = text()
				props["kind"] = text()
				props["appearance"] = open()
				if props["definition_digest"] != nil {
					props["package_owned"] = map[string]any{"type": "boolean"}
					props["label"] = text()
					props["resolved_appearance"] = open()
					node["required"] = append(node["required"].([]any), "label", "resolved_appearance")
					slices.SortFunc(
						node["required"].([]any),
						func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
					)
					agentSchema = node
				} else {
					props["display_name"].(map[string]any)["nullable"] = true
					props["description"].(map[string]any)["nullable"] = true
					// Request kinds list only the supported values.
					props["kind"] = agentKindRequestSchemaForTest()
					if props["name"] != nil {
						props["display_name"].(map[string]any)["maxLength"] = float64(80)
						props["description"].(map[string]any)["maxLength"] = float64(280)
						props["label"] = text()
						props["resolved_appearance"] = open()
					}
				}
			}
			if props["overrides"] != nil && props["name"] != nil && props["scope"] != nil {
				props["kind"] = agentKindRequestSchemaForTest()
			}
			if props["agent"] != nil && props["sessions"] != nil {
				props["scopes"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
			}
		}
	}
	walk(baseline)
	if agentSchema == nil {
		t.Fatal("approved agent identity addition: no agent schema")
	}
	var catalogs func(any)
	catalogs = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				catalogs(child)
			}
		case map[string]any:
			for _, child := range node {
				catalogs(child)
			}
			props, ok := node["properties"].(map[string]any)
			if !ok || props["agents"] == nil || props["sessions_available"] == nil {
				return
			}
			props["next_cursor"] = map[string]any{"type": "string"}
			node["required"] = append(node["required"].([]any), "next_cursor")
			slices.SortFunc(
				node["required"].([]any),
				func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
			)
			props["items"] = map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":     "object",
					"required": []any{"active", "agent", "definition_digest", "kind", "label", "name", "scopes"},
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
						},
						"label":             map[string]any{"type": "string"},
						"kind":              map[string]any{"type": "string"},
						"definition_digest": map[string]any{"type": "string"},
						"scopes":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"active":            map[string]any{"type": "integer"},
						"agent":             agentSchema,
					},
				},
			}
		}
	}
	catalogs(baseline)
}

func TestAgentMemoryOpenAPI(t *testing.T) {
	t.Run("Should expose experimental memory operations on both transports", func(t *testing.T) {
		t.Parallel()
		doc := sharedSpecDocument(t)
		for _, operation := range agentMemoryOperations() {
			rendered := operationFor(t, doc, operation.Path, operation.Method)
			if rendered.Extensions["x-stability"] != "experimental" {
				t.Fatalf("missing stability for %s", operation.OperationID)
			}
			if !slices.Contains(operation.Transports, TransportHTTP) ||
				!slices.Contains(operation.Transports, TransportUDS) {
				t.Fatalf("missing transport for %s", operation.OperationID)
			}
			if operation.AppAccess != AppAccessDenied {
				t.Fatalf("unexpected app authority for %s", operation.OperationID)
			}
		}
		document := jsonResponseSchema(t, operationFor(t, doc, "/api/agents/{name}/memory", "GET"), 200)
		assertRequired(t, document, "content", "digest", "budget")
		for _, path := range []string{"/api/agents/{name}/memory", "/api/agents/{name}/memory/archive"} {
			docSchema := jsonResponseSchema(t, operationFor(t, doc, path, "GET"), 200)
			entry := docSchema.Properties["entries"].Value.Items.Value
			assertRequired(t, entry, "entry_digest", "text", "learned")
			if entry.Properties["session_id"] == nil || entry.Properties["turn_id"] == nil {
				t.Fatalf("missing memory provenance in %s", path)
			}
		}
		budget := document.Properties["budget"].Value
		assertRequired(t, budget, "lines", "max_lines", "bytes", "max_bytes")
		search := jsonResponseSchema(t, operationFor(t, doc, "/api/agents/{name}/memory/search", "POST"), 200)
		assertRequired(t, search, "results")
	})
}

// addAlwaysOnAdditiveSchemas records the approved instance hooks and B4 approval relay contract.
func addAlwaysOnAdditiveSchemas(value any) {
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			addAlwaysOnAdditiveSchemas(child)
		}
	case map[string]any:
		for _, child := range node {
			addAlwaysOnAdditiveSchemas(child)
		}
		if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("session.pre_create")) {
			for _, event := range []string{"agent.instance.created", "agent.instance.paused", "agent.instance.resumed", "agent.instance.archived", "agent.instance.adopted"} {
				if values[0] == any("subagent.settled") || strings.HasPrefix(values[0].(string), "agent.instance.") {
					values = slices.Insert(values, slices.Index(values, any("subagent.settled")), any(event))
				} else {
					values = insertReasonCode(values, event)
				}
			}
			for _, pair := range [][2]string{
				{"turn.end", "turn.delivery_checked"},
				{"permission.resolved", "approval.held"},
				{"permission.resolved", "operation.uncertain"},
				{"permission.resolved", "approval.executed"},
				{"permission.resolved", "permission.reviewed"},
			} {
				if index := slices.Index(values, any(pair[0])); index >= 0 {
					values = slices.Insert(values, index, any(pair[1]))
				}
			}
			node["enum"] = append(values, "agent.instance.proposal.picked")
		}
		if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("agent_progress")) {
			node["enum"] = insertReasonCode(values, "held_permission")
		}

		props, ok := node["properties"].(map[string]any)
		if ok && props["agent_name"] != nil && props["runtime"] != nil && props["board_column"] != nil {
			props["instance_id"] = map[string]any{"type": "string"}
		}
		if ok && props["interaction_id"] != nil && props["provider_request_id"] != nil {
			props["expires_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
			props["session_id"] = map[string]any{"type": "string"}
			node["required"] = append(node["required"].([]any), "session_id")
			slices.SortFunc(
				node["required"].([]any),
				func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
			)
		}
	}
}

// addDaemonReadinessSchema accepts the additive optional readiness phase on status and identity reads.
// The baseline predates components, so the current schema is dereferenced before it is copied in.
func addDaemonReadinessSchema(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	components, _ := current["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	var deref func(value any, depth int) any
	deref = func(value any, depth int) any {
		if depth > 32 {
			t.Fatal("status daemon schema references nest too deeply")
		}
		switch node := value.(type) {
		case map[string]any:
			if ref, ok := node["$ref"].(string); ok {
				return deref(schemas[strings.TrimPrefix(ref, "#/components/schemas/")], depth+1)
			}
			resolved := make(map[string]any, len(node))
			for key, child := range node {
				resolved[key] = deref(child, depth+1)
			}
			return resolved
		case []any:
			resolved := make([]any, len(node))
			for index, child := range node {
				resolved[index] = deref(child, depth+1)
			}
			return resolved
		default:
			return value
		}
	}
	daemonProperties := func(document map[string]any, path string, resolve bool) map[string]any {
		var node any = document
		for _, key := range []string{
			"paths", path, "get", "responses", "200", "content", "application/json", "schema",
			"properties", "daemon", "properties",
		} {
			object, ok := node.(map[string]any)
			if ok && resolve {
				if ref, isRef := object["$ref"].(string); isRef {
					object, ok = schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
				}
			}
			if !ok || object[key] == nil {
				t.Fatalf("status daemon schema is missing %q", key)
			}
			node = object[key]
		}
		properties, ok := node.(map[string]any)
		if !ok {
			t.Fatal("status daemon schema properties are not an object")
		}
		return properties
	}
	readiness, ok := daemonProperties(current, "/api/status", true)["readiness"]
	if !ok {
		t.Fatal("status daemon schema is missing the readiness property")
	}
	for _, path := range []string{"/api/status", "/api/status/identity"} {
		// Keep the historical required sets: identity readiness is optional and matches full status.
		daemonProperties(baseline, path, false)["readiness"] = deref(readiness, 0)
	}
}

// Session catalog routes gained the optional exclude_root query parameter after root.
func addSessionCatalogExcludeRootParameter(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{specSessionsPath, "/api/workspaces/{workspace_id}/sessions", "/api/sessions/facets"} {
		get := paths[path].(map[string]any)["get"].(map[string]any)
		parameters := get["parameters"].([]any)
		root := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "root"
		})
		if root < 0 {
			t.Fatalf("%s: historical catalog parameters are missing root", path)
		}
		get["parameters"] = slices.Insert(parameters, root+1, any(map[string]any{
			"in": "query", "name": "exclude_root", "schema": map[string]any{"type": "string"},
		}))
	}
}

// The two list operations gained one optional string parameter after worktree.
// Keep the historical baseline and the full comparison for all other parameters.
func addSessionCatalogFolderParameter(t *testing.T, baseline map[string]any) {
	t.Helper()
	folder := map[string]any{
		"name":   "folder",
		"in":     "query",
		"schema": map[string]any{"type": "string"},
	}
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions"} {
		get := paths[path].(map[string]any)["get"].(map[string]any)
		params := get["parameters"].([]any)
		worktree := slices.IndexFunc(params, func(param any) bool {
			return param.(map[string]any)["name"] == "worktree"
		})
		if worktree == -1 {
			t.Fatalf("%s: historical list parameters are missing worktree", path)
		}
		get["parameters"] = slices.Insert(params, worktree+1, any(folder))
	}
}

// The two list operations' page gained optional nullable integers, working and needs_you, beside total.
// Keep the historical baseline and the full comparison for every other page property.
func addSessionCatalogPageWorkingSchema(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{"/api/sessions", "/api/workspaces/{workspace_id}/sessions"} {
		node := paths[path].(map[string]any)["get"].(map[string]any)
		for _, key := range []string{"responses", "200", "content", "application/json", "schema", "properties", "page"} {
			next, ok := node[key].(map[string]any)
			if !ok {
				t.Fatalf("%s: historical list response has no %s", path, key)
			}
			node = next
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			t.Fatalf("%s: historical list page has no properties", path)
		}
		properties["working"] = map[string]any{"type": "integer", "nullable": true}
		// Session folders show needs-you beside running when collapsed.
		properties["needs_you"] = map[string]any{"type": "integer", "nullable": true}
	}
}

func addCheckInToolSchemaFields(value any) {
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			addCheckInToolSchemaFields(child)
		}
	case map[string]any:
		for _, child := range node {
			addCheckInToolSchemaFields(child)
		}
		addCheckInToolSchemaProperties(node)
	}
}

func addCheckInToolSchemaProperties(node map[string]any) {
	props, ok := node["properties"].(map[string]any)
	if !ok {
		return
	}
	if props["name"] != nil && props["transport"] != nil && props["command"] != nil && props["auth"] != nil {
		props["read_only_tools"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	}
	if props["tool_id"] != nil && props["input_schema_digest"] != nil && props["risk"] != nil &&
		props["access"] == nil {
		props["access"] = map[string]any{"type": "string"}
		props["check_in_writable"] = map[string]any{"type": "boolean"}
		required := append(node["required"].([]any), "access", "check_in_writable")
		slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		node["required"] = required
	}
	if props["checks_enabled"] != nil && props["main_session_id"] != nil && props["pause_reason"] != nil &&
		props["authority_status"] == nil {
		props["authority_status"] = map[string]any{"type": "string"}
		required := append(node["required"].([]any), "authority_status")
		slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		node["required"] = required
	}
	policy := props["frontmatter"] != nil && props["config_provenance"] != nil && props["prompt"] != nil
	frontmatter := props["version"] != nil && props["context"] != nil && props["preferences"] != nil
	if (!policy && !frontmatter) || props["actions"] != nil {
		return
	}
	actions := map[string]any{
		"type": "array", "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"auto_accept":  map[string]any{"type": "boolean"},
				"id":           map[string]any{"type": "string"},
				"instructions": map[string]any{"type": "string"},
				"title":        map[string]any{"type": "string"},
			}, "required": []any{"auto_accept", "id", "instructions", "title"},
		},
	}
	checkIns := map[string]any{
		"type": "object", "properties": map[string]any{
			"allow_writes":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"max_tool_calls":  map[string]any{"type": "integer", "nullable": true},
			"max_write_calls": map[string]any{"type": "integer", "nullable": true},
		},
	}
	props["actions"] = actions
	required := append(node["required"].([]any), "actions")
	if frontmatter {
		props["check_ins"] = checkIns
		required = append(required, "check_ins")
	} else {
		props["authority"] = map[string]any{
			"type": "object", "properties": map[string]any{
				"actions": actions, "check_ins": checkIns,
				"digest": map[string]any{"type": "string"},
				"status": map[string]any{"type": "string"},
				"read_only_tools": map[string]any{
					"type": "object", "additionalProperties": map[string]any{
						"type": "array", "items": map[string]any{"type": "string"},
					},
				},
			}, "required": []any{"actions", "check_ins", "digest", "status"},
		}
		required = append(required, "authority")
	}
	slices.SortFunc(required, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	node["required"] = required
}

func addProfileRemovalInstanceCounts(t *testing.T, baseline map[string]any) {
	t.Helper()

	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for _, child := range node {
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok || properties["palette_pins"] == nil {
				return
			}
			names := []any{"agent_instances", "agent_memory_files"}
			for _, name := range names {
				properties[name.(string)] = map[string]any{"type": "integer"}
			}
			if required, ok := node["required"].([]any); ok {
				node["required"] = append(names, required...)
			}
		}
	}
	walk(baseline)
}

// addRuntimeRecoveryReason records the approved optional runtime.recovery.reason discriminator.
func addSettingsProviderLastProbeAt(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSettingsProviderLastProbeAt(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSettingsProviderLastProbeAt(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["status_command"] != nil && properties["login"] != nil &&
			properties["home_policy"] != nil && properties["last_probe_at"] == nil {
			properties["last_probe_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
			count++
		}
	}
	return count
}

// addProviderAdapterField adds the optional managed adapter status to provider summaries.
func addProviderAdapterField(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addProviderAdapterField(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addProviderAdapterField(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["reviewer_mode"] == nil || properties["runtime_strategy"] == nil ||
			properties["auth_status"] == nil || properties["adapter"] != nil {
			return count
		}
		text := func() map[string]any { return map[string]any{"type": "string"} }
		flag := func() map[string]any { return map[string]any{"type": "boolean"} }
		properties["adapter"] = map[string]any{
			"type": "object", "nullable": true,
			"required": []any{
				"auto_update", "baseline_version", "can_roll_back", "can_update", "held", "package", "state",
			},
			"properties": map[string]any{
				"auto_update": flag(), "available_version": text(), "baseline_version": text(),
				"can_roll_back": flag(), "can_update": flag(), "held": flag(), "installed_version": text(),
				"last_check_at": map[string]any{"type": "string", "format": "date-time", "nullable": true},
				"last_error": map[string]any{
					"type": "object", "nullable": true, "required": []any{"at", "message"},
					"properties": map[string]any{
						"at": map[string]any{
							"type":   "string",
							"format": "date-time",
						},
						"message": text(),
						"version": text(),
					},
				},
				"package": text(), "previous_version": text(),
				"state": map[string]any{"type": "string", "enum": []any{
					"not_installed", "current", "update_available", "installing", "failed", "blocked",
				}},
			},
		}
		count++
	}
	return count
}

// addProviderEnabledFields adds the required enabled boolean to provider summary and settings
// provider payloads.
func addProviderEnabledFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addProviderEnabledFields(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addProviderEnabledFields(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["enabled"] != nil {
			return count
		}
		summary := properties["reviewer_mode"] != nil && properties["runtime_strategy"] != nil &&
			properties["auth_status"] != nil
		settings := properties["command_inherited"] != nil && properties["credential_slots"] != nil
		if !summary && !settings {
			return count
		}
		properties["enabled"] = map[string]any{"type": "boolean"}
		required, _ := node["required"].([]any)
		required = append(slices.Clone(required), "enabled")
		slices.SortFunc(required, func(left, right any) int {
			return strings.Compare(left.(string), right.(string))
		})
		node["required"] = required
		count++
	}
	return count
}

func addAgentEffectivePermissions(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAgentEffectivePermissions(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAgentEffectivePermissions(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["permissions"] != nil {
			return count
		}
		runtime := properties["sources"] != nil && properties["session_env_status"] != nil
		sources := len(properties) == 4 && properties["provider"] != nil && properties["model"] != nil &&
			properties["reasoning_effort"] != nil && properties["speed"] != nil
		if runtime || sources {
			properties["permissions"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

func addAgentPolicyExcludedACPOptions(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAgentPolicyExcludedACPOptions(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAgentPolicyExcludedACPOptions(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["sources"] == nil || properties["session_env_status"] == nil {
			return count
		}
		acpOptions, ok := properties["acp_options"].(map[string]any)
		if !ok || properties["policy_excluded_acp_options"] != nil {
			return count
		}
		properties["policy_excluded_acp_options"] = maps.Clone(acpOptions)
		count++
	}
	return count
}

// addAgentEffectiveFallbackChain adds the authored fallback_chain schema of an agent payload to
// its effective_runtime, and a string fallback_chain source to effective_runtime.sources.
func addAgentEffectiveFallbackChain(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAgentEffectiveFallbackChain(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAgentEffectiveFallbackChain(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			return count
		}
		authored, hasChain := properties["fallback_chain"].(map[string]any)
		runtime, hasRuntime := properties["effective_runtime"].(map[string]any)
		if !hasChain || !hasRuntime {
			return count
		}
		runtimeProperties, ok := runtime["properties"].(map[string]any)
		if !ok || runtimeProperties["fallback_chain"] != nil {
			return count
		}
		runtimeProperties["fallback_chain"] = maps.Clone(authored)
		if sources, ok := runtimeProperties["sources"].(map[string]any); ok {
			if sourceProperties, ok := sources["properties"].(map[string]any); ok {
				sourceProperties["fallback_chain"] = map[string]any{"type": "string"}
			}
		}
		count++
	}
	return count
}

func addRestartProgressComponent(baseline map[string]any) {
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	integer := func() map[string]any { return map[string]any{"type": "integer", "format": "int64"} }
	components["RestartProgress"] = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"phase":      map[string]any{"type": "string", "enum": []any{"migrating"}},
			"stage":      map[string]any{"type": "string"},
			"completed":  integer(),
			"total":      integer(),
			"updated_at": map[string]any{"type": "string", "format": "date-time"},
		},
		"required": []any{"completed", "phase", "stage", "total", "updated_at"},
	}
}

func addRestartMigrationProgress(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addRestartMigrationProgress(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addRestartMigrationProgress(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["old_socket_path"] != nil && properties["active_session_count"] != nil &&
			properties["progress"] == nil {
			properties["progress"] = map[string]any{"oneOf": []any{
				map[string]any{"$ref": "#/components/schemas/RestartProgress"},
				map[string]any{"enum": []any{nil}, "nullable": true},
			}}
			count++
		}
	}
	return count
}

func addRuntimeRecoveryReason(baseline map[string]any) {
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for _, child := range node {
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok || properties["max_attempts"] == nil || properties["last_attempt_at"] == nil {
				return
			}
			properties["reason"] = map[string]any{
				"type": "string",
				"enum": []any{"runtime_exit", "provider_auth"},
			}
		}
	}
	walk(baseline)
}

func automationParameter() map[string]any {
	return automationParameterWith(automationParamDescription)
}

func automationParameterWith(description string) map[string]any {
	return map[string]any{
		"name":        "exclude_automation",
		"in":          "query",
		"description": description,
		"schema":      map[string]any{"type": "boolean"},
	}
}

func finishedAutomationParameter() map[string]any {
	return map[string]any{
		"name":        "exclude_finished_automation",
		"in":          "query",
		"description": finishedAutomationParamDescription,
		"schema":      map[string]any{"type": "boolean"},
	}
}

func addInstanceReadSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()

	facets := baseline["paths"].(map[string]any)["/api/sessions/facets"].(map[string]any)["get"].(map[string]any)
	facets["parameters"] = append(
		[]any{
			map[string]any{
				"name":        "exclude_instance_main",
				"in":          "query",
				"description": "Exclude always-on main sessions from all session counts",
				"schema":      map[string]any{"type": "boolean"},
			},
			finishedAutomationParameter(),
			automationParameterWith(automationFacetsParamDescription),
		},
		facets["parameters"].([]any)...)

	for path, item := range baseline["paths"].(map[string]any) {
		get, ok := item.(map[string]any)["get"].(map[string]any)
		if !ok {
			continue
		}
		parameters, ok := get["parameters"].([]any)
		if !ok || !strings.HasSuffix(path, "/sessions") {
			continue
		}
		for index, parameter := range parameters {
			if parameter.(map[string]any)["name"] != "skip_total" {
				continue
			}
			addition := map[string]any{
				"name":        "exclude_instance_main",
				"in":          "query",
				"description": "Exclude always-on main sessions from the page and its total",
				"schema":      map[string]any{"type": "boolean"},
			}
			get["parameters"] = slices.Insert(parameters, index+1, any(addition), any(finishedAutomationParameter()),
				any(automationParameter()))
			break
		}
	}

	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for _, child := range node {
				walk(child)
			}
			if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("agent_progress")) {
				for _, addition := range []string{"active_monitor", "held_permission"} {
					if !slices.Contains(values, any(addition)) {
						values = append(values, addition)
					}
				}
				node["enum"] = values
			}
			if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("subagent.settled")) &&
				!slices.Contains(values, any("agent.created")) &&
				!slices.Contains(values, any("agent.instance.created")) {
				node["enum"] = append(
					[]any{
						"agent.instance.created",
						"agent.instance.paused",
						"agent.instance.resumed",
						"agent.instance.archived",
						"agent.instance.adopted",
					},
					values...)
			}
			if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("agent.created")) &&
				!slices.Contains(values, any("agent.instance.created")) {
				values = append(
					values,
					"agent.instance.created",
					"agent.instance.paused",
					"agent.instance.resumed",
					"agent.instance.archived",
					"agent.instance.adopted",
				)
				slices.SortFunc(values, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
				node["enum"] = values
			}
			if props, ok := node["properties"].(map[string]any); ok && props["interaction_id"] != nil &&
				props["provider_request_id"] != nil &&
				props["session_id"] == nil {
				props["expires_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
				props["session_id"] = map[string]any{"type": "string"}
				node["required"] = append(node["required"].([]any), "session_id")
				slices.SortFunc(
					node["required"].([]any),
					func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
				)
			}
			if props, ok := node["properties"].(map[string]any); ok && props["terminal_approvals"] != nil &&
				props["board"] != nil &&
				props["instances_needing_attention"] == nil {
				props["instances_needing_attention"] = map[string]any{"type": "integer"}
				node["required"] = append(node["required"].([]any), "instances_needing_attention")
				slices.SortFunc(
					node["required"].([]any),
					func(a, b any) int { return strings.Compare(a.(string), b.(string)) },
				)
			}
			if props, ok := node["properties"].(map[string]any); ok && props["synthetic_prompt_id"] != nil &&
				props["policy_snapshot_id"] != nil && props["expires_at"] != nil && props["result"] != nil {
				props["detail"] = map[string]any{"type": "string"}
			}
		}
	}
	walk(baseline)
	props := map[string]any{}
	required := []any{}
	for _, name := range []string{"activity", "agent_name", "checks_enabled", "created", "created_at", "failure_streak", "fatigue_limit", "id", "label", "last_wake_at", "main_session_id", "needs_attention", "next_wake_at", "now", "pause_reason", "profile_id", "provider", "quiet_streak", "resolved_appearance", "scope", "state", "updated_at", "workspace_id"} {
		props[name] = map[string]any{"type": "string"}
		required = append(required, name)
	}
	props["created_at"] = map[string]any{"type": "string", "format": "date-time"}
	props["updated_at"] = map[string]any{"type": "string", "format": "date-time"}
	props["needs_attention"] = map[string]any{"type": "boolean"}
	props["checks_enabled"] = map[string]any{"type": "boolean"}
	props["created"] = map[string]any{"type": "boolean"}
	props["failure_streak"] = map[string]any{"type": "integer", "format": "int64"}
	props["quiet_streak"] = map[string]any{"type": "integer", "format": "int64"}
	props["fatigue_limit"] = map[string]any{"type": "integer"}
	props["resolved_appearance"] = map[string]any{"type": "object", "additionalProperties": map[string]any{}}
	stream := baseline["paths"].(map[string]any)["/api/sessions/catalog-stream"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["text/event-stream"].(map[string]any)["schema"].(map[string]any)
	stream["oneOf"] = append(
		stream["oneOf"].([]any),
		map[string]any{"type": "object", "properties": props, "required": required},
	)
}

func TestSessionLinkedWorkSummary(t *testing.T) {
	t.Run("Should expose the pull request count in the session summary", func(t *testing.T) {
		t.Parallel()
		doc := sharedSpecDocument(t)
		schema := doc.Components.Schemas["SessionLinkedWorkSummary"].Value
		assertRequired(t, schema, "total", "needs_you", "pull_requests")
		if !schema.Properties["pull_requests"].Value.Type.Is("integer") {
			t.Fatal("pull_requests must be an integer")
		}
	})
}

func addGoalWaitSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addGoalWaitSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addGoalWaitSchemas(child)
		}
		if values, ok := node["enum"].([]any); ok {
			if slices.Equal(
				values,
				[]any{"active", "paused", "blocked", "usage-limited", "budget-limited", "complete"},
			) {
				node["enum"] = append(values, "waiting")
				count++
			}
			if slices.Contains(values, any("goal_not_active")) &&
				slices.Contains(values, any("goal_replace_required")) {
				node["enum"] = append(values, "goal_wait_deferred", "goal_wait_timeout", "goal_wait_unavailable")
				count++
			}
		}
	}
	return count
}

func addSessionLinkedWorkSchemas(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionLinkedWorkSchemas(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSessionLinkedWorkSchemas(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["head_sha"] != nil && properties["number"] != nil && properties["provider"] != nil {
			properties["title"] = map[string]any{"type": "string"}
		}
		if !ok || properties["badge"] == nil || properties["attachable"] == nil || properties["id"] == nil {
			return count
		}
		itemProperties := map[string]any{
			"pull_request": properties["pull_request"], "pull_request_lookup": properties["pull_request_lookup"],
		}
		for _, key := range []string{"repository", "branch", "worktree_id", "worktree_name", "provenance", "source_session_id", "source_session_title"} {
			itemProperties[key] = map[string]any{"type": "string"}
		}
		for _, key := range []string{"worktree_removed", "runs_here"} {
			itemProperties[key] = map[string]any{"type": "boolean"}
		}
		itemProperties["pr_number"] = map[string]any{"type": "integer"}
		properties["linked_work"] = map[string]any{
			"type":     "object",
			"nullable": true,
			"required": []any{"needs_you", "pull_requests", "total"},
			"properties": map[string]any{
				"total": map[string]any{
					"type": "integer",
				},
				"needs_you":     map[string]any{"type": "integer"},
				"pull_requests": map[string]any{"type": "integer"},
				"lead": map[string]any{
					"type":       "object",
					"nullable":   true,
					"properties": itemProperties,
					"required": []any{
						"branch",
						"provenance",
						"pull_request",
						"pull_request_lookup",
						"repository",
						"runs_here",
						"worktree_removed",
					},
				},
			},
		}
		count++
	}
	return count
}

// agentKindRequestSchemaForTest describes the two supported request kinds.
func agentKindRequestSchemaForTest() map[string]any {
	return map[string]any{
		"type":        "string",
		"enum":        []any{"on_demand", "always_on"},
		"description": agentKindRequestDescription,
	}
}

func addApprovalAccessScope(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addApprovalAccessScope(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addApprovalAccessScope(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["tool_id"] != nil && properties["input_digest"] != nil &&
			properties["last_used_at"] != nil && properties["decision"] != nil {
			properties["access_scope"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

// #1305: approve only the additive agent MCP input and response fields.
// addAgentMCPAttachmentSchemas applies only approved additive shapes before historical comparison.
func addAgentMCPAttachmentSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	doc := sharedSpecDocument(t)
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var current map[string]any
	if err := json.Unmarshal(encoded, &current); err != nil {
		t.Fatal(err)
	}
	components := current["components"].(map[string]any)["schemas"].(map[string]any)
	oldComponents := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	input := components["CreateAgentPayload"].(map[string]any)["properties"].(map[string]any)["mcp_servers"]
	response := components["AgentMCPServerJSON"].(map[string]any)["properties"].(map[string]any)
	count := 0
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				visit(child)
			}
		case map[string]any:
			for _, child := range node {
				visit(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["name"] != nil && properties["prompt"] != nil && properties["appearance"] != nil &&
				properties["definition_digest"] == nil && properties["mcp_servers"] == nil {
				properties["mcp_servers"] = input
				count++
			}
			if properties["secret_env"] != nil && properties["transport"] != nil && properties["name"] != nil &&
				properties["url"] != nil && len(properties) == 8 {
				for _, name := range []string{"reference", "broken_reference", "secret_headers"} {
					if properties[name] != nil {
						t.Fatalf("historical MCP response already contains %s", name)
					}
					properties[name] = response[name]
				}
				count++
			}
		}
	}
	// Walk historical definitions before adding the new input component.
	if oldComponents["AgentMCPServerInput"] != nil {
		t.Fatal("historical baseline already contains AgentMCPServerInput")
	}
	visit(baseline)
	oldComponents["AgentMCPServerInput"] = components["AgentMCPServerInput"]
	if oldComponents["SettingsMCPAuthConfigPayload"] == nil {
		oldComponents["SettingsMCPAuthConfigPayload"] = components["SettingsMCPAuthConfigPayload"]
	}
	if count == 0 {
		t.Fatal("no historical agent MCP schemas found")
	}
}

func addToolDescriptorSchemaFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addToolDescriptorSchemaFields(child)
		}
	case map[string]any:
		for _, child := range node {
			count += addToolDescriptorSchemaFields(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["tool_id"] != nil && properties["input_schema_digest"] != nil && properties["risk"] != nil {
			properties["remote_scope"] = map[string]any{"type": "string"}
			view := map[string]any{
				"type":       "object",
				"required":   []any{"schema"},
				"properties": map[string]any{"schema": map[string]any{}, "digest": map[string]any{"type": "string"}},
			}
			properties["output_views"] = map[string]any{"oneOf": []any{
				map[string]any{
					"type":       "object",
					"required":   []any{"compact", "full"},
					"properties": map[string]any{"compact": view, "full": view},
				},
				map[string]any{"enum": []any{nil}, "nullable": true},
			}}
			count++
		}
	}
	return count
}

func addRemoteToolInvokeResponses(baseline map[string]any) {
	paths := baseline["paths"].(map[string]any)
	invoke := paths["/api/tools/{id}/invoke"].(map[string]any)["post"].(map[string]any)
	responses := invoke["responses"].(map[string]any)
	media := func(status string) map[string]any {
		return responses[status].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
	}
	// The existing 503 response already freezes the same generic error schema.
	remoteError := media("503")["schema"]
	badRequest := media("400")["schema"].(map[string]any)
	badRequest["oneOf"] = append(badRequest["oneOf"].([]any), remoteError)
	forbidden := media("403")
	forbidden["schema"] = map[string]any{"oneOf": []any{forbidden["schema"], remoteError}}
	result := media("200")["schema"].(map[string]any)["properties"].(map[string]any)
	result["_meta"] = map[string]any{
		"type": "object", "nullable": true, "required": []any{"computer_id"},
		"properties": map[string]any{"computer_id": map[string]any{"type": "string"}},
	}
}

func addComputerPlacementSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	for _, code := range []string{
		admission.LocalExecutionDisabledCode, "remote_scope_denied", string(tools.ErrorCodeNotForwardable),
		string(tools.ErrorCodeForwardDenied), string(tools.ErrorCodeSecretAnswerOperatorOnly),
	} {
		if addToolErrorCode(baseline, code) == 0 {
			t.Fatalf("approved computer tool error %s: no historical tool error enums found", code)
		}
	}
	paths := baseline["paths"].(map[string]any)
	text := map[string]any{"type": "string"}
	create := baselineOperationSchema(t, paths, specSessionsPath, "post", "requestBody")
	fields := create["properties"].(map[string]any)
	fields["computer"], fields["project_computer_id"] = text, text

	// SessionResponse is shared by these operations, and only Auto creation populates computer_id.
	for _, route := range []struct{ path, method, status string }{
		{specSessionsPath, "post", "201"},
		{specSessionsPath + "/{session_id}", "get", "200"},
		{specWorkspaceSessionPath, "get", "200"},
		{specWorkspaceSessionPath, "patch", "200"},
		{specWorkspaceSessionPath + "/archive", "post", "200"},
		{specWorkspaceSessionPath + "/clear", "post", "200"},
		{specWorkspaceSessionPath + "/runtime", "delete", "200"},
		{specWorkspaceSessionPath + "/runtime", "put", "200"},
		{specWorkspaceSessionPath + "/unarchive", "post", "200"},
		{specWorkspaceSessionPath + "/worktree-fork", "post", "201"},
	} {
		response := baselineOperationSchema(t, paths, route.path, route.method, "responses", route.status)
		response["properties"].(map[string]any)["computer_id"] = text
	}
	workspaces := paths["/api/workspaces"].(map[string]any)["get"].(map[string]any)
	workspaces["parameters"] = []any{
		map[string]any{"name": "archived", "in": "query", "schema": map[string]any{"type": "boolean"}},
		map[string]any{"name": "include_repository", "in": "query", "schema": map[string]any{"type": "boolean"}},
	}
}

// addPermanentExtensionRemoveParameter inserts the optional boolean `permanent` query flag into the
// historical DELETE /api/extensions/{name} operation, directly after `workspace` as the spec declares
// it. The flag is additive; the path and existing query parameters keep their relative order.
func addPermanentExtensionRemoveParameter(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	operation := paths["/api/extensions/{name}"].(map[string]any)["delete"].(map[string]any)
	parameters := operation["parameters"].([]any)
	workspaceIndex := -1
	for index, raw := range parameters {
		parameter := raw.(map[string]any)
		if parameter["name"] == "permanent" {
			t.Fatal("historical removeExtension already defines the permanent parameter")
		}
		if parameter["in"] == "query" && parameter["name"] == "workspace" {
			workspaceIndex = index
		}
	}
	if workspaceIndex < 0 {
		t.Fatal("historical removeExtension has no workspace query parameter")
	}
	operation["parameters"] = slices.Insert(parameters, workspaceIndex+1, any(map[string]any{
		"in":     "query",
		"name":   "permanent",
		"schema": map[string]any{"type": "boolean"},
	}))
}

// relaxOverlappingExtensionErrorUnions turns the historical install and update (single and batch) error unions from
// oneOf into anyOf. ErrorPayload is open and requires only `error`, so an extension operation or
// validation error also matches it, and oneOf would reject every documented body.
func relaxOverlappingExtensionErrorUnions(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, response := range []struct{ path, method, status string }{
		{"/api/extensions", "post", "409"},
		{"/api/extensions", "post", "422"},
		{"/api/extensions/{name}", "put", "422"},
		{"/api/extensions/update", "post", "422"},
	} {
		operation := paths[response.path].(map[string]any)[response.method].(map[string]any)
		status := operation["responses"].(map[string]any)[response.status].(map[string]any)
		schema := status["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		alternatives, ok := schema["oneOf"]
		if !ok {
			t.Fatalf("historical %s %s %s has no oneOf error union", response.method, response.path, response.status)
		}
		delete(schema, "oneOf")
		schema["anyOf"] = alternatives
	}
}

func addManualJobWaitParameters(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	operation := paths["/api/automation/jobs/{id}/trigger"].(map[string]any)["post"].(map[string]any)
	parameters := operation["parameters"].([]any)
	idIndex := -1
	for index, raw := range parameters {
		parameter := raw.(map[string]any)
		if parameter["in"] == "path" && parameter["name"] == "id" {
			idIndex = index
		}
		if parameter["name"] == "wait" || parameter["name"] == "timeout" {
			t.Fatal("historical trigger already defines completion wait parameters")
		}
	}
	if idIndex < 0 {
		t.Fatal("historical trigger has no job id parameter")
	}
	operation["parameters"] = slices.Insert(parameters, idIndex+1,
		any(map[string]any{"in": "query", "name": "wait", "schema": map[string]any{"type": "boolean"}}),
		any(map[string]any{"in": "query", "name": "timeout", "schema": map[string]any{"type": "string"}}),
	)
}

// window-tabs-split adds three tab events without removing the deprecated stack events.
func addWindowManagerTabHookSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	changes := 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if values, ok := node["enum"].([]any); ok {
				values = slices.DeleteFunc(values, func(value any) bool {
					switch value {
					case "window_manager.stack.grouped",
						"window_manager.stack.ungrouped",
						"window_manager.stack.activated":
						return true
					}
					return false
				})
				if index := slices.Index(values, any("window_manager.layout.applied")); index >= 0 {
					node["enum"] = slices.Insert(
						values,
						index,
						any(
							"window_manager.tab.split",
						),
						any("window_manager.tab.unsplit"),
						any("window_manager.tab.activated"),
					)
					changes++
				}
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(baseline)
	if changes != 5 {
		t.Fatalf("approved window-manager tab hooks: updated %d historical enums, want 5", changes)
	}
}

// Browser events precede agent.instance.proposal.picked. Loop execution events follow it.
func addBrowserAndLoopHookEvents(t *testing.T, baseline map[string]any) {
	t.Helper()
	browserEvents := []any{
		string(hooks.HookBrowserPreNavigate),
		string(hooks.HookBrowserNavigated),
		string(hooks.HookBrowserConsoleError),
		string(hooks.HookBrowserControlTaken),
		string(hooks.HookBrowserLoginRequested),
		string(hooks.HookBrowserTabOpened),
		string(hooks.HookBrowserTabClosed),
	}
	loopEvents := []any{
		string(hooks.HookLoopExecutionEnqueued),
		string(hooks.HookLoopExecutionPreClaim),
		string(hooks.HookLoopExecutionClaimed),
		string(hooks.HookLoopExecutionLeaseExtended),
		string(hooks.HookLoopExecutionLeaseExpired),
		string(hooks.HookLoopExecutionLeaseRecovered),
		string(hooks.HookLoopExecutionReleased),
		string(hooks.HookLoopExecutionCompleted),
		string(hooks.HookLoopExecutionFailed),
		string(hooks.HookAgentInstanceFollowUpChanged),
		string(hooks.HookAgentInstanceContentHeld),
		string(hooks.HookDaemonRestartSettled),
	}
	changes := 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			values, _ := node["enum"].([]any)
			if index := slices.Index(values, any(string(hooks.HookAgentInstanceProposalPicked))); index >= 0 {
				if index == 0 || values[index-1] != string(hooks.HookTerminalLimitRejected) {
					t.Fatal("expected terminal.limit_rejected before agent.instance.proposal.picked")
				}
				values = slices.Insert(values, index, browserEvents...)
				node["enum"] = append(values, loopEvents...)
				changes++
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(baseline)
	if changes != 5 {
		t.Fatalf("approved browser and loop hook events: updated %d historical enums, want 5", changes)
	}
}

// Extension operation errors gain the optional input_ids and invalid string lists.
func addExtensionInputErrorFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addExtensionInputErrorFields(child)
		}
	case map[string]any:
		for _, child := range node {
			count += addExtensionInputErrorFields(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && properties["listed_digest"] != nil && properties["declared_env"] != nil &&
			properties["input_id"] != nil {
			stringList := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
			properties["input_ids"] = stringList
			properties["invalid"] = maps.Clone(stringList)
			count++
		}
	}
	return count
}

// addExtensionDependencyFields copies the experimental dependency properties, refs inlined, from the current
// components into every historical install request, preview, install response, operation error and validation
// error schema. It returns how many of those five schema kinds it matched.
func addExtensionDependencyFields(baseline map[string]any, components map[string]any) int {
	targets := []struct {
		component string
		signature []string
		size      int // exact historical property count, 0 for any
		fields    []string
	}{
		{"InstallExtensionRequest", []string{"ref", "source", "allow_unverified", "expected_digest"}, 0,
			[]string{"with_dependencies", "dependencies"}},
		{"ExtensionInstallPreviewPayload", []string{"declared_profiles", "placements", "inputs", "digest_sha256"}, 5,
			[]string{"dependencies"}},
		{"InstallExtensionResponse", []string{"enable_error", "extension"}, 0,
			[]string{"dependencies_installed"}},
		{"ExtensionOperationErrorPayload", []string{"listed_digest", "declared_env", "input_id"}, 0, []string{
			"dependency", "dependencies", "dependencies_installed", "reason", "path", "parents", "retry_command",
		}},
		// G-2: a dependency's validation failure keeps its field issue and names the dependency.
		{"ExtensionValidationErrorPayload", []string{"error", "diagnostic", "issues"}, 3,
			[]string{"dependency", "dependencies_installed"}},
	}
	matched := 0
	for _, target := range targets {
		source := components[target.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(
			baseline,
			target.signature,
			target.size,
			target.fields,
			source,
			components,
		) > 0 {
			matched++
		}
	}
	return matched
}

// Keep each new field optional. Declare the expected types independently of the generated components.
func addAgentExtensionAndForgeFields(t *testing.T, baseline map[string]any) {
	t.Helper()
	text := map[string]any{"type": "string"}
	names := map[string]any{"type": "array", "items": text}
	for _, field := range []struct {
		name      string
		signature []string
		schema    map[string]any
	}{
		{
			"can_remove_mcp_servers", []string{"definition_digest", "prompt", "mcp_servers"},
			map[string]any{"type": "boolean"},
		},
		{"daemon_env", []string{"missing_env", "consecutive_failures", "restart_backoff_ms"}, names},
		{"asset", []string{"installed_from", "archive_digest_sha256", "resolved_ref"}, text},
	} {
		expected := map[string]any{field.name: field.schema}
		if addSchemaPropertiesBySignature(baseline, field.signature, 0, []string{field.name}, expected, nil) == 0 {
			t.Fatalf("no historical response schemas for %s", field.name)
		}
	}

	request := func(path, method string) map[string]any {
		t.Helper()
		return nodeAt(t, baseline, "paths", path, method, "requestBody",
			"content", "application/json", "schema", "properties")
	}
	for _, agent := range []map[string]any{request("/api/agents", "post"), request("/api/agents/{name}", "put")} {
		nodeAt(t, agent, "agent", "properties")["remove_mcp_servers"] = names
	}
	request("/api/extensions/{name}", "put")["asset"] = text
	request("/api/extensions/update", "post")["asset"] = text

	forge := nodeAt(t, baseline, "paths", "/api/workspaces/{workspace_id}/worktrees/{worktree_id}/exit",
		"get", "responses", "200", "content", "application/json", "schema", "properties", "forge", "properties")
	forge["base_repository"] = text
	forge["head_owner"] = text
}

// addExtensionDependencyGuardFields approves the experimental dependency guard: operation errors gain dependents,
// extension payloads gain unmet_dependencies, the enablement request gains force, and removeExtension gains the
// force query flag after permanent plus the structured 409 body.
func addExtensionDependencyGuardFields(t *testing.T, baseline, current, components map[string]any) {
	t.Helper()
	fields := []struct {
		component string
		signature []string
		field     string
	}{
		{"ExtensionOperationErrorPayload", []string{"listed_digest", "declared_env", "input_id"}, "dependents"},
		{"ExtensionPayload", []string{"missing_env", "consecutive_failures", "restart_backoff_ms"},
			"unmet_dependencies"},
	}
	for _, target := range fields {
		source := components[target.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(
			baseline, target.signature, 0, []string{target.field}, source, components,
		) == 0 {
			t.Fatalf("approved %s.%s: no historical schemas found", target.component, target.field)
		}
	}
	oldPaths, newPaths := baseline["paths"].(map[string]any), current["paths"].(map[string]any)
	enablementBody := func(paths map[string]any) map[string]any {
		node := paths["/api/extensions/{name}/enablement"].(map[string]any)["put"].(map[string]any)
		for _, key := range []string{"requestBody", "content", "application/json", "schema"} {
			node = node[key].(map[string]any)
		}
		return node
	}
	newRequest := inlineSchemaRefs(enablementBody(newPaths), components).(map[string]any)
	force := newRequest["properties"].(map[string]any)["force"]
	if force == nil {
		t.Fatal("approved enablement force field: current request has no force property")
	}
	enablementBody(oldPaths)["properties"].(map[string]any)["force"] = force
	oldRemove := oldPaths["/api/extensions/{name}"].(map[string]any)["delete"].(map[string]any)
	newRemove := newPaths["/api/extensions/{name}"].(map[string]any)["delete"].(map[string]any)
	parameters := oldRemove["parameters"].([]any)
	afterPermanent := slices.IndexFunc(parameters, func(raw any) bool {
		return raw.(map[string]any)["name"] == "permanent"
	}) + 1
	if afterPermanent == 0 {
		t.Fatal("approved removeExtension force flag: historical operation has no permanent parameter")
	}
	currentParameters := newRemove["parameters"].([]any)
	if afterPermanent >= len(currentParameters) {
		t.Fatal("approved removeExtension force flag: current operation has no parameter after permanent")
	}
	currentForce := currentParameters[afterPermanent].(map[string]any)
	if required := currentForce["required"]; currentForce["name"] != "force" || currentForce["in"] != "query" ||
		(required != nil && required != false) {
		t.Fatalf("approved removeExtension force flag: want an optional force query parameter, got %v", currentForce)
	}
	oldRemove["parameters"] = slices.Insert(parameters, afterPermanent, any(map[string]any{
		"name": "force", "in": "query", "schema": map[string]any{"type": "boolean"},
	}))
	responseMedia := func(operation map[string]any, status string) map[string]any {
		response := operation["responses"].(map[string]any)[status].(map[string]any)
		return response["content"].(map[string]any)["application/json"].(map[string]any)
	}
	// Both new alternatives can also match the generic error schema, so these unions use anyOf.
	operationError := inlineSchemaRefs(components["ExtensionOperationErrorPayload"], components)
	genericError := inlineSchemaRefs(components["ErrorPayload"], components)
	conflict := responseMedia(oldRemove, "409")
	conflict["schema"] = map[string]any{"anyOf": []any{conflict["schema"], operationError}}
	oldPreview := oldPaths["/api/extensions/preview-install"].(map[string]any)["post"].(map[string]any)
	unprocessable := responseMedia(oldPreview, "422")
	unprocessable["schema"] = map[string]any{
		"anyOf": []any{genericError, operationError, unprocessable["schema"]},
	}
}

// addDaemonOSAndSettingsRevisionSchemas approves additive fields for #2154 (daemon OS
// reporting on /api/status and /api/status/identity) and #2135 (settings optimistic
// concurrency revision, expected_revision, and current_revision fields).
func addDaemonOSAndSettingsRevisionSchemas(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	oldPaths := baseline["paths"].(map[string]any)
	schemaProps := func(node map[string]any, keys ...string) map[string]any {
		cur := node
		for _, key := range keys {
			cur = cur[key].(map[string]any)
		}
		return cur
	}

	// #2154: daemon status and identity payloads gain optional os.
	for _, path := range []string{"/api/status", "/api/status/identity"} {
		props := schemaProps(
			oldPaths[path].(map[string]any),
			"get", "responses", "200", "content", "application/json", "schema",
			"properties", "daemon", "properties",
		)
		props["os"] = map[string]any{"type": "string"}
	}

	// #2135: error responses gain optional current_revision, window-manager conflict errors
	// gain code and current_revision, and settings apply/mutation payloads gain revision.
	targets := []struct {
		component string
		signature []string
		fields    []string
	}{
		{
			"ErrorPayload",
			[]string{"code", "current_turn_id", "details", "diagnostic", "error"},
			[]string{"current_revision"},
		},
		{
			"SettingsWindowManagerMutationError",
			[]string{"alias", "chord", "error", "message", "owner"},
			[]string{"code", "current_revision"},
		},
		{
			"SettingsApplyResponse",
			[]string{"active_config_hash", "active_generation", "apply_record_id", "write_target"},
			[]string{"revision", "warning_codes"},
		},
	}
	for _, target := range targets {
		source := components[target.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(
			baseline, target.signature, 0, target.fields, source, components,
		) == 0 {
			t.Fatalf("approved %s %v: no historical schemas found", target.component, target.fields)
		}
	}

	sectionPaths := []string{
		"/api/settings/attention",
		"/api/settings/automation",
		"/api/settings/cmd-palette",
		"/api/settings/general",
		"/api/settings/hooks-extensions",
		"/api/settings/marketplace",
		"/api/settings/observability",
		"/api/settings/persona",
		"/api/settings/roles",
		"/api/settings/shell",
		"/api/settings/skills",
		"/api/settings/window-manager",
	}
	for _, path := range sectionPaths {
		item := oldPaths[path].(map[string]any)
		getProps := schemaProps(
			item, "get", "responses", "200", "content", "application/json", "schema", "properties",
		)
		getProps["revision"] = map[string]any{"type": "string"}
		patchReqProps := schemaProps(
			item, "patch", "requestBody", "content", "application/json", "schema", "properties",
		)
		patchReqProps["expected_revision"] = map[string]any{"type": "string"}
	}
	for _, path := range []string{"/api/settings/cmd-palette", "/api/settings/window-manager"} {
		item := oldPaths[path].(map[string]any)
		patchProps := schemaProps(
			item, "patch", "responses", "200", "content", "application/json", "schema", "properties",
		)
		patchProps["revision"] = map[string]any{"type": "string"}
	}
	cmdPalettePatchResponses := schemaProps(
		oldPaths["/api/settings/cmd-palette"].(map[string]any), "patch", "responses",
	)
	cmdPalettePatchResponses["409"] = map[string]any{
		"description": specConflictingSettingsChangeDescription,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": inlineSchemaRefs(components["ErrorPayload"], components),
			},
		},
	}
}

func addSessionComputerMoveSchemas(t *testing.T, baseline, components map[string]any) {
	t.Helper()
	targets := []struct {
		component string
		signature []string
		fields    []string
		size      int
	}{
		{"RuntimeIdentityPayload", []string{"daemon", "schema_version"}, []string{"capabilities"}, 2},
		{
			"SessionPayload",
			[]string{"id", "agent_name", "attachable", "runtime", "state"},
			[]string{"computer_move", "computer_move_request"},
			0,
		},
		{
			"SessionDerivationPayload",
			[]string{"kind", "source_session_id", "seed", "first_prompt", "inherited_message_count"},
			[]string{"copy_omitted_count", "forked_from_moved"},
			0,
		},
		{
			"SessionDerivePreviewResponse",
			[]string{"cut", "message_count", "native_fork_possible", "source_message_count"},
			[]string{"branch", "code_source", "forked_from_moved", "move_note", "uncommitted_unavailable"},
			0,
		},
		{
			"SessionDerivedPayload",
			[]string{"child_session_id", "first_prompt", "replayed", "source_session_id"},
			[]string{"branch", "code_source", "forked_from_moved", "uncommitted_unavailable"},
			0,
		},
	}
	for _, target := range targets {
		source := components[target.component].(map[string]any)["properties"].(map[string]any)
		if addSchemaPropertiesBySignature(
			baseline,
			target.signature,
			target.size,
			target.fields,
			source,
			components,
		) == 0 {
			t.Fatalf("approved %s %v: no historical schemas found", target.component, target.fields)
		}
	}
	stops := []any{
		"completed", "owner_released", "user_canceled", "max_iterations", "loop_detected", "timeout",
		"budget_exceeded", "error", "agent_crashed", "hook_stopped", "shutdown",
	}
	lineage := []any{"", "provenance", "spawn", "continue", "fork", "recovery", "side"}
	for _, change := range []struct {
		field  string
		values []any
		add    string
	}{
		{"stop_reason", stops, "session_move"},
		{"kind", lineage, "move"},
	} {
		if addSessionMoveEnumMember(baseline, change.field, change.values, change.add) == 0 {
			t.Fatalf("approved %s enum addition: no historical schemas found", change.add)
		}
	}
}

func addSessionMoveEnumMember(value any, field string, values []any, member string) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSessionMoveEnumMember(child, field, values, member)
		}
	case map[string]any:
		for _, child := range node {
			count += addSessionMoveEnumMember(child, field, values, member)
		}
		properties, _ := node["properties"].(map[string]any)
		property, _ := properties[field].(map[string]any)
		if reflect.DeepEqual(property["enum"], values) {
			property["enum"] = append(slices.Clone(values), member)
			count++
		}
	}
	return count
}

func addSchemaPropertiesBySignature(
	value any, signature []string, size int, fields []string, source, components map[string]any,
) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSchemaPropertiesBySignature(child, signature, size, fields, source, components)
		}
	case map[string]any:
		for _, child := range node {
			count += addSchemaPropertiesBySignature(child, signature, size, fields, source, components)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || (size > 0 && len(properties) != size) ||
			slices.ContainsFunc(signature, func(key string) bool { return properties[key] == nil }) ||
			slices.ContainsFunc(fields, func(key string) bool { return source[key] == nil }) {
			return count
		}
		for _, field := range fields {
			properties[field] = inlineSchemaRefs(source[field], components)
		}
		count++
	}
	return count
}

func inlineSchemaRefs(value any, components map[string]any) any {
	switch node := value.(type) {
	case []any:
		items := make([]any, 0, len(node))
		for _, child := range node {
			items = append(items, inlineSchemaRefs(child, components))
		}
		return items
	case map[string]any:
		if reference, ok := node["$ref"].(string); ok {
			return inlineSchemaRefs(components[strings.TrimPrefix(reference, "#/components/schemas/")], components)
		}
		copied := make(map[string]any, len(node))
		for key, child := range node {
			copied[key] = inlineSchemaRefs(child, components)
		}
		return copied
	default:
		return value
	}
}

// Extension input status items gain the optional state string next to set and active.
func addExtensionInputStateField(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addExtensionInputStateField(child)
		}
	case map[string]any:
		for _, child := range node {
			count += addExtensionInputStateField(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if ok && len(properties) == 4 && properties["id"] != nil && properties["type"] != nil &&
			properties["set"] != nil && properties["active"] != nil {
			properties["state"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

// MCP reload failures include retry information. Tool errors can also include the target input schema.
func addMCPErrorFields(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addMCPErrorFields(child)
		}
	case map[string]any:
		for _, child := range node {
			count += addMCPErrorFields(child)
		}
		properties, _ := node["properties"].(map[string]any)
		toolError := properties["tool_id"] != nil && properties["reason_codes"] != nil &&
			properties["partial_result"] != nil
		if toolError {
			properties["input_schema"] = map[string]any{}
		}
		if toolError ||
			(properties["error"] != nil && properties["current_turn_id"] != nil && properties["unknown_keys"] != nil) {
			properties["retryable"] = map[string]any{"type": "boolean"}
			properties["client_message_id"] = map[string]any{"type": "string"}
			properties["provider_error"] = map[string]any{"type": "string"}
			count++
		}
	}
	return count
}

// ADR-002 removes the Gateway routes and the fields carrying its runtime state and consent.
func removeRetiredGatewaySchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	maps.DeleteFunc(paths, func(path string, _ any) bool { return strings.HasPrefix(path, "/api/gateway/") })
	for path, method := range map[string]string{
		"/api/extensions/update": "post",
		"/api/extensions/{name}": "put",
	} {
		operation := paths[path].(map[string]any)[method].(map[string]any)
		responses := operation["responses"].(map[string]any)
		conflict, ok := responses["409"].(map[string]any)
		if !ok || conflict["description"] != "Gateway confirmation required" {
			t.Fatalf("%s %s has unexpected historical conflict response: %v", method, path, conflict)
		}
		delete(responses, "409")
	}
	schemas := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	maps.DeleteFunc(schemas, func(name string, _ any) bool { return strings.HasPrefix(name, "Gateway") })
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				visit(child)
			}
		case map[string]any:
			if properties, ok := node["properties"].(map[string]any); ok {
				for _, field := range []string{
					"confirm_gateway_digest", "gateway", "gateway_confirmation_required", "gateway_requirement_digest",
				} {
					delete(properties, field)
					if required, ok := node["required"].([]any); ok {
						node["required"] = slices.DeleteFunc(required, func(name any) bool { return name == field })
					}
				}
				if properties["agents"] != nil && properties["fetched_digest"] != nil {
					delete(properties, "current_digest")
				}
			}
			for child := range maps.Values(node) {
				visit(child)
			}
		}
	}
	visit(baseline)
}

func baselineOperationSchema(
	t *testing.T,
	paths map[string]any,
	path string,
	method string,
	keys ...string,
) map[string]any {
	t.Helper()
	node := paths[path].(map[string]any)[method]
	for _, key := range keys {
		node = node.(map[string]any)[key]
	}
	return node.(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
}

func addMCPHotActivationSchemas(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	components := current["components"].(map[string]any)["schemas"].(map[string]any)
	sessionProperties := components["SessionPayload"].(map[string]any)["properties"].(map[string]any)
	serverProperties := components["SettingsMCPServerItemPayload"].(map[string]any)["properties"].(map[string]any)
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				visit(child)
			}
		case map[string]any:
			for _, child := range node {
				visit(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if len(properties) == 1 && properties["agent"] != nil {
				properties["warnings"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
				properties["warning_codes"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
			}
			if properties["approve_scope_escalation"] != nil && properties["approved_scopes"] != nil &&
				properties["mode"] != nil {
				properties["definition_digest"] = map[string]any{"type": "string"}
			}
			if properties["id"] != nil && properties["lineage"] != nil && properties["runtime"] != nil &&
				properties["queue"] != nil {
				properties["mcp_summary"] = sessionProperties["mcp_summary"]
			}
			if properties["auth_acp_method"] != nil && properties["runtime_provider"] != nil &&
				properties["session_env"] != nil {
				properties["runtime_mcp"] = map[string]any{"type": "string"}
			}
			if properties["transport"] != nil && properties["source_metadata"] != nil && properties["env_keys"] != nil {
				for _, name := range []string{"approval", "callable_in_sessions"} {
					if serverProperties[name] == nil {
						t.Fatalf("missing approved MCP field %s", name)
					}
					properties[name] = serverProperties[name]
				}
				node["required"] = append([]any{"approval", "callable_in_sessions"}, node["required"].([]any)...)
				// MCP redesign: the optional project file a server came from, for the Allow panel.
				if serverProperties["definition_source"] == nil {
					t.Fatal("missing approved MCP field definition_source")
				}
				properties["definition_source"] = serverProperties["definition_source"]
				// #1852 adds one optional boolean without changing the existing MCP server fields.
				properties["disabled"] = map[string]any{"type": "boolean"}
			}
		}
	}
	visit(baseline)
	baselineComponents := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	for _, name := range []string{"MCPSummary", "SettingsMCPApprovalStatePayload"} {
		if baselineComponents[name] != nil || components[name] == nil {
			t.Fatalf("unexpected historical or missing approved MCP schema %s", name)
		}
		baselineComponents[name] = components[name]
	}
}

// addSideChatLineageKind appends only the approved member, retaining historical enum order.
func addSideChatLineageKind(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addSideChatLineageKind(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addSideChatLineageKind(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok {
			return count
		}
		// Both public lineage and derivation carry a kind and a root/source identity.
		if properties["root_session_id"] == nil && properties["source_session_id"] == nil {
			return count
		}
		kind, ok := properties["kind"].(map[string]any)
		if !ok {
			return count
		}
		legacy := []any{"", "provenance", "spawn", "continue", "fork", "recovery"}
		if reflect.DeepEqual(kind["enum"], legacy) {
			kind["enum"] = append(legacy, "side")
			count++
		}
	}
	return count
}

// addAutomationLoopInputCommandSchema adds the optional input_command to every historical
// automation Loop target schema (the objects carrying inputs/input_mapping). The field stays
// optional, so stored jobs and triggers keep decoding unchanged.
func addAutomationLoopInputCommandSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAutomationLoopInputCommandSchema(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAutomationLoopInputCommandSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["inputs"] == nil || properties["input_mapping"] == nil ||
			properties["loop_name"] == nil {
			return count
		}
		if _, exists := properties["input_command"]; exists {
			return count
		}
		properties["input_command"] = map[string]any{"type": "string"}
		count++
	}
	return count
}

// addAutomationJobUpdateLoopInputCommandSchema adds the optional command-only update field to every
// historical automation job update request (the payload carrying prompt/schedule/task plus a
// loop_target, but none of the create-time scope fields).
func addAutomationJobUpdateLoopInputCommandSchema(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addAutomationJobUpdateLoopInputCommandSchema(child)
		}
	case map[string]any:
		for child := range maps.Values(node) {
			count += addAutomationJobUpdateLoopInputCommandSchema(child)
		}
		properties, ok := node["properties"].(map[string]any)
		if !ok || properties["loop_target"] == nil || properties["prompt"] == nil ||
			properties["schedule"] == nil || properties["task"] == nil ||
			properties["enabled"] == nil || properties["fire_limit"] == nil ||
			properties["scope"] != nil || properties["target_kind"] != nil {
			return count
		}
		if _, exists := properties["loop_input_command"]; exists {
			return count
		}
		properties["loop_input_command"] = map[string]any{"nullable": true, "type": "string"}
		count++
	}
	return count
}

// Each hook event enum gains the three credential events after permission.denied, and the family
// filter gains credential after permission.
func addCredentialHookEvents(t *testing.T, baseline map[string]any) {
	t.Helper()
	events := []any{
		string(hooks.HookCredentialRequested),
		string(hooks.HookCredentialDecided),
		string(hooks.HookCredentialUsed),
	}
	permission := any(string(hooks.HookEventFamilyPermission))
	contextFamily := any(string(hooks.HookEventFamilyContext))
	changes, families := 0, 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			values, _ := node["enum"].([]any)
			if index := slices.Index(values, any(string(hooks.HookPermissionDenied))); index >= 0 {
				node["enum"] = slices.Insert(values, index+1, events...)
				changes++
			}
			if index := slices.Index(values, permission); index >= 0 && slices.Contains(values, contextFamily) {
				node["enum"] = slices.Insert(values, index+1, any(string(hooks.HookEventFamilyCredential)))
				families++
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(baseline)
	if changes != 5 || families != 1 {
		t.Fatalf("approved credential hooks: updated %d event and %d family enums, want 5 and 1", changes, families)
	}
}

// The credential form replaces input and delivered_bytes only for a field reference.
func addCredentialSchemas(t *testing.T, baseline map[string]any) int {
	t.Helper()
	field := map[string]any{"pending_credential_count": map[string]any{"type": "integer"}}
	count := addSchemaPropertiesBySignature(
		baseline,
		[]string{"id", "agent_name", "attachable", "runtime", "state"},
		0,
		[]string{"pending_credential_count"},
		field,
		nil,
	)
	paths := baseline["paths"].(map[string]any)
	exec := paths[terminalPath+"/exec"].(map[string]any)["post"].(map[string]any)
	answer := paths[terminalPath+"/{id}/input-requests/{request_id}/answer"].(map[string]any)["post"].(map[string]any)
	schema := func(body any) map[string]any {
		return body.(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	}
	command := schema(exec["requestBody"])["properties"].(map[string]any)
	command["credentials"] = map[string]any{"type": "array", "items": map[string]any{
		"type": "object", "required": []any{"ref"}, "properties": map[string]any{
			"ref": map[string]any{
				"type": "string",
			},
			"env":    map[string]any{"type": "string"},
			"stdin":  map[string]any{"type": "boolean"},
			"prompt": map[string]any{"type": "boolean"},
		},
	}}
	input := schema(answer["requestBody"])
	response := schema(answer["responses"].(map[string]any)["200"])
	if !reflect.DeepEqual(input["required"], []any{"input"}) ||
		!reflect.DeepEqual(response["required"], []any{"delivered_bytes", "redacted"}) {
		t.Fatal("unexpected historical terminal answer contract")
	}
	delete(input, "required")
	props := input["properties"].(map[string]any)
	props["input"].(map[string]any)["nullable"] = true
	props["credential"] = map[string]any{
		"type":       "object",
		"nullable":   true,
		"required":   []any{"ref"},
		"properties": map[string]any{"ref": map[string]any{"type": "string"}},
	}
	response["required"] = []any{"redacted"}
	output := response["properties"].(map[string]any)
	output["delivered_bytes"].(map[string]any)["nullable"] = true
	output["delivered"] = map[string]any{"type": "boolean"}
	return count
}

// Provider quota wait adds optional quota_wait state and the provider_quota waiting_on member to session
// schemas, and the wait fields to subagent schemas. alwaysOnHardeningEnumValues approves the work-signal member.
func addProviderQuotaWaitSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	components := baseline["components"].(map[string]any)["schemas"].(map[string]any)
	if components["SessionQuotaWaitPayload"] != nil {
		t.Fatal("approved provider quota wait schema SessionQuotaWaitPayload already exists")
	}
	components["SessionQuotaWaitPayload"] = map[string]any{
		"type":     "object",
		"required": []any{"attempt", "message_waiting", "provider", "since", "state"},
		"properties": map[string]any{
			"attempt":         map[string]any{"type": "integer"},
			"message_waiting": map[string]any{"type": "boolean"},
			"provider":        map[string]any{"type": "string"},
			"since":           map[string]any{"type": "string", "format": "date-time"},
			"state": map[string]any{
				"type": "string",
				"enum": []any{"waiting", "resume_off", "continuing", "attempts_ended"},
			},
			"until": map[string]any{"type": "string", "format": "date-time", "nullable": true},
		},
	}
	quotaWaitField := map[string]any{
		"oneOf": []any{
			map[string]any{"$ref": "#/components/schemas/SessionQuotaWaitPayload"},
			map[string]any{"enum": []any{nil}, "nullable": true},
		},
	}
	counts := make(map[string]int)
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for child := range maps.Values(node) {
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["subagent_summary"] != nil && properties["waiting_on"] != nil {
				waitingOn := properties["waiting_on"].(map[string]any)
				if values, ok := waitingOn["enum"].([]any); ok && !slices.Contains(values, any("provider_quota")) {
					waitingOn["enum"] = append(values, "provider_quota")
				}
				properties["quota_wait"] = quotaWaitField
				counts["session"]++
			}
			if properties["subagent_id"] != nil && properties["work_state"] != nil {
				properties["waiting_for_quota"] = map[string]any{"type": "boolean"}
				properties["until"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
				counts["subagent"]++
			}
		}
	}
	walk(baseline)
	for _, name := range []string{"session", "subagent"} {
		if counts[name] == 0 {
			t.Fatalf("approved provider quota wait addition: no historical %s schemas", name)
		}
	}
}
