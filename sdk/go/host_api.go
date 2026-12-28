package compozysdk

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// HostAPIMethod identifies one extension -> CompozyOS Host API request.
type HostAPIMethod string

// HostAPINotFoundCode reports a missing Host API resource.
const HostAPINotFoundCode = -32006

// Event types returned by sessions/events for top-level turn boundaries.
const (
	SessionEventUserMessage      = "user_message"
	SessionEventSyntheticReentry = "synthetic_reentry"
	SessionEventDone             = "done"
	SessionEventError            = "error"
)

const (
	// HostAPIMethodSessionsList lists sessions visible to the extension.
	HostAPIMethodSessionsList HostAPIMethod = "sessions/list"
	// HostAPIMethodSessionsVerdict runs an isolated verdict turn.
	HostAPIMethodSessionsVerdict HostAPIMethod = "sessions/verdict"
	// HostAPIMethodSessionsUsage returns session token usage.
	HostAPIMethodSessionsUsage HostAPIMethod = "sessions/usage"
	// HostAPIMethodSessionsCreate creates a session.
	HostAPIMethodSessionsCreate HostAPIMethod = "sessions/create"
	// HostAPIMethodSessionsChildrenCreate accepts a provenance child.
	HostAPIMethodSessionsChildrenCreate HostAPIMethod = "sessions/children/create"
	// HostAPIMethodSessionsAnnotate updates the session of an active invocation.
	HostAPIMethodSessionsAnnotate HostAPIMethod = "sessions/annotate"
	// HostAPIMethodSessionsPrompt prompts a session.
	HostAPIMethodSessionsPrompt HostAPIMethod = "sessions/prompt"
	// HostAPIMethodSessionsPromptStatus reads a prompt's durable admission state.
	HostAPIMethodSessionsPromptStatus HostAPIMethod = "sessions/prompt/status"
	// HostAPIMethodSessionsStop stops a session.
	HostAPIMethodSessionsStop HostAPIMethod = "sessions/stop"
	// HostAPIMethodSessionsArchive archives a stopped session.
	HostAPIMethodSessionsArchive HostAPIMethod = "sessions/archive"
	// HostAPIMethodSessionsUnarchive restores an archived session to normal listings.
	HostAPIMethodSessionsUnarchive HostAPIMethod = "sessions/unarchive"
	// HostAPIMethodSessionsStatus returns session status.
	HostAPIMethodSessionsStatus HostAPIMethod = "sessions/status"
	// HostAPIMethodSessionsStatusGet returns authored-context session status.
	HostAPIMethodSessionsStatusGet HostAPIMethod = "sessions/status/get"
	// HostAPIMethodSessionsEvents returns session events.
	HostAPIMethodSessionsEvents HostAPIMethod = "sessions/events"
	// HostAPIMethodSessionsRead returns a bounded, redacted session transcript excerpt.
	HostAPIMethodSessionsRead HostAPIMethod = "sessions/read"
	// HostAPIMethodSessionsSoulRefresh refreshes a session's Soul snapshot through managed authoring.
	HostAPIMethodSessionsSoulRefresh HostAPIMethod = "sessions/soul/refresh"
	// HostAPIMethodSessionsHealthGet returns metadata-only session health.
	HostAPIMethodSessionsHealthGet HostAPIMethod = "sessions/health/get"
	// HostAPIMethodAgentsSoulGet returns a managed Soul read model.
	HostAPIMethodAgentsSoulGet HostAPIMethod = "agents/soul/get"
	// HostAPIMethodAgentsSoulValidate validates Soul content through the managed service.
	HostAPIMethodAgentsSoulValidate HostAPIMethod = "agents/soul/validate"
	// HostAPIMethodAgentsSoulPut writes SOUL.md through managed authoring.
	HostAPIMethodAgentsSoulPut HostAPIMethod = "agents/soul/put"
	// HostAPIMethodAgentsSoulDelete deletes SOUL.md through managed authoring.
	HostAPIMethodAgentsSoulDelete HostAPIMethod = "agents/soul/delete"
	// HostAPIMethodAgentsSoulHistory lists managed Soul authoring revisions.
	HostAPIMethodAgentsSoulHistory HostAPIMethod = "agents/soul/history"
	// HostAPIMethodAgentsSoulRollback rolls SOUL.md back through managed authoring.
	HostAPIMethodAgentsSoulRollback HostAPIMethod = "agents/soul/rollback"
	// HostAPIMethodAgentsHeartbeatGet returns a managed Heartbeat policy read model.
	HostAPIMethodAgentsHeartbeatGet HostAPIMethod = "agents/heartbeat/get"
	// HostAPIMethodAgentsHeartbeatValidate validates Heartbeat content through the managed service.
	HostAPIMethodAgentsHeartbeatValidate HostAPIMethod = "agents/heartbeat/validate"
	// HostAPIMethodAgentsHeartbeatPut writes HEARTBEAT.md through managed authoring.
	HostAPIMethodAgentsHeartbeatPut HostAPIMethod = "agents/heartbeat/put"
	// HostAPIMethodAgentsHeartbeatDelete deletes HEARTBEAT.md through managed authoring.
	HostAPIMethodAgentsHeartbeatDelete HostAPIMethod = "agents/heartbeat/delete"
	// HostAPIMethodAgentsHeartbeatHistory lists managed Heartbeat authoring revisions.
	HostAPIMethodAgentsHeartbeatHistory HostAPIMethod = "agents/heartbeat/history"
	// HostAPIMethodAgentsHeartbeatRollback rolls HEARTBEAT.md back through managed authoring.
	HostAPIMethodAgentsHeartbeatRollback HostAPIMethod = "agents/heartbeat/rollback"
	// HostAPIMethodAgentsHeartbeatStatus returns policy, session health, and wake audit status.
	HostAPIMethodAgentsHeartbeatStatus HostAPIMethod = "agents/heartbeat/status"
	// HostAPIMethodAgentsHeartbeatWake requests one managed advisory Heartbeat wake.
	HostAPIMethodAgentsHeartbeatWake HostAPIMethod = "agents/heartbeat/wake"
	// HostAPIMethodObserveHealth returns daemon health.
	HostAPIMethodObserveHealth HostAPIMethod = "observe/health"
	// HostAPIMethodListLogs returns runtime logs.
	HostAPIMethodListLogs HostAPIMethod = "logs/list"
	// HostAPIMethodSkillsList lists skills.
	HostAPIMethodSkillsList HostAPIMethod = "skills/list"

	// HostAPIMethodResourcesList lists resources.
	HostAPIMethodResourcesList HostAPIMethod = "resources/list"
	// HostAPIMethodResourcesGet fetches one resource.
	HostAPIMethodResourcesGet HostAPIMethod = "resources/get"
	// HostAPIMethodResourcesSnapshot snapshots resources.
	HostAPIMethodResourcesSnapshot HostAPIMethod = "resources/snapshot"
	// HostAPIMethodClarifyAsk asks the operator one session-scoped question.
	HostAPIMethodClarifyAsk HostAPIMethod = "clarify/ask"
)

