package actiongate

import (
	"encoding/json"
	"slices"
	"strings"
)

// Call combines the final input with facts from the caller's policy and ownership records.
type Call struct {
	Tool, Kind, Command            string
	Cwd, Agent                     string
	TaskBranch, DefaultBranch      string
	Repository                     func(remote string) (target, taskBranch, defaultBranch string)
	OwnsPath                       func(path string) bool
	Argv, Roots                    []string
	Input                          json.RawMessage
	ReadOnly, OwnWork              bool
	Inspection, ContainedEdit      bool
	Payment, RemoteTool            bool
	Destructive, Outside           bool
	Owned, MergeAllowed, MorePower bool
}

type Classification struct {
	Class            Class
	External, Denied bool
	Subject, Target  string
	Subjects         []string
}

func Classify(c Call) Classification {
	input := callInput(c.Input)
	id, kind := strings.ToLower(c.Tool), strings.ToLower(c.Kind)
	var result Classification
	if id == "compozy__terminal_exec" || kind == "execute" || c.Command != "" || len(c.Argv) > 0 {
		result = classifyTerminal(c, input)
	} else {
		result = classifyTool(c, id, kind, input)
	}
	if c.Payment {
		result.Class = ClassPersonOnly
	}
	result.External = result.External || result.Class == ClassOutward || c.Outside || c.Payment
	return result
}

func callInput(raw json.RawMessage) map[string]json.RawMessage {
	var input map[string]json.RawMessage
	if len(raw) > 0 && json.Unmarshal(raw, &input) != nil {
		return nil
	}
	return input
}

func classifyTool(c Call, id, kind string, input map[string]json.RawMessage) Classification {
	result := Classification{Class: ClassChange, External: c.Outside, Target: boundTarget(input)}
	if ValidSubject(c.Tool) && c.Tool != "acp__other" {
		result.Subject = c.Tool
	}
	remote := c.RemoteTool || strings.HasPrefix(id, "mcp__") || strings.HasPrefix(id, "ext__")
	switch {
	case accessAction(id, c.ReadOnly) || c.MorePower:
		result.Class = ClassPersonOnly
	case strings.HasPrefix(id, "compozy__automation_jobs_") && !c.ReadOnly:
		result.Class = classifyJob(c, id, input)
	case c.OwnWork && !remote && !c.Outside && (!deletionTool(id) || id == "compozy__agent_memory_remove") && kind != "delete":
		result.Class = ClassOwnWork
	case kind == "delete" || deletionTool(id) || id == "compozy__session_cleanup" && !c.ReadOnly:
		result.External = result.External || remote
		if !c.Owned || remote {
			result.Class = ClassPersonOnly
		}
	case remote && c.ReadOnly && !c.Destructive:
		// Trust the effective read policy. A noun in the tool name is not an action.
		result.Class = ClassRead
	case kind == "fetch" || id == "compozy__browser_open" || id == "compozy__browser_navigate":
		result.Class = classifyFetch(c, input)
	case id == "compozy__browser_act" || id == "compozy__browser_control" || id == "compozy__browser_evaluate":
		result.External = true
	case kind == "search" || c.Inspection:
		result.Class = ClassInspect
	case remote:
		result.Class = ClassOutward
	case id == "compozy__notify" && result.Target != "" || outwardTool(id):
		result.Class = ClassOutward
	case kind == "edit" && c.ContainedEdit && !c.Outside:
		result.Class = ClassEdit
	case kind == "read" || c.ReadOnly && !c.Destructive:
		result.Class = ClassRead
	}
	return result
}

func classifyJob(c Call, id string, input map[string]json.RawMessage) Class {
	agent := field(input, "agent_name", "agent")
	if (agent != "" && agent != c.Agent) || strings.HasSuffix(id, "_delete") && !c.Owned {
		return ClassPersonOnly
	}
	return ClassChange
}

func classifyFetch(c Call, input map[string]json.RawMessage) Class {
	method := strings.ToUpper(field(input, "method"))
	if len(input["body"]) > 0 || len(input["data"]) > 0 || (method != "" && method != "HEAD" && method != "GET") {
		return ClassOutward
	}
	if c.Inspection {
		return ClassInspect
	}
	return ClassChange
}

func accessAction(id string, readOnly bool) bool {
	if readOnly {
		return false
	}
	for _, prefix := range []string{"compozy__config_", "compozy__tool_approvals_", "compozy__hooks_", "compozy__extensions_", "compozy__provider_models_", "compozy__credential_", "compozy__session_tool_grant_"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return id == "compozy__mcp_allow" || id == "compozy__mcp_import" || id == "compozy__browser_request_login"
}

func toolVerb(id string, verbs ...string) bool {
	name := id
	if index := strings.LastIndex(id, "__"); index >= 0 {
		name = id[index+2:]
	}
	for word := range strings.FieldsFuncSeq(name, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
		if slices.Contains(verbs, word) {
			return true
		}
	}
	return false
}

func deletionTool(id string) bool {
	return id != "" && toolVerb(id, "delete", "remove", "purge", "trash", "destroy")
}

func outwardTool(id string) bool {
	return id != "" && toolVerb(id, "publish", "upload", "share", "send")
}

func field(input map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		var value string
		if json.Unmarshal(input[name], &value) == nil && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
