package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionPanelDescriptors() []toolspkg.Descriptor {
	list := nativeDescriptor(
		toolspkg.ToolIDSessionPanelList,
		"session_panel_list",
		"List Session Panels",
		"List the extension panels of a session. Experimental.",
		`{"type":"object","required":["session_id"],"properties":{"session_id":{"type":"string","minLength":1}},"additionalProperties":false}`,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{descriptorKeywordSession, "panel"},
		[]string{"session panels"},
	)
	list.OutputSchema = json.RawMessage(`{"type":"object","required":["panels"],"properties":{
		"panels":{"type":"array","items":{"type":"object","required":["id","title","extension","healthy"]}}
	},"additionalProperties":false}`)
	read := nativeDescriptor(
		toolspkg.ToolIDSessionPanelRead, "session_panel_read", "Read Session Panel",
		"Read an extension panel as structured data and text. Experimental.",
		`{"type":"object","required":["session_id","panel"],"properties":{
			"session_id":{"type":"string","minLength":1},"panel":{"type":"string","minLength":1},
			"tab":{"type":"string"},"after":{"type":"integer","minimum":0},
			"limit":{"type":"integer","minimum":1,"maximum":200}
		},"additionalProperties":false}`,
		toolspkg.RiskRead, true, false, false, []toolspkg.ToolsetID{toolspkg.ToolsetIDSessions},
		[]string{descriptorKeywordSession, "panel"}, []string{"read session panel"},
	)
	read.SetMaxResultBytes(256 << 10)
	read.OutputSchema = json.RawMessage(
		`{"type":"object","required":["panel","revision","tree","text","more"],"properties":{
		"panel":{"type":"string"},"revision":{"type":"string"},"tree":{"type":"object"},
		"text":{"type":"string"},"more":{"type":"boolean"}
	},"additionalProperties":false}`,
	)
	return []toolspkg.Descriptor{list, read}
}
