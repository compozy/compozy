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

// Exec and wait report cleanup independently from the command status. Later reads carry the same optional flags.
func addTerminalBackgroundCleanup(t *testing.T, baseline map[string]any) {
	t.Helper()
	cleanup := map[string]any{
		"description": "Include background process cleanup results on exit",
		"in":          "query", "name": "include_cleanup", "schema": map[string]any{"type": "boolean"},
	}
	for _, route := range [][2]string{
		{"", "get"}, {"", "post"}, {"/stream", "get"}, {"/{id}", "get"},
		{"/{id}", "delete"}, {"/{id}/wait", "post"}, {"/exec", "post"},
	} {
		operation := nodeAt(t, baseline, "paths", terminalPath+route[0], route[1])
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "profile"
		})
		if at < 0 {
			t.Fatalf("terminal cleanup query: %v has no profile selector", route)
		}
		operation["parameters"] = slices.Insert(slices.Clone(parameters), at, any(cleanup))
	}
	fields := []string{"background_processes_stopped", "background_cleanup_failed"}
	flags := map[string]any{
		"background_processes_stopped": map[string]any{"type": "boolean"},
		"background_cleanup_failed":    map[string]any{"type": "boolean"},
	}
	for _, response := range [][2]string{{"/exec", "200"}, {"/exec", "202"}, {"/{id}/wait", "200"}} {
		properties := nodeAt(t, baseline, "paths", terminalPath+response[0], "post", "responses", response[1],
			"content", "application/json", "schema", "properties")
		for _, field := range fields {
			if _, exists := properties[field]; exists {
				t.Fatalf("duplicate %s in %v", field, response)
			}
			properties[field] = flags[field]
		}
	}
	count := addSchemaPropertiesBySignature(baseline, []string{"at", "cause", "code", "signal"}, 4,
		fields, flags, nil)
	if count != 5 {
		t.Fatalf("found %d historical terminal exit schemas, want 5", count)
	}
}

func addTerminalRuns(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	for _, code := range []string{"terminal_run_changed", "terminal_running", "run_again_unavailable", "restartable_command_has_secret", "restartable_stdin_credential"} {
		if addTerminalErrorCode(baseline, code) == 0 {
			t.Fatalf("no historical terminal error enum for %s", code)
		}
	}
	for _, route := range [][2]string{{"", "get"}, {"", "post"}, {"/stream", "get"}, {"/{id}", "get"}} {
		addOptionalQueryFlag(t, baseline, current, terminalPath+route[0], route[1], "include_context", "include_run")
	}
	path := terminalPath + "/{id}/read"
	addOptionalQueryFlag(t, baseline, current, path, "get", "id", "include_run")
	read := nodeAt(t, baseline, "paths", path, "get")
	read["parameters"] = slices.Insert(read["parameters"].([]any), 3, any(map[string]any{
		"in": "query", "name": "run", "schema": map[string]any{"type": "integer", "format": "int32"},
	}))
	run := map[string]any{"type": "integer"}
	fields := nodeAt(t, read, "responses", "200", "content", "application/json", "schema", "properties")
	fields["run"], fields["ended"] = run, map[string]any{"type": "boolean"}
	for _, route := range [][2]string{{"/{id}", "delete"}, {"/{id}/signal", "post"}, {"/{id}/wait", "post"}} {
		op := nodeAt(t, baseline, "paths", terminalPath+route[0], route[1])
		nodeAt(t, op, "requestBody", "content", "application/json", "schema", "properties")["run"] = run
	}
	details := map[string]any{"run": run, "reason": map[string]any{"type": "string"}}
	if addSchemaPropertiesBySignature(baseline, []string{"action", "current", "max", "mode", "path", "platform"},
		6, []string{"run", "reason"}, details, nil) == 0 {
		t.Fatal("no historical terminal error details")
	}
	text := map[string]any{"type": "string"}
	flag := map[string]any{"type": "boolean"}
	exec := nodeAt(
		t,
		baseline,
		"paths",
		terminalPath+"/exec",
		"post",
		"requestBody",
		"content",
		"application/json",
		"schema",
		"properties",
	)
	exec["restartable"] = flag
	exec["ready"] = map[string]any{
		"type":       "object",
		"nullable":   true,
		"properties": map[string]any{"port": run, "pattern": text},
	}
	row := map[string]any{
		"run": run,
		"relaunch": map[string]any{
			"type":       "object",
			"nullable":   true,
			"properties": map[string]any{"state": text, "port": run, "reason": text, "process": text},
			"required":   []any{"state"},
		},
		"restartable": map[string]any{"type": "boolean", "nullable": true},
		"ended": map[string]any{
			"type": "object", "nullable": true,
			"properties": map[string]any{
				"at":                  map[string]any{"type": "string", "format": "date-time"},
				"reason":              text,
				"command":             text,
				"output":              text,
				"can_run_again":       flag,
				"clipped":             flag,
				"not_runnable_reason": text,
			},
			"required": []any{"at", "can_run_again", "command", "output", "reason"},
		},
	}
	if addSchemaPropertiesBySignature(baseline, []string{"bound_run", "viewers"}, 0,
		[]string{"run", "restartable", "ended", "relaunch"}, row, nil) == 0 {
		t.Fatal("no historical terminal rows")
	}
}

