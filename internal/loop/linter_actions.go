package loop

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/dsl/refs"
)

func (c *lintContext) lintReservedActionNode(node dsl.Node) {
	switch dsl.ActionKind(node.Kind) {
	case dsl.ActionRunAgent:
		c.lintRunAgentNode(node)
	case dsl.ActionRunLoop:
		c.lintRunLoopNode(node)
	case dsl.ActionTransform:
		c.lintTransformNode(node)
	case dsl.ActionGoal:
		c.lintGoalNode(node)
	}
}

func (c *lintContext) lintRunAgentNode(node dsl.Node) {
	params, err := decodeRunAgentNodeParams(node.Params)
	if err != nil {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-agent params are invalid: %v", err)
		return
	}
	if _, exists := params.Extra["cwd"]; exists {
		c.add(node.ID, CodeEnvironmentCWDRemoved, "params.cwd is retired; use params.environment.directory")
	}
	if _, err := ResolveActionEnvironment(params.Environment, dsl.EnvironmentSpec{}); err != nil {
		c.add(node.ID, CodeEnvironmentInvalid, "run-agent environment is invalid: %v", err)
	}
	if strings.TrimSpace(params.Agent) == "" {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-agent params.agent is required")
	}
	if strings.TrimSpace(params.Prompt) == "" {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-agent params.prompt is required")
	}
	if params.AwaitTimeoutMS < 0 {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-agent params.await_timeout_ms must be non-negative")
	}
	if params.AwaitSubagents {
		if awaitSubagentsOutputSchemaRequiresObject(params.OutputSchema) {
			c.add(
				node.ID,
				refs.CodeUnresolvablePath,
				"await_subagents requires output_schema root type object so await metadata can be merged",
			)
		}
		if field := awaitSubagentAggregateField(params.OutputSchema); field != "" {
			c.add(
				node.ID,
				refs.CodeUnresolvablePath,
				"run-agent output_schema may not declare reserved await-subagents field %q",
				field,
			)
		}
	}
}

func awaitSubagentsOutputSchemaRequiresObject(schema dsl.Schema) bool {
	if len(schema) == 0 || !isFullJSONSchema(map[string]any(schema)) {
		return false
	}
	return !awaitSubagentSchemaAllowsObject(map[string]any(schema))
}

// awaitSubagentSchemaAllowsObject reports whether a schema can validate a JSON
// object, walking compositions: every allOf branch must allow an object, while
// anyOf and oneOf need at least one branch that can.
func awaitSubagentSchemaAllowsObject(schema map[string]any) bool {
	for _, branch := range awaitSubagentComposition(schema[jsonSchemaAllOfKey]) {
		if !branch.allowsObject() {
			return false
		}
	}
	for _, unionKey := range []string{jsonSchemaAnyOfKey, jsonSchemaOneOfKey} {
		branches := awaitSubagentComposition(schema[unionKey])
		if len(branches) == 0 {
			continue
		}
		allows := slices.ContainsFunc(branches, func(branch awaitSubagentBranch) bool {
			return branch.allowsObject()
		})
		if !allows {
			return false
		}
	}
	kinds := awaitSubagentRootKinds(schema)
	if len(kinds) == 0 {
		return true
	}
	return slices.Contains(kinds, jsonSchemaObjectType)
}

// awaitSubagentBranch is one composition branch: a schema or a JSON Schema
// boolean form, where true admits everything and false admits nothing.
type awaitSubagentBranch struct {
	schema  map[string]any
	boolean *bool
}

func (b awaitSubagentBranch) allowsObject() bool {
	if b.boolean != nil {
		return *b.boolean
	}
	return awaitSubagentSchemaAllowsObject(b.schema)
}

// awaitSubagentComposition normalizes the shapes a decoded composition can take.
func awaitSubagentComposition(value any) []awaitSubagentBranch {
	switch branches := value.(type) {
	case []any:
		out := make([]awaitSubagentBranch, 0, len(branches))
		for _, raw := range branches {
			if branch, ok := awaitSubagentCompositionBranch(raw); ok {
				out = append(out, branch)
			}
		}
		return out
	case []map[string]any:
		out := make([]awaitSubagentBranch, 0, len(branches))
		for _, branch := range branches {
			out = append(out, awaitSubagentBranch{schema: branch})
		}
		return out
	case []dsl.Schema:
		out := make([]awaitSubagentBranch, 0, len(branches))
		for _, branch := range branches {
			out = append(out, awaitSubagentBranch{schema: map[string]any(branch)})
		}
		return out
	default:
		return nil
	}
}

func awaitSubagentCompositionBranch(raw any) (awaitSubagentBranch, bool) {
	switch value := raw.(type) {
	case map[string]any:
		return awaitSubagentBranch{schema: value}, true
	case dsl.Schema:
		return awaitSubagentBranch{schema: map[string]any(value)}, true
	case bool:
		flag := value
		return awaitSubagentBranch{boolean: &flag}, true
	default:
		return awaitSubagentBranch{}, false
	}
}

