package terminal

import (
	"strconv"
	"strings"
)

func markTerminalRun(spec *ProcSpec, id ID, run int) {
	const key = "COMPOZY_TERMINAL_RUN"
	if spec.Env == nil {
		spec.Env = make(map[string]string)
	}
	for name := range spec.Env {
		if strings.EqualFold(name, key) {
			delete(spec.Env, name)
		}
	}
	spec.Env[key] = string(id) + ":" + strconv.Itoa(max(1, run))
}

// processEnvironment copies caller overrides and enforces the originating agent identity fields.
func processEnvironment(actor Actor, overrides map[string]string) map[string]string {
	env := cloneStringMap(overrides)
	if !actor.IsAgent() {
		return env
	}
	if env == nil {
		env = make(map[string]string)
	}
	// Windows environment keys are case-insensitive. Remove alternate spellings
	// before binding the same managed identity used by the provider process.
	for key := range env {
		switch strings.ToUpper(key) {
		case "COMPOZY_SESSION_ID", "COMPOZY_AGENT", "COMPOZY_AGENT_NAME":
			delete(env, key)
		}
	}
	if actor.Kind == ActorKindAgent {
		env["COMPOZY_SESSION_ID"] = actor.SessionID
	}
	env["COMPOZY_AGENT"] = actor.ID
	env["COMPOZY_AGENT_NAME"] = actor.ID
	return env
}

// IsAgent includes local and remote agents. Only local agents bind a prompt run.
func (a Actor) IsAgent() bool {
	return a.Kind == ActorKindAgent || a.Kind == ActorKindRemoteAgent
}

// RemoteOwnerValue returns a copy of the remote identity or its zero value for a local actor.
func (a Actor) RemoteOwnerValue() RemoteOwner {
	if a.Remote == nil {
		return RemoteOwner{}
	}
	return *a.Remote
}

// RunScope returns the local scope that owns the prompt run.
func (a Actor) RunScope(workspaceID string) ActorSource {
	if a.Source != nil {
		return *a.Source
	}
	return ActorSource{WorkspaceID: workspaceID, ProfileID: a.ProfileID}
}

func sameActor(left, right Actor) bool {
	if left.Kind == ActorKindRemoteAgent || right.Kind == ActorKindRemoteAgent {
		return left.Kind == right.Kind && left.ProfileID == right.ProfileID && left.SenderKey != "" &&
			left.SenderKey == right.SenderKey
	}
	return left.Kind == right.Kind && left.ID == right.ID && left.ProfileID == right.ProfileID &&
		left.SessionID == right.SessionID && left.RunID == right.RunID && left.Generation == right.Generation
}

func sameRun(left, right Actor) bool {
	return left.Kind == ActorKindAgent && right.Kind == ActorKindAgent && left.ProfileID == right.ProfileID &&
		left.SessionID == right.SessionID && left.RunID == right.RunID
}