func TestTerminalOpenAPIPublicWireContract(t *testing.T) {
	t.Parallel()

	t.Run("Should offer optional cleanup details only on operations that return exits", func(t *testing.T) {
		t.Parallel()
		want := []string{
			"createTerminal", "deleteTerminal", "execTerminal", "getTerminal", "listTerminals",
			"listTerminalsAggregate", "streamTerminalCatalog", "streamTerminalsAggregate", "waitTerminal",
		}
		var got []string
		for _, operation := range Operations() {
			for _, parameter := range operation.Parameters {
				if parameter.Name == "include_cleanup" {
					if parameter.In != "query" || parameter.Required {
						t.Fatalf("%s cleanup parameter = %+v, want optional query", operation.OperationID, parameter)
					}
					got = append(got, operation.OperationID)
				}
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("terminal cleanup operations = %v, want %v", got, want)
		}
	})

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
			{name: "run again", path: terminalPath + "/{id}/run-again", required: []string{"run"}},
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
		props["save_output"] = map[string]any{"type": "boolean", "nullable": true}
		props["relaunch"] = map[string]any{"type": "boolean", "nullable": true}
	}
}

// addTerminalOwnershipContext declares the approved opt-in terminal context: every addition is an
// optional query parameter or an optional response field. No historical field becomes required.
func addTerminalOwnershipContext(t *testing.T, baseline map[string]any) {
	t.Helper()
	optionalString := map[string]any{"type": "string"}
	optionalBool := map[string]any{"type": "boolean"}
	context := map[string]any{
		"description": "Include the owner session, the foreground program and the input request source",
		"in":          "query", "name": "include_context", "schema": optionalBool,
	}
	owner := map[string]any{
		"description": "Session in this workspace and profile that owns the terminal",
		"in":          "query", "name": "session_id", "schema": optionalString,
	}
	for _, addition := range []struct {
		path, method string
		parameters   []any
	}{
		{path: terminalPath, method: "get", parameters: []any{context}},
		{path: terminalPath, method: "post", parameters: []any{owner, context}},
		{path: terminalPath + "/stream", method: "get", parameters: []any{context}},
		{path: terminalPath + "/input-requests", method: "get", parameters: []any{context}},
		{path: terminalPath + "/{id}", method: "get", parameters: []any{context}},
		{path: terminalPath + "/{id}/read", method: "get", parameters: []any{context}},
		{path: terminalPath + "/{id}/wait", method: "post", parameters: []any{context}},
	} {
		operation := nodeAt(t, baseline, "paths", addition.path, addition.method)
		parameters := operation["parameters"].([]any)
		at := slices.IndexFunc(parameters, func(parameter any) bool {
			return parameter.(map[string]any)["name"] == "profile"
		})
		if at < 0 {
			t.Fatalf("approved terminal context: %s %s has no profile selector", addition.method, addition.path)
		}
		operation["parameters"] = slices.Insert(slices.Clone(parameters), at, addition.parameters...)
	}

	actorKinds := []any{"human", "agent", "remote_agent", "system"}
	journal := nodeAt(t, baseline, "paths", terminalPath+"/journal", "get")
	for _, raw := range journal["parameters"].([]any) {
		if parameter := raw.(map[string]any); parameter["name"] == "actor" {
			nodeAt(t, parameter, "schema")["enum"] = actorKinds
		}
	}
	entry := nodeAt(
		t,
		journal,
		"responses",
		"200",
		"content",
		"application/json",
		"schema",
		"properties",
		"entries",
		"items",
		"properties",
	)
	nodeAt(t, entry, "approval")["enum"] = []any{
		"approved_once", "approved_always", "approved_on_source", "allowlisted", "human", "none",
	}
	actor := nodeAt(t, entry, "actor", "properties")
	actor["computer_id"], actor["computer_name"] = optionalString, optionalString
	nodeAt(t, actor, "kind")["enum"] = actorKinds
	inputs := nodeAt(
		t,
		baseline,
		"paths",
		terminalPath+"/input-requests",
		"get",
		"responses",
		"200",
		"content",
		"application/json",
		"schema",
		"properties",
	)
	for _, list := range []string{"pending", "resolved"} {
		fields := nodeAt(t, inputs, list, "items", "properties")
		nodeAt(t, fields, "requester", "properties", "kind")["enum"] = actorKinds
		if list == "resolved" {
			nodeAt(t, fields, "resolved_by", "properties", "kind")["enum"] = actorKinds
		}
	}
	// Terminal rows are identified by the run binding that sits beside the viewer count.
	rows := walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["bound_run"] == nil || properties["viewers"] == nil {
			return 0
		}
		properties["owner"] = map[string]any{
			"type": "object", "nullable": true,
			"properties": map[string]any{
				"home_session_id": optionalString,
				"opened_by":       map[string]any{"type": "string", "enum": actorKinds},
				"remote": map[string]any{"type": "object", "nullable": true, "properties": map[string]any{
					"computer_id":   optionalString,
					"computer_name": optionalString,
					"agent_name":    optionalString,
					"session_id":    optionalString,
					"title":         optionalString,
				}},
				"session_id": optionalString,
			},
			"required": []any{"home_session_id", "opened_by", "session_id"},
		}
		properties["foreground"] = map[string]any{
			"type": "object", "nullable": true,
			"properties": map[string]any{
				"command":    optionalString,
				"started_at": map[string]any{"type": "string", "format": "date-time"},
			},
			"required": []any{"command", "started_at"},
		}
		return 1
	})
	if rows == 0 {
		t.Fatal("approved terminal context: no historical terminal rows found")
	}
	requests := walkSchemaProperties(baseline, func(properties map[string]any) int {
		if properties["prompt_excerpt"] == nil || properties["terminal_id"] == nil || properties["requester"] == nil {
			return 0
		}
		properties["expires_at"] = map[string]any{"type": "string", "format": "date-time", "nullable": true}
		properties["home_session_id"] = optionalString
		properties["session_id"] = optionalString
		properties["source"] = map[string]any{"type": "string", "enum": []any{"agent", "detected"}}
		return 1
	})
	if requests == 0 {
		t.Fatal("approved terminal context: no historical pending input requests found")
	}

	for _, response := range [][3]string{
		{terminalPath + "/{id}/read", "get", "200"},
		{terminalPath + "/{id}/wait", "post", "200"},
		{terminalPath + "/exec", "post", "200"},
		{terminalPath + "/exec", "post", "202"},
	} {
		nodeAt(t, baseline, "paths", response[0], response[1], "responses", response[2],
			"content", "application/json", "schema", "properties")["input_pending"] = optionalBool
	}

	general := nodeAt(t, baseline, "paths", "/api/settings/general")
	for _, schema := range []map[string]any{
		nodeAt(t, general, "get", "responses", "200", "content", "application/json", "schema"),
		nodeAt(t, general, "patch", "requestBody", "content", "application/json", "schema"),
	} {
		nodeAt(t, schema, "properties", "config", "properties", "terminal", "properties")["agent_idle_ttl"] =
			optionalString
	}
}