// awaitSubagentBranchSchemas normalizes the several shapes a decoded schema
// union can take ([]any of maps or dsl.Schema, []map[string]any, []dsl.Schema)
// into branch maps.
func awaitSubagentBranchSchemas(value any) []map[string]any {
	switch branches := value.(type) {
	case []any:
		out := make([]map[string]any, 0, len(branches))
		for _, raw := range branches {
			switch branch := raw.(type) {
			case map[string]any:
				out = append(out, branch)
			case dsl.Schema:
				out = append(out, map[string]any(branch))
			}
		}
		return out
	case []map[string]any:
		return branches
	case []dsl.Schema:
		out := make([]map[string]any, 0, len(branches))
		for _, branch := range branches {
			out = append(out, map[string]any(branch))
		}
		return out
	default:
		return nil
	}
}

// awaitSubagentRootKinds returns the root kinds a schema declares.
func awaitSubagentRootKinds(schema map[string]any) []string {
	switch rootType := schema[jsonSchemaTypeKey].(type) {
	case string:
		return []string{rootType}
	case []any:
		kinds := make([]string, 0, len(rootType))
		for _, value := range rootType {
			kind, ok := value.(string)
			if !ok {
				return nil
			}
			kinds = append(kinds, kind)
		}
		return kinds
	case []string:
		return rootType
	default:
		return nil
	}
}

func awaitSubagentAggregateField(schema dsl.Schema) string {
	if len(schema) == 0 {
		return ""
	}
	fields := map[string]any(schema)
	switch properties := fields[jsonSchemaPropertiesKey].(type) {
	case map[string]any:
		fields = properties
	case dsl.Schema:
		fields = map[string]any(properties)
	}
	for _, field := range awaitSubagentAggregateFields {
		if _, exists := fields[field]; exists {
			return field
		}
	}
	for _, unionKey := range []string{jsonSchemaAllOfKey, jsonSchemaAnyOfKey, jsonSchemaOneOfKey} {
		for _, branch := range awaitSubagentBranchSchemas(schema[unionKey]) {
			if field := awaitSubagentAggregateField(dsl.Schema(branch)); field != "" {
				return field
			}
		}
	}
	return ""
}

func (c *lintContext) lintRunLoopNode(node dsl.Node) {
	var params dsl.RunLoopParams
	if err := node.Params.Decode(&params); err != nil {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-loop params are invalid: %v", err)
		return
	}
	if raw, exists := params.Inputs[dsl.ReviewedWorktreeInput]; exists && raw != nil {
		data, err := json.Marshal(raw)
		if err != nil {
			c.add(node.ID, refs.CodeUnresolvablePath, "run-loop reviewed_worktree is invalid: %v", err)
		} else if !strings.Contains(string(data), "{{") {
			if _, err := dsl.DecodeReviewedWorktree(params.Inputs); err != nil {
				c.add(node.ID, refs.CodeUnresolvablePath, "run-loop reviewed_worktree is invalid: %v", err)
			}
		}
	}
	if strings.TrimSpace(params.Loop) == "" {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-loop params.loop is required")
	}
	if params.Mode != "" && params.Mode != dsl.RunLoopAwait && params.Mode != dsl.RunLoopDetach {
		c.add(node.ID, refs.CodeUnresolvablePath, "run-loop params.mode must be await or detach")
	}
	if len(node.Produces) > 0 {
		if params.Mode == dsl.RunLoopDetach {
			if len(node.Produces) != 1 || !runLoopOutputFieldIsString(node.Produces["loop_run_id"]) {
				c.add(
					node.ID,
					CodeRunLoopOutputShapeInvalid,
					"detached run-loop produces must declare only loop_run_id as a string",
				)
			}
		} else if !declaresCompletedRunLoopResult(node) {
			c.add(
				node.ID,
				CodeRunLoopOutputShapeInvalid,
				"awaited run-loop produces must declare loop_run_id and status as strings",
			)
		}
	}
	c.lintRunLoopConfigOverrides(node.ID, params.ConfigOverrides)
}

func declaresCompletedRunLoopResult(node dsl.Node) bool {
	return len(node.Produces) == 2 &&
		runLoopOutputFieldIsString(node.Produces["loop_run_id"]) &&
		runLoopOutputFieldIsString(node.Produces["status"])
}

func runLoopOutputFieldIsString(value any) bool {
	switch schema := normalizeSchemaValue(value).(type) {
	case string:
		return schema == jsonSchemaStringType
	case map[string]any:
		return len(schema) == 1 && schema[jsonSchemaTypeKey] == jsonSchemaStringType
	default:
		return false
	}
}

func (c *lintContext) lintRunLoopConfigOverrides(nodeID dsl.NodeID, raw map[string]any) {
	literals := maps.Clone(raw)
	for key, value := range literals {
		templateValue, ok := value.(string)
		if !ok {
			continue
		}
		if _, direct := directTemplateReferencePath(templateValue); direct {
			literals[key] = nil
		}
	}
	if _, err := decodeRunLoopConfigOverrides(literals); err != nil {
		c.add(nodeID, refs.CodeUnresolvablePath, "run-loop params.config_overrides are invalid: %v", err)
	}
}

func (c *lintContext) lintTransformNode(node dsl.Node) {
	var params dsl.TransformParams
	if err := node.Params.Decode(&params); err != nil {
		c.add(node.ID, refs.CodeUnresolvablePath, "transform params are invalid: %v", err)
		return
	}
	if len(params.Map) == 0 {
		c.add(node.ID, refs.CodeUnresolvablePath, "transform params.map is required")
	}
}
