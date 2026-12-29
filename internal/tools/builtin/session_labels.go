package builtin

import (
	"encoding/json"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const labelDefinitionSchema = `{"type":"object","required":["id","name","name_key","color","group_id","position","archived"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"name_key":{"type":"string"},"color":{"type":"string"},"group_id":{"type":["string","null"]},"position":{"type":"integer"},"archived":{"type":"boolean"}},"additionalProperties":false}`

const labelGroupSchema = `{"type":"object","required":["id","name","name_key","mode","position"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"name_key":{"type":"string"},"mode":{"type":"string","enum":["single","multiple"]},"position":{"type":"integer"}},"additionalProperties":false}`

func sessionLabelDescriptor(id toolspkg.ToolID) toolspkg.Descriptor {
	name := strings.TrimPrefix(id.String(), "compozy__")
	var title, description, input, output string
	read := true
	switch id {
	case toolspkg.ToolIDSessionLabelCatalog:
		title = "Session Label Catalog"
		description = "List this profile's groups and active labels or a bounded archived page."
		input = `{"type":"object","properties":{"archived":{"type":"boolean"},"limit":{"type":"integer","minimum":1,"maximum":100},"cursor":{"type":"string"}},"additionalProperties":false}`
		output = `{"type":"object","required":["groups","labels","revision"],"properties":{"groups":{"type":"array","items":` + labelGroupSchema + `},"labels":{"type":"array","items":` + labelDefinitionSchema + `},"revision":{"type":"string"},"page":{"type":"object","required":["limit","has_more"],"properties":{"limit":{"type":"integer"},"has_more":{"type":"boolean"},"next_cursor":{"type":"string"}},"additionalProperties":false}},"additionalProperties":false}`
	case toolspkg.ToolIDSessionLabelManage:
		title = "Session Label Manage"
		description = "Edit profile label definitions using the current catalog revision. " +
			"Needs access to all projects. Full access has it. Other levels ask."
		read = false
		input = `{"type":"object","required":["op","expected_revision"],"properties":{
 "op":{"type":"string","enum":["create_group","update_group","order_groups","delete_group",
 "create_label","update_label","order_labels","archive_label","restore_label"]},
 "expected_revision":{"type":"string"},"name":{"type":"string"},"color":{"type":"string"},
 "mode":{"type":"string","enum":["single","multiple"]},
 "label_id":{"type":"string"},"group_id":{"type":["string","null"]},
 "label_ids":{"type":"array","items":{"type":"string"}},
 "group_ids":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`
		output = `{"type":"object","required":["revision"],"properties":{"revision":{"type":"string"},"group":` + labelGroupSchema + `,"label":` + labelDefinitionSchema + `,"ungrouped":{"type":"integer"},"label_ids":{"type":"array","items":{"type":"string"}},"group_ids":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`
	case toolspkg.ToolIDSessionLabelsGet, toolspkg.ToolIDSessionLabelsUpdate:
		title = "Session Labels Get"
		description = "Read label IDs and both revisions for a displayed root session."
		input = `{"type":"object","required":["session_id"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1}},"additionalProperties":false}`
		if id == toolspkg.ToolIDSessionLabelsUpdate {
			title = "Session Labels Update"
			description = "Change one root's labels with both revisions. Add or remove IDs, or clear one group."
			read = false
			input = `{"type":"object","required":["session_id","expected_revision","catalog_revision"],"properties":{"workspace":{"type":"string"},"session_id":{"type":"string","minLength":1},"expected_revision":{"type":"string"},"catalog_revision":{"type":"string"},"add":{"type":"array","items":{"type":"string"}},"remove":{"type":"array","items":{"type":"string"}},"clear_group":{"type":"string"}},"additionalProperties":false}`
		}
		output = `{"type":"object","required":["root_id","revision","catalog_revision","label_ids"],"properties":{"root_id":{"type":"string"},"revision":{"type":"string"},"catalog_revision":{"type":"string"},"label_ids":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`
	}
	risk := toolspkg.RiskRead
	if !read {
		risk = toolspkg.RiskMutating
	}
	d := nativeDescriptor(
		id,
		name,
		title,
		description,
		input,
		risk,
		read,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{"sessions", "labels"},
		[]string{"session labels", title},
	)
	d.OutputSchema = json.RawMessage(output)
	return d
}