// HostAPI is a minimal typed client for extension Host API calls.
type HostAPI struct {
	transport Transport
	isReady   func() bool
	readiness func() error
}

// NewHostAPI creates a Host API client over a transport.
func NewHostAPI(transport Transport, isReady func() bool) *HostAPI {
	return newHostAPI(transport, isReady)
}

// Request calls a Host API method after readiness and sensitive-value checks.
func (h *HostAPI) Request(ctx context.Context, method HostAPIMethod, params any, result any) error {
	if ctx != nil && ctx.Err() != nil {
		return errors.Join(ErrCanceledBeforeDispatch, ctx.Err())
	}
	if h == nil || h.transport == nil {
		return NewNotInitializedError()
	}
	if h.readiness != nil {
		if err := h.readiness(); err != nil {
			return err
		}
	} else if h.isReady != nil && !h.isReady() {
		return NewNotInitializedError()
	}
	if strings.TrimSpace(string(method)) == "" {
		return NewInvalidParamsError("host api method is required", nil)
	}
	if path, ok := sensitiveJSONPath(method, params); ok {
		return NewInvalidParamsError("Remove the sensitive value from "+path+".", map[string]any{
			"path": path,
		})
	}
	err := h.transport.Call(ctx, string(method), params, result)
	if rpc, ok := errors.AsType[*RPCError](err); ok {
		return &hostResponseError{rpc: rpc}
	}
	return err
}

