package spec

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// Match the exact component when the historical document inlines a response.
var agentReachFields = map[string][]string{
	"PendingInteractionPayload": {
		"agent", "place", "action", "action_complete", "action_hidden_fields", "resolver", "resource",
	},
	"SessionReplySent":        {"sender_agent_name", "sender_computer_id", "sender_computer_name"},
	"AgentSessionPayload":     {"started_by"},
	"SessionPayload":          {"started_by"},
	"SessionMonitorPayload":   {"computer_id"},
	"SessionPermissionPolicy": {"workspace_paths_mode"},
	"Computer":                {"device_kind", "model"},
	"LocalComputer":           {"device_kind", "model", "id", "name", "platform", "version"},
	"ToolInvokeRequest":       {"computer_proof", "remote_caller"},
}

var agentLookFields = map[string][]string{
	"AgentInstancePayload":    {"resolved_appearance"},
	"AgentPayload":            {"appearance", "resolved_appearance"},
	"CreateAgentPayload":      {"appearance", "resolved_appearance"},
	"DuplicateAgentOverrides": {"appearance"},
	"SessionAgentChoice":      {"appearance"},
	"MobileAgentOption":       {"appearance"},
}

func agentLookProperties() map[string]any {
	return map[string]any{
		"character": map[string]any{"type": "string"},
		"body": map[string]any{
			"type":     "object",
			"required": []any{"id"},
			"properties": map[string]any{
				"id":    map[string]any{"type": "string"},
				"color": map[string]any{"type": "string"},
			},
		},
	}
}

func assertAgentReachDocument(t *testing.T, doc *openapi3.T) {
	t.Helper()
	for ref, fields := range agentReachFields {
		schema := componentSchema(t, doc, ref)
		assertNotRequired(t, schema, fields...)
		for _, field := range fields {
			property := propertySchema(t, schema, field)
			switch field {
			case "place", "action":
				if !property.Type.Is("object") {
					t.Fatalf("%s.%s must be an object", ref, field)
				}
				if field == "place" &&
					(property.AdditionalProperties.Schema == nil || !property.AdditionalProperties.Schema.Value.Type.Is("string")) {
					t.Fatal("a pending place must contain string identifiers and names")
				}
			case "action_complete":
				if !property.Type.Is("boolean") {
					t.Fatalf("%s.%s must be a boolean", ref, field)
				}
			case "action_hidden_fields":
				if !property.Type.Is("array") || !property.Items.Value.Type.Is("string") {
					t.Fatalf("%s.%s must be a list of strings", ref, field)
				}
			case "started_by", "remote_caller", "resolver":
				target := map[string]string{
					"started_by": "SessionStartedBy", "remote_caller": "RemoteCaller", "resolver": "InteractionResolver",
				}[field]
				alternatives := schema.Properties[field].Value.OneOf
				if !property.Nullable || len(alternatives) != 2 ||
					alternatives[0].Ref != "#/components/schemas/"+target {
					t.Fatalf("%s.%s must reference nullable %s", ref, field, target)
				}
			default:
				if !property.Type.Is("string") {
					t.Fatalf("%s.%s must be a string", ref, field)
				}
			}
		}
	}
	for ref, fields := range agentLookFields {
		schema := componentSchema(t, doc, ref)
		for _, field := range fields {
			look := propertySchema(t, schema, field)
			want := map[string]any{
				"type": "object", "additionalProperties": map[string]any{}, "properties": agentLookProperties(),
			}
			if got := schemaJSON(look); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s.%s = %v, want %v", ref, field, got, want)
			}
		}
	}

	approval := componentSchema(t, doc, "ApproveSessionRequest")
	assertEnumValues(
		t,
		propertySchema(t, approval, "decision"),
		"allow-once",
		"allow-session",
		"allow-always",
		"reject-once",
		"reject-always",
	)
	assertSessionMessagesDocument(t, doc)
	assertRemoteRepliesDocument(t, doc)
}

func assertSessionMessagesDocument(t *testing.T, doc *openapi3.T) {
	t.Helper()
	list := operationFor(t, doc, "/api/sessions/messages", http.MethodGet)
	if list.OperationID != "listSessionMessages" ||
		!reflect.DeepEqual(list.Extensions["x-compozy-transports"], []Transport{TransportHTTP, TransportUDS}) {
		t.Fatal("listSessionMessages must support HTTP and UDS")
	}
	parameters := []string{"workspace_id", "all_workspaces", "since", "limit", "cursor", "profile", "all_profiles"}
	for _, name := range parameters {
		assertParameter(t, list, name, specParameterInQuery, false)
	}
	page := jsonResponseSchema(t, list, http.StatusOK)
	assertRequired(t, page, "messages", "next_cursor")
	items := propertySchema(t, page, "messages").Items
	if items == nil || items.Value == nil || items.Ref != "#/components/schemas/SessionMessagePayload" {
		t.Fatal("session messages must use the catalog receipt schema")
	}
	assertRequired(t, items.Value, "id", "kind", "created_at", "from", "to")
	assertEnumValues(t, propertySchema(t, items.Value, "kind"), "message", "answer", "file")
	if propertySchema(t, items.Value, "id").Pattern != "^rcpt_[0-9a-f]{32}$" || len(items.Value.Properties) != 5 {
		t.Fatal("a delivery must contain only its receipt ID, kind, time, sender and receiver")
	}
}

func assertRemoteRepliesDocument(t *testing.T, doc *openapi3.T) {
	t.Helper()
	reach := operationFor(t, doc, "/api/remote/agent-reach", http.MethodGet)
	assertRemoteAgentOperation(t, reach, "getAgentReach")
	assertRequired(t, jsonResponseSchema(t, reach, http.StatusOK), "nonce", "protocol")
	for _, route := range []struct {
		path, id      string
		input, output []string
	}{
		{"/api/remote/replies/poll", "pollRemoteReplies", []string{"nonce", "cursors"}, []string{"closed", "replies"}},
		{"/api/remote/replies/find", "findRemoteReply", []string{"nonce", "request_id"}, []string{"found"}},
		{"/api/remote/replies/ack", "ackRemoteReply", []string{"nonce", "watch_id", "revision"}, nil},
	} {
		op := operationFor(t, doc, route.path, http.MethodPost)
		assertRemoteAgentOperation(t, op, route.id)
		request := jsonRequestSchema(t, op)
		assertRequired(t, request, "request")
		assertNotRequired(t, request, "computer_proof")
		if !propertySchema(t, request, "computer_proof").Type.Is("string") {
			t.Fatalf("%s computer_proof must be a string", route.path)
		}
		assertRequired(t, propertySchema(t, request, "request"), route.input...)
		if route.output == nil {
			assertResponseStatus(t, op, http.StatusNoContent)
			continue
		}
		assertRequired(t, jsonResponseSchema(t, op, http.StatusOK), route.output...)
	}
}

func assertRemoteAgentOperation(t *testing.T, op *openapi3.Operation, id string) {
	t.Helper()
	transports := op.Extensions["x-compozy-transports"]
	if op.OperationID != id || !reflect.DeepEqual(transports, []Transport{TransportHTTP}) {
		t.Fatalf("expected HTTP-only operation %s, got %s with %v", id, op.OperationID, transports)
	}
}
