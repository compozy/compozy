package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func agentMemoryDescriptors() []toolspkg.Descriptor {
	result := make([]toolspkg.Descriptor, 0, 5)
	for _, item := range []struct {
		id                               toolspkg.ToolID
		name, title, description, schema string
		read                             bool
	}{
		{toolspkg.ToolIDAgentMemoryAdd, "agent_memory_add", "Add Agent Memory", "Save a dated, source-scoped note in the calling always-on agent's memory. Notes are data; binding operator rules are written only by the operator. For a procedure change backed by sessions, propose a skill lesson with compozy__agent_skill_propose instead. Experimental.", `{"type":"object","required":["text"],"properties":{"text":{"type":"string","minLength":1,"maxLength":1000},"until":{"type":"string","format":"date"}},"additionalProperties":false}`, false},
		{toolspkg.ToolIDAgentMemoryReplace, "agent_memory_replace", "Replace Agent Memory", "Replace matching text in the calling always-on agent's notes. Operator rules are refused. Experimental.", `{"type":"object","required":["match","text"],"properties":{"match":{"type":"string","minLength":1},"text":{"type":"string","minLength":1,"maxLength":1000}},"additionalProperties":false}`, false},
		{toolspkg.ToolIDAgentMemoryRemove, "agent_memory_remove", "Remove Agent Memory", "Remove matching notes from the calling always-on agent's memory. Operator rules are refused. Experimental.", `{"type":"object","required":["match"],"properties":{"match":{"type":"string","minLength":1}},"additionalProperties":false}`, false},
		{toolspkg.ToolIDAgentMemoryChanges, "agent_memory_changes", "List Agent Memory Changes",
			"Read the last 200 changes to your memory, newest first. Only the operator can undo a change. Experimental.",
			`{"type":"object","properties":{},"additionalProperties":false}`, true},
		{toolspkg.ToolIDAgentMemorySearch, "agent_memory_search", "Search Agent Memory", "Use query to search your notes and operator rules. To read notes with digests and source turns, use document (current or archive) without query. Experimental.", `{"type":"object","properties":{"document":{"type":"string","enum":["current","archive"]},"query":{"type":"string","minLength":1},"include_sessions":{"type":"boolean","default":false}},"additionalProperties":false}`, true},
	} {
		risk := toolspkg.RiskMutating
		if item.read {
			risk = toolspkg.RiskRead
		}
		descriptor := nativeDescriptor(
			item.id,
			item.name,
			item.title,
			item.description,
			item.schema,
			risk,
			item.read,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDAuthoredContext},
			[]string{"agent", "memory"},
			[]string{"agent memory", "remember notes"},
		)
		// Memory identity is always derived from the caller, never selected by input.
		descriptor.InputSchema = json.RawMessage(item.schema)
		switch item.id {
		case toolspkg.ToolIDAgentMemoryAdd:
			descriptor.OutputSchema = json.RawMessage(
				`{"type":"object","required":["digest","budget"],"properties":{"digest":{"type":"string"},"budget":{"type":"object","required":["lines","max_lines","bytes","max_bytes"],"properties":{"lines":{"type":"integer"},"max_lines":{"type":"integer"},"bytes":{"type":"integer"},"max_bytes":{"type":"integer"}},"additionalProperties":false}},"additionalProperties":false}`,
			)
		case toolspkg.ToolIDAgentMemoryReplace:
			descriptor.OutputSchema = json.RawMessage(
				`{"type":"object","required":["digest"],"properties":{"digest":{"type":"string"}},"additionalProperties":false}`,
			)
		case toolspkg.ToolIDAgentMemoryRemove:
			descriptor.OutputSchema = json.RawMessage(
				`{"type":"object","required":["digest","removed"],"properties":{"digest":{"type":"string"},"removed":{"type":"integer"}},"additionalProperties":false}`,
			)
		case toolspkg.ToolIDAgentMemoryChanges:
			descriptor.OutputSchema = json.RawMessage(memoryChangesSchema)
		case toolspkg.ToolIDAgentMemorySearch:
			descriptor.OutputSchema = json.RawMessage(
				`{"type":"object","required":["results"],"properties":{"results":{"type":"array","items":{"type":"object","required":["source","text"],"properties":{"source":{"type":"string"},"text":{"type":"string"},"file":{"type":"string"},"line":{"type":"integer"},"score":{"type":"number"},"session_id":{"type":"string"},"turn_id":{"type":"string"},"entry_digest":{"type":"string"},"learned":{"type":"boolean"},"sources":{"type":"array","items":{"type":"object","required":["session_id","turn_id"],"properties":{"session_id":{"type":"string"},"turn_id":{"type":"string"}}}}}}}},"additionalProperties":false}`,
			)
		}
		result = append(result, descriptor)
	}
	return result
}

const memoryChangesSchema = `{
 "type":"object","required":["changes"],"additionalProperties":false,
 "properties":{"changes":{"type":"array","maxItems":200,"items":{
 "type":"object","additionalProperties":false,
 "required":["id","created_at","author","kind","before","after","archive_before","archive_after","can_undo","undone"],
 "properties":{
 "id":{"type":"string"},"created_at":{"type":"integer"},"author":{"enum":["operator","agent","daemon"]},
 "kind":{"enum":["add","edit","remove","archive","merge","rollback","undo"]},
 "before":{"type":"array","items":{"type":"string"}},"after":{"type":"array","items":{"type":"string"}},
 "archive_before":{"type":"array","items":{"type":"string"}},"archive_after":{"type":"array","items":{"type":"string"}},
 "can_undo":{"type":"boolean"},"undone":{"type":"boolean"},
 "undo_reason":{"enum":["memory_changed_again","memory_already_back","agent_memory_budget_exceeded","agent_memory_rule_protected"]}
 }}}}}`