// RawRequest calls a Host API method and returns the raw JSON response.
func (h *HostAPI) RawRequest(ctx context.Context, method HostAPIMethod, params any) (json.RawMessage, error) {
	var result json.RawMessage
	if err := h.Request(ctx, method, params, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func newHostAPI(transport Transport, isReady func() bool) *HostAPI {
	return &HostAPI{transport: transport, isReady: isReady}
}

func sensitiveJSONPath(method HostAPIMethod, value any) (string, bool) {
	if value == nil {
		return "", false
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", false
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return "", false
	}
	return scanSensitive(method, decoded, "$", "")
}

func scanSensitive(method HostAPIMethod, value any, path, recordKind string) (string, bool) {
	switch typed := value.(type) {
	case map[string]any:
		if method == HostAPIMethodResourcesSnapshot && path == "$.records[]" {
			recordKind = strings.TrimSpace(snapshotText(typed, "kind"))
		}
		for key, entry := range typed {
			childPath := path + "." + key
			if recordKind != "" && (key == "secret_env" || key == "SecretEnv") {
				namespace := snapshotEnvNamespace(recordKind, path, key)
				owner := snapshotText(typed, "owner")
				if !validSnapshotReferences(namespace, owner, entry) {
					return childPath, true
				}
				continue
			}
			webhook := (method == "automation/triggers/create" || method == "automation/triggers/update") &&
				path == "$" && key == "webhook_secret_value"
			if !webhook && sensitiveKey(key) {
				return childPath, true
			}
			if found, ok := scanSensitive(method, entry, childPath, recordKind); ok {
				return found, true
			}
		}
	case []any:
		for _, entry := range typed {
			childPath := path + "[]"
			if found, ok := scanSensitive(method, entry, childPath, recordKind); ok {
				return found, true
			}
		}
	case string:
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(typed)), "compozy_claim_") {
			return path, true
		}
	}
	return "", false
}

const snapshotMCPNamespace = "mcp"

func snapshotText(record map[string]any, key string) string {
	if text, ok := record[key].(string); ok {
		return text
	}
	return ""
}

// Only resource fields that the host decodes as secret references can carry sensitive environment names.
func snapshotEnvNamespace(kind, path, key string) string {
	const spec = "$.records[].spec"
	if key == "SecretEnv" {
		// Skill MCP declarations use the Go field name on the JSON wire.
		if kind == "skill" && path == spec+".mcp_servers[]" {
			return snapshotMCPNamespace
		}
		return ""
	}
	switch kind {
	case "hook.binding":
		if path == spec {
			return "hooks"
		}
	case "mcp_server":
		if path == spec {
			return snapshotMCPNamespace
		}
	case "agent", "skill":
		switch path {
		case spec + ".hooks[]":
			return "hooks"
		case spec + ".mcp_servers[]":
			return snapshotMCPNamespace
		}
	}
	return ""
}

var snapshotEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var snapshotOwnerSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var snapshotVaultRef = regexp.MustCompile(
	`^vault:(hooks|mcp|extensions)/[a-z0-9][a-z0-9_.-]*(?:/[A-Za-z0-9][A-Za-z0-9_.-]*)*$`,
)

func validSnapshotReferences(namespace, owner string, value any) bool {
	if namespace == "" {
		return false
	}
	if value == nil {
		return true
	}
	entries, ok := value.(map[string]any)
	if !ok {
		return false
	}
	for name, raw := range entries {
		ref, ok := raw.(string)
		if !ok || !snapshotEnvName.MatchString(strings.TrimSpace(name)) ||
			strings.Contains(strings.ToLower(name), "claim_token") || claimTokenPattern.MatchString(name) ||
			claimTokenPattern.MatchString(ref) || !validSnapshotReference(namespace, owner, strings.TrimSpace(ref)) {
			return false
		}
	}
	return true
}

func validSnapshotReference(namespace, owner, ref string) bool {
	if name, ok := strings.CutPrefix(ref, "env:"); ok {
		return snapshotEnvName.MatchString(strings.TrimSpace(name))
	}
	if !snapshotVaultRef.MatchString(ref) {
		return false
	}
	if strings.HasPrefix(ref, "vault:"+namespace+"/") {
		return true
	}
	// Extension-owned MCP servers can also bind secrets from their own extension.
	name, ok := strings.CutPrefix(strings.TrimSpace(owner), "extension:")
	if !ok || name == "" || namespace != snapshotMCPNamespace || !strings.HasPrefix(ref, "vault:extensions/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(ref, "vault:extensions/"), "/")
	var segment string
	switch {
	case len(parts) >= 3 && (parts[0] == "global" || parts[0] == "user"):
		segment = parts[1]
	case len(parts) >= 4 && parts[0] == "ws":
		segment = parts[2]
	}
	if strings.HasPrefix(name, "encoded-") || !snapshotOwnerSegment.MatchString(name) {
		name = "encoded-" + hex.EncodeToString([]byte(name))
	}
	return segment == name
}

func sensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	sensitive := []string{
		"access_token",
		"approval_token",
		"authorization",
		"bearer",
		"claim_token",
		"client_secret",
		"oauth_code",
		"password",
		"pkce",
		"refresh_token",
		"secret",
	}
	for _, item := range sensitive {
		if strings.Contains(normalized, item) {
			return true
		}
	}
	return false
}
