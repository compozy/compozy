package actiongate

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

const jsonNull = "null"

// Call combines the final input with facts from the caller's policy and ownership records.
type Call struct {
	Tool, Kind, Command            string
	Cwd, Agent                     string
	TaskBranch, DefaultBranch      string
	PushDefaults                   func(cwd, remote string) (target, taskBranch, defaultBranch string)
	Repository                     func(cwd, remote string) (target, taskBranch, defaultBranch string)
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
	case id == "compozy__native_app_open" || id == "compozy__native_app_act":
		result.External = true
	case builtinRead(c, id, remote):
		result.Class = ClassRead
	case strings.HasPrefix(id, "compozy__automation_jobs_") && !c.ReadOnly:
		result.Class = classifyJob(c, id, input)
	case ownWork(c, remote, id, kind):
		result.Class = ClassOwnWork
	case kind == deleteVerb || deletionTool(id) || id == "compozy__session_cleanup" && !c.ReadOnly:
		result.External = result.External || remote
		if !c.Owned || remote {
			result.Class = ClassPersonOnly
		}
	default:
		return classifyToolEffect(c, id, kind, input, remote, result)
	}
	return result
}

func builtinRead(c Call, id string, remote bool) bool {
	return !remote && strings.HasPrefix(id, "compozy__") && c.ReadOnly && !c.Destructive
}

func ownWork(c Call, remote bool, id, kind string) bool {
	return c.OwnWork && !remote && !c.Outside &&
		(!deletionTool(id) || id == "compozy__agent_memory_remove") && kind != deleteVerb
}

func classifyToolEffect(
	c Call, id, kind string, input map[string]json.RawMessage, remote bool, result Classification,
) Classification {
	switch {
	case remote && c.ReadOnly && !c.Destructive:
		// Trust the effective read policy. A noun in the tool name is not an action.
		result.Class = ClassRead
	case kind == "fetch" || id == "compozy__browser_open" || id == "compozy__browser_navigate":
		result.Class = classifyFetch(c, input)
	case id == "compozy__browser_act" || id == "compozy__browser_control" || id == "compozy__browser_evaluate":
		result.External = true
	default:
		result.Class = classifyOperation(c, id, kind, remote, result.Target)
	}
	return result
}

func classifyOperation(c Call, id, kind string, remote bool, target string) Class {
	switch {
	case kind == "search" || c.Inspection:
		return ClassInspect
	case remote || id == "compozy__notify" && target != "" || outwardTool(id):
		return ClassOutward
	case kind == editVerb && c.ContainedEdit && !c.Outside:
		return ClassEdit
	case kind == "read" || c.ReadOnly && !c.Destructive:
		return ClassRead
	default:
		return ClassChange
	}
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
	if hasFetchContent(input["body"]) || hasFetchContent(input["data"]) ||
		(method != "" && method != http.MethodHead && method != http.MethodGet) {
		return ClassOutward
	}
	if c.Inspection {
		return ClassInspect
	}
	return ClassChange
}

func hasFetchContent(value json.RawMessage) bool {
	switch string(value) {
	case "", jsonNull, `""`:
		return false
	default:
		return true
	}
}

func accessAction(id string, readOnly bool) bool {
	if readOnly {
		return false
	}
	// These tools request or withdraw a handoff. Only the operator can grant access.
	switch id {
	case "compozy__credential_request", "compozy__credential_cancel":
		return false
	}
	for _, prefix := range []string{
		"compozy__config_", "compozy__tool_approvals_", "compozy__hooks_", "compozy__extensions_",
		"compozy__provider_models_", "compozy__credential_", "compozy__session_tool_grant_",
	} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return id == "compozy__mcp_allow" || id == "compozy__mcp_import"
}

func verbSeparator(r rune) bool {
	return r == '_' || r == '-' || r == '.'
}

func toolName(id string) string {
	if _, suffix, found := strings.CutLast(id, "__"); found {
		return suffix
	}
	return id
}

func toolVerb(id string, verbs ...string) bool {
	for word := range strings.FieldsFuncSeq(toolName(id), verbSeparator) {
		if slices.Contains(verbs, word) {
			return true
		}
	}
	return false
}

func deletionTool(id string) bool {
	if toolVerb(id, deleteVerb, "remove", "purge", "destroy") {
		return true
	}
	// In a read such as list_trash, trash names the collection.
	previous := ""
	for word := range strings.FieldsFuncSeq(toolName(id), verbSeparator) {
		if word == "trash" && !slices.Contains([]string{"get", "list", "read", "search", "view"}, previous) {
			return true
		}
		previous = word
	}
	return false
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
