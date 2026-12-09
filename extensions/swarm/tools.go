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
			"type":"object","required":["text"],
			"properties":{"text":{"type":"string"},"kind":{"type":"string","enum":["note","blocked","error"]},
				"request_id":{"type":"string","description":"Required unless called by an operator on a session."},
				"swarm_id":{"type":"string"},"captures":`+captureSchema+`}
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
		register(ext, p, "status", "Read the swarm roster, state, usage, and limits.", json.RawMessage(`{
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
		register(ext, p, "panel_read", "Read the Swarm panel for a session.", json.RawMessage(`{
			"type":"object","additionalProperties":false,"required":["session_id"],
			"properties":{"session_id":{"type":"string"},"tab":{"type":"string"},
				"after":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":200},
				"swarm_id":{"type":"string"}}
		}`), true, panelRead),
		registerLifecycleTools(ext, p),
	)
}

func registerLifecycleTools(ext *sdk.Extension, p *provider) error {
	const swarmID = `"swarm_id":{"type":"string"}`
	const name = `"name":{"type":"string"}`
	const schemaStart = `{"type":"object","additionalProperties":false,`
	control := json.RawMessage(schemaStart + `"properties":{` + swarmID + `}}`)
	const member = schemaStart + `"required":["name"],"properties":{` + swarmID + `,` + name
	return errors.Join(
		register(ext, p, "retire", "Stop and archive a member and safely remove its landed working copy.",
			json.RawMessage(member+`,"reason":{"type":"string"}}}`), false, retire),
		register(ext, p, "stop_member", "Stop a member's current turn while keeping it in the swarm.",
			json.RawMessage(member+`}}`), false, stopMember),
		register(ext, p, "set_runtime", "Save the runtime for a member's next turn.",
			json.RawMessage(schemaStart+`"required":["name","runtime"],"properties":{`+
				swarmID+`,`+name+`,"runtime":`+runtimeSchema+`}}`), false, setRuntime),
		register(ext, p, "pause", "Hold swarm wakes and let running turns finish.", control, false, pause),
		register(ext, p, "resume", "Open the swarm and deliver held wakes.", control, false, resume),
		register(ext, p, "stop", "Pause the swarm and stop its running member turns.", control, false, stop),
		register(ext, p, "finish", "Retire the swarm members and record a final summary.",
			json.RawMessage(schemaStart+`"required":["summary"],"properties":{`+
				swarmID+`,"summary":{"type":"string"}}}`), false, finish),
		register(ext, p, "limits", "Read or change the current swarm's limits.",
			json.RawMessage(schemaStart+`"properties":{`+swarmID+`,
				"live_members":{"type":"integer"},"spend_tokens":{"type":["integer","null"]},
				"helpers":{"type":"boolean"}}}`), false, changeLimits),
	)
}
