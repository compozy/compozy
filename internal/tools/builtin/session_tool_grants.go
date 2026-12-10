package builtin

import (
	"encoding/json"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func sessionToolGrantDescriptors() []toolspkg.Descriptor {
	list := nativeDescriptor(
		toolspkg.ToolIDSessionToolGrantList,
		"session_tool_grant_list",
		"List Session Tool Grants",
		"List a session's active and revoked tool grants. Requires operator access.",
		`{"type":"object","required":["session_id"],"properties":{
			"session_id":{"type":"string","minLength":1}},"additionalProperties":false}`,
		toolspkg.RiskRead,
		true,
		false,
		false,
		nil,
		[]string{descriptorKeywordSession, "tools"},
		[]string{"list tool grants"},
	)
	list.OutputSchema = json.RawMessage(`{"type":"object","required":["grants"],"properties":{
		"grants":{"type":"array","items":` + sessionToolGrantRowSchema + `}
	},"additionalProperties":false}`)
	revoke := nativeDescriptor(
		toolspkg.ToolIDSessionToolGrantRevoke, "session_tool_grant_revoke", "Revoke Session Tool Grant",
		"Remove a grant from the session's next tool resolution. Requires operator access.",
		`{"type":"object","required":["session_id","grant_id"],"properties":{
			"session_id":{"type":"string","minLength":1},"grant_id":{"type":"string","minLength":1}
		},"additionalProperties":false}`,
		toolspkg.RiskMutating, false, false, false, nil,
		[]string{descriptorKeywordSession, "tools"}, []string{"revoke tool grant"},
	)
	revoke.OutputSchema = json.RawMessage(`{"type":"object","required":["id","revoked_at"],"properties":{
		"id":{"type":"string"},"revoked_at":{"type":"string","format":"date-time"}
	},"additionalProperties":false}`)
	return []toolspkg.Descriptor{list, revoke}
}

const sessionToolGrantRowSchema = `{"type":"object",` +
	`"required":["id","publisher","pattern","source","created_at","revoked_at"],
			"properties":{"id":{"type":"string"},"publisher":{"type":"string"},"pattern":{"type":"string"},
				"source":{"type":"string"},"created_at":{"type":"string"},"revoked_at":{"type":["string","null"]}},
			"additionalProperties":false}`
