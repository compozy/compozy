package spec

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func addComputerDistributionSchemas(t *testing.T, baseline, current map[string]any) {
	t.Helper()
	assertProjectPeerFields(t, current)
	assertSubagentDistributionSetting(t, current)
	text := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	stringList := map[string]any{"type": "array", "items": text}
	createBody := nodeAt(t, baseline, "paths", specSessionsPath, "post", "requestBody")
	create := nodeAt(t, createBody, "content", "application/json", "schema", "properties")
	create["placed"] = nullableSwarmComponent("SessionPlacementInput")
	create["placement_runtime"] = nullableSwarmComponent("PlacementRuntime")
	create["reservation_id"] = text

	if walkSchemaProperties(baseline, func(fields map[string]any) int {
		if fields["id"] == nil || fields["agent_name"] == nil || fields["attachable"] == nil ||
			fields["runtime"] == nil || fields["state"] == nil || fields["placement"] != nil {
			return 0
		}
		fields["placement"] = nullableSwarmComponent("SessionPlacement")
		return 1
	}) == 0 {
		t.Fatal("no historical session payloads for placement")
	}
	if walkSchemaProperties(baseline, func(fields map[string]any) int {
		if fields["subagent_id"] == nil || fields["work_state"] == nil || fields["file_return"] != nil {
			return 0
		}
		fields["file_return"] = nullableSwarmComponent("SubagentFileReturnPayload")
		fields["hints"] = stringList
		fields["placement"] = nullableSwarmComponent("SubagentPlacementPayload")
		fields["computer"] = nullableSwarmComponent("SubagentComputerPayload")
		fields["code_return"] = nullableSwarmComponent("SubagentCodeReturnPayload")
		return 1
	}) == 0 {
		t.Fatal("no historical subagent payloads for file return and hints")
	}

	components := nodeAt(t, baseline, "components", "schemas")
	components["PlacementRuntime"] = swarmObjectSchema(map[string]any{"model": text, "provider": text})
	components["SessionPlacementInput"] = swarmObjectSchema(map[string]any{
		"from_computer": text, "limit": integer, "occupied": integer, "reason": text,
	})
	components["SessionPlacement"] = map[string]any{
		"type": "object", "required": []any{"from_computer", "limit", "message", "occupied", "reason"},
		"properties": map[string]any{
			"cause": text, "fetch_warning": text, "from_computer": text, "from_computer_id": text, "limit": integer,
			"message": text, "occupied": integer, "reason": text, "starting_commit": text,
		},
	}
	components["SubagentPlacementPayload"] = swarmObjectSchema(map[string]any{"reason": text, "message": text})
	components["SubagentAbsentPayload"] = swarmObjectSchema(
		map[string]any{
			"skills":            stringList,
			"skills_total":      integer,
			"mcp_servers":       stringList,
			"mcp_servers_total": integer,
		},
	)
	components["SubagentFailurePayload"] = map[string]any{
		"type": "object", "required": []any{"code"},
		"properties": map[string]any{"code": text, "name": text},
	}
	components["SubagentComputerPayload"] = map[string]any{
		"type":     "object",
		"required": []any{"cancel", "connection", "id", "last_contact_at", "name", "start", "waiting_for"},
		"properties": map[string]any{
			"id":              text,
			"name":            text,
			"session_id":      text,
			"workspace_id":    text,
			"connection":      text,
			"start":           text,
			"cancel":          text,
			"waiting_for":     map[string]any{"type": "string", "nullable": true},
			"account_label":   text,
			"last_contact_at": text,
			"absent":          nullableSwarmComponent("SubagentAbsentPayload"),
			"failure":         nullableSwarmComponent("SubagentFailurePayload"),
		},
	}
	components["SubagentCodeReturnPayload"] = map[string]any{
		"type":     "object",
		"required": []any{"changed_files_total", "commits", "merge", "state", "uncommitted_files"},
		"properties": map[string]any{
			"state":               text,
			"ref":                 text,
			"base_sha":            text,
			"head_sha":            text,
			"commits":             integer,
			"changed_files":       stringList,
			"changed_files_total": integer,
			"uncommitted_files":   integer,
			"merge":               text,
			"expires_at":          map[string]any{"type": "string", "format": "date-time", "nullable": true},
		},
	}
	components["SubagentSkippedFilePayload"] = swarmObjectSchema(map[string]any{"path": text, "reason": text})
	components["SubagentFileReturnPayload"] = map[string]any{
		"type": "object", "required": []any{"bytes", "files_total", "state"},
		"properties": map[string]any{
			"bytes":      map[string]any{"type": "integer", "format": "int64"},
			"expires_at": map[string]any{"type": "string", "format": "date-time", "nullable": true},
			"files":      stringList, "files_total": integer, "path": text, "state": text,
			"skipped": map[string]any{
				"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SubagentSkippedFilePayload"},
			},
		},
	}

	// Both operations postdate the compressed baseline. Pin their released fields with the additions.
	paths := nodeAt(t, current, "paths")
	const placementPath = "/api/computers/placement"
	preview := nodeAt(t, paths, placementPath, "post")
	params, ok := preview["parameters"].([]any)
	if !ok || len(params) != 1 {
		t.Fatalf("placement preview parameters = %#v", preview["parameters"])
	}
	profile, _ := params[0].(map[string]any)
	param := maps.Clone(profile)
	delete(param, "description")
	if !reflect.DeepEqual(param, map[string]any{"name": "profile", "in": "query", "schema": text}) {
		t.Fatalf("expected an optional profile query string, got %#v", param)
	}
	for _, binding := range []struct {
		name string
		keys []string
	}{
		{"ComputerPlacementRequest", []string{placementPath, "post", "requestBody"}},
		{"ComputerPlacementResponse", []string{placementPath, "post", "responses", "200"}},
		{"HostResourcesResponse", []string{"/api/host/resources", "get", "responses", "200"}},
	} {
		body := nodeAt(t, paths, binding.keys...)
		schema := nodeAt(t, body, "content", "application/json", "schema")
		if schema["$ref"] != "#/components/schemas/"+binding.name {
			t.Fatalf("expected %s at %v, got %v", binding.name, binding.keys, schema["$ref"])
		}
	}
	components["ComputerPlacementRequest"] = map[string]any{
		"type": "object", "required": []any{"workspace"},
		"properties": map[string]any{
			"workspace": text, "project_computer_id": text, "agent_name": text, "folder_id": text,
			"parent_session_id": text, "worktree": text, "new_worktree": nodeAt(t, create, "new_worktree"),
			"placement_runtime": nullableSwarmComponent("PlacementRuntime"),
		},
	}
	components["PlacementAgents"] = swarmObjectSchema(map[string]any{"limit": integer, "occupied": integer})
	components["ComputerPlacementCandidate"] = swarmObjectSchema(map[string]any{
		"agents": nullableSwarmComponent("PlacementAgents"), "computer_id": text, "name": text,
		"preference": integer, "state": text,
	})
	components["ComputerPlacementResponse"] = swarmObjectSchema(map[string]any{
		"computer_id": text, "name": text, "workspace_id": text, "message": text, "reason": text,
		"candidates": map[string]any{
			"type": "array", "items": map[string]any{"$ref": "#/components/schemas/ComputerPlacementCandidate"},
		},
	})
	// Add cause after swarmObjectSchema computes the required fields. It is optional in both directions.
	for _, name := range []string{"ComputerPlacementResponse", "SessionPlacementInput", "SubagentPlacementPayload"} {
		nodeAt(t, components, name, "properties")["cause"] = text
	}
	byteCount := map[string]any{"type": "integer", "format": "uint64", "minimum": float64(0), "nullable": true}
	components["HostAgentSlots"] = swarmObjectSchema(map[string]any{
		"limit": integer, "limit_source": text, "occupied": integer,
	})
	components["HostResourcesResponse"] = swarmObjectSchema(map[string]any{
		"agents":         map[string]any{"$ref": "#/components/schemas/HostAgentSlots"},
		"cpu_count":      integer,
		"cpu_util":       map[string]any{"type": "number", "format": "double", "nullable": true},
		"disk_available": byteCount, "mem_available": byteCount, "mem_total": byteCount,
		"on_battery": map[string]any{"type": "boolean", "nullable": true},
		"sampled_at": map[string]any{"type": "string", "format": "date-time"},
	})
}

