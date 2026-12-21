package spec

import (
	"slices"
	"testing"
)

// The compatibility baseline admits only the new optional header on these two operations.
func addTerminalClientPartitionHeader(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	for _, path := range []string{terminalPath, terminalPath + "/{id}/attach-ticket"} {
		operation := paths[path].(map[string]any)["post"].(map[string]any)
		parameters := operation["parameters"].([]any)
		last := len(parameters) - 1
		if parameters[last].(map[string]any)["name"] != "profile" {
			t.Fatalf("terminal partition addition: %s must end with the profile selector", path)
		}
		operation["parameters"] = slices.Concat(parameters[:last], []any{map[string]any{
			"in": "header", "name": "X-Compozy-Client-Workspace", "schema": map[string]any{"type": "string"},
		}}, parameters[last:])
	}
}

// The compatibility baseline admits only the optional WebSocket resume cursor on the terminal catalog stream.
func addTerminalCatalogStreamCursor(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	cursor := map[string]any{
		"description": "Resume cursor when Last-Event-ID cannot be set; the header takes precedence",
		"in":          "query", "name": "last_event_id", "schema": map[string]any{"type": "string"},
	}
	// The All-projects aggregate stream postdates the baseline, so only the workspace stream is amended.
	operation := paths[terminalPath+"/stream"].(map[string]any)["get"].(map[string]any)
	parameters := operation["parameters"].([]any)
	at := slices.IndexFunc(parameters, func(parameter any) bool {
		return parameter.(map[string]any)["name"] == "Last-Event-ID"
	})
	if at < 0 {
		t.Fatal("terminal catalog cursor addition: the workspace stream has no Last-Event-ID header")
	}
	operation["parameters"] = slices.Concat(parameters[:at+1], []any{cursor}, parameters[at+1:])
}

func addTerminalScreenModes(t *testing.T, baseline map[string]any) {
	t.Helper()
	op := nodeAt(t, baseline, "paths", terminalPath+"/{id}/read", "get")
	params := op["parameters"].([]any)
	last := len(params) - 1
	if params[last].(map[string]any)["name"] != "profile" {
		t.Fatal("expected the terminal read profile selector last")
	}
	op["parameters"] = slices.Concat(params[:last], []any{map[string]any{
		"in": "query", "name": "include_modes", "schema": map[string]any{"type": "boolean"},
	}}, params[last:])
	properties := nodeAt(t, op, "responses", "200", "content", "application/json", "schema", "properties")
	if _, exists := properties["mode_preamble"]; exists {
		t.Fatal("terminal read already has mode_preamble in historical baseline")
	}
	properties["mode_preamble"] = map[string]any{"type": "string"}
}

func TestTerminalOpenAPIPublicWireContract(t *testing.T) {
	t.Parallel()

	t.Run("Should publish the optional browser identity headers on create and attach ticket", func(t *testing.T) {
		t.Parallel()

		operationIDs := map[string]struct{}{
			"createTerminal":           {},
			"mintTerminalAttachTicket": {},
		}
		for _, header := range []string{"X-Compozy-Client-Token", "X-Compozy-Client-Workspace"} {
			seen := make(map[string]struct{}, len(operationIDs))
			for _, operation := range Operations() {
				if _, ok := operationIDs[operation.OperationID]; !ok {
					continue
				}
				for _, parameter := range operation.Parameters {
					if parameter.Name == header && parameter.In == "header" && !parameter.Required {
						seen[operation.OperationID] = struct{}{}
					}
				}
			}
			if len(seen) != len(operationIDs) {
				t.Fatalf("terminal browser identity header %s found = %v, want %v", header, seen, operationIDs)
			}
		}
	})

	t.Run("Should publish exact terminal request required property sets", func(t *testing.T) {
		t.Parallel()

		doc := sharedSpecDocument(t)
		testCases := []struct {
			name     string
			path     string
			required []string
		}{
			{name: "create", path: terminalPath, required: []string{}},
			{name: "attach ticket", path: terminalPath + "/{id}/attach-ticket", required: []string{"mode"}},
			{name: "exec", path: terminalPath + "/exec", required: []string{"command"}},
			{name: "wait", path: terminalPath + "/{id}/wait", required: []string{"until"}},
		}
		for _, testCase := range testCases {
			t.Run("Should match "+testCase.name, func(t *testing.T) {
				t.Parallel()
				path := doc.Paths.Value(testCase.path)
				if path == nil || path.Post == nil {
					t.Fatalf("POST %s operation is missing", testCase.path)
				}
				schema := jsonRequestSchema(t, path.Post)
				if !slices.Equal(schema.Required, testCase.required) {
					t.Fatalf("POST %s required = %v, want %v", testCase.path, schema.Required, testCase.required)
				}
			})
		}
	})
}

func assertTerminalJournalOutputSchema(t *testing.T, components map[string]any) {
	t.Helper()
	// This read postdates the baseline. Pin its payload without changing any historical row.
	output := nodeAt(t, components, "TerminalJournalOutputResponse")
	required, _ := output["required"].([]any)
	for field, kind := range map[string]string{"command_id": "string", "content": "string", "untrusted": "boolean"} {
		if nodeAt(t, output, "properties", field)["type"] != kind || !slices.Contains(required, any(field)) {
			t.Fatalf("terminal journal output %s must be a required %s", field, kind)
		}
	}
}

func addTerminalAppearance(t *testing.T, baseline map[string]any) {
	t.Helper()
	// The historical document inlines both the GET and PATCH terminal schemas.
	item := nodeAt(t, baseline, "paths", "/api/settings/general")
	get := nodeAt(t, item, "get", "responses", "200", "content", "application/json", "schema")
	patch := nodeAt(t, item, "patch", "requestBody", "content", "application/json", "schema")
	appearance := map[string]any{
		"type": "object", "nullable": true,
		"properties": map[string]any{
			"cursor_style":           map[string]any{"type": "string"},
			"cursor_blink":           map[string]any{"type": "boolean"},
			"scrollback_lines":       map[string]any{"type": "integer"},
			"minimum_contrast_ratio": map[string]any{"type": "number", "format": "double"},
		},
		"required": []any{"cursor_blink", "cursor_style", "minimum_contrast_ratio", "scrollback_lines"},
	}
	for _, schema := range []map[string]any{get, patch} {
		props := nodeAt(t, schema, "properties", "config", "properties", "terminal", "properties")
		if _, present := props["appearance"]; present {
			t.Fatal("terminal appearance already exists in the historical baseline")
		}
		props["appearance"] = appearance
	}
}
