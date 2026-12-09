package swarm

import (
	"encoding/json"
	"errors"

	sdk "github.com/compozy/compozy/sdk/go"
)

const runtimeSchema = `{
	"type":"object","additionalProperties":false,"required":["provider"],
	"properties":{"provider":{"type":"string"},"model":{"type":"string"},"reasoning_effort":{"type":"string"}}
}`

func registerTools(ext *sdk.Extension, p *provider) error {
	return errors.Join(
		register(ext, p, "start", "Start a swarm from your session.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"required":["objective","request_id"],
			"properties":{"objective":{"type":"string"},"title":{"type":"string"},"request_id":{"type":"string"}}
		}`), false, p.start),
		register(ext, p, "plan", "Set the title, objective line, and groups of your swarm.", json.RawMessage(`{
			"type":"object","additionalProperties":false,
			"properties":{"title":{"type":"string"},"objective_line":{"type":"string"},
				"groups":{"type":"array","items":{"type":"object","additionalProperties":false,
					"required":["name","title"],"properties":{"name":{"type":"string"},"title":{"type":"string"}}}}}
		}`), false, plan),
		register(ext, p, "add", "Add a member with a brief and a working copy.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"required":["name","assignment","brief","workspace","request_id"],
			"properties":{"name":{"type":"string"},"assignment":{"type":"string"},"brief":{"type":"string"},
				"group":{"type":"string"},"workspace":{"type":"string","enum":["own","shared"]},
				"runtime":`+runtimeSchema+`,"agent":{"type":"string"},"request_id":{"type":"string"}}
		}`), false, p.add),
		register(ext, p, "post", "Post a message and wake the swarm members it addresses.", json.RawMessage(`{
			"type":"object","required":["text","request_id"],
			"properties":{"text":{"type":"string"},"kind":{"type":"string","enum":["note","blocked","error"]},
				"request_id":{"type":"string"},"swarm_id":{"type":"string"},"captures":`+captureSchema+`}
		}`), false, post),
		register(ext, p, "read", "Read swarm messages and advance your participant cursor.", json.RawMessage(`{
			"type":"object","additionalProperties":false,
			"properties":{"after":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1},
				"author":{"type":"string"},"kind":{"type":"string"},"mentions_me":{"type":"boolean"},
				"seq":{"type":"integer","minimum":1},"advance":{"type":"boolean"},"swarm_id":{"type":"string"}}
		}`), false, read),
		register(ext, p, "done", "Report a finished assignment and wake the lead.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"required":["summary","request_id"],
			"properties":{"summary":{"type":"string"},"request_id":{"type":"string"},"captures":`+captureSchema+`}
		}`), false, done),
		register(ext, p, "status", "Read the swarm roster, state, and limits.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"properties":{"swarm_id":{"type":"string"}}
		}`), true, status),
		register(ext, p, "list", "List swarms in the current workspace and profile.", json.RawMessage(`{
			"type":"object","additionalProperties":false,
			"properties":{"state":{"type":"string","enum":["open","paused","finished"]},"swarm_id":{"type":"string"}}
		}`), true, list),
		register(ext, p, "settings", "Read or update defaults for new swarms.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"properties":{
				"get":{"type":"boolean"},"set":{"type":"object","additionalProperties":false,"properties":{
					"default_live_members":{"type":"integer"},"default_spend_tokens":{"type":["integer","null"]},
					"helpers":{"type":"boolean"},"stall_minutes":{"type":"integer"}}}}
		}`), false, configure),
	)
}