// The peer operation arrived after the frozen schemas. Its two additions must stay optional.
func assertProjectPeerFields(t *testing.T, current map[string]any) {
	t.Helper()
	for _, field := range []struct {
		name, key string
		schema    map[string]any
	}{
		{"AddProjectRequest", "report_created", map[string]any{"type": "boolean"}},
		{"ComputerMoveProject", "created", map[string]any{"type": "boolean", "nullable": true}},
	} {
		component := nodeAt(t, current, "components", "schemas", field.name)
		if got := nodeAt(t, component, "properties", field.key); !reflect.DeepEqual(got, field.schema) {
			t.Fatalf("%s.%s = %v", field.name, field.key, got)
		}
		for _, name := range component["required"].([]any) {
			if name == field.key {
				t.Fatalf("%s.%s must stay optional", field.name, field.key)
			}
		}
	}
}

// The local computer setting postdates the frozen schemas. Reads always report it. A change can omit it.
func assertSubagentDistributionSetting(t *testing.T, current map[string]any) {
	t.Helper()
	const key = "distribute_subagents"
	for _, field := range []struct {
		name     string
		schema   map[string]any
		required bool
	}{
		{"LocalComputer", map[string]any{"type": "boolean"}, true},
		{"PatchLocalComputerRequest", map[string]any{"type": "boolean", "nullable": true}, false},
	} {
		component := nodeAt(t, current, "components", "schemas", field.name)
		if got := nodeAt(t, component, "properties", key); !reflect.DeepEqual(got, field.schema) {
			t.Fatalf("%s.%s = %v", field.name, key, got)
		}
		required, _ := component["required"].([]any)
		if slices.Contains(required, any(key)) != field.required {
			t.Fatalf("%s.%s required = %t, want %t", field.name, key, !field.required, field.required)
		}
	}
}
