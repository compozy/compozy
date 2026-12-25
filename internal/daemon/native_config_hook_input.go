package daemon

import (
	"errors"

	"strings"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

type configReadInput struct {
	WorkspaceRoot string `json:"workspace,omitempty"`
}

type configGetInput struct {
	Path          string `json:"path"`
	WorkspaceRoot string `json:"workspace,omitempty"`
}

type configSetInput struct {
	Path          string `json:"path"`
	Value         any    `json:"value"`
	Scope         string `json:"scope,omitempty"`
	WorkspaceRoot string `json:"workspace,omitempty"`
}

type configUnsetInput struct {
	Path          string `json:"path"`
	Scope         string `json:"scope,omitempty"`
	WorkspaceRoot string `json:"workspace,omitempty"`
}

type configPathInput struct {
	Scope         string `json:"scope,omitempty"`
	WorkspaceRoot string `json:"workspace,omitempty"`
}

type hooksListInput struct {
	Workspace string `json:"workspace,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Event     string `json:"event,omitempty"`
	Source    string `json:"source,omitempty"`
	Mode      string `json:"mode,omitempty"`
}

type hooksInfoInput struct {
	hooksListInput
	Name string `json:"name"`
}

type hooksEventsInput struct {
	Family   string `json:"family,omitempty"`
	SyncOnly bool   `json:"sync_only,omitzero"`
}

type hooksRunsInput struct {
	Workspace string `json:"workspace,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Event     string `json:"event,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Since     string `json:"since,omitempty"`
	Last      int    `json:"last,omitzero"`
}

func (i hooksRunsInput) query() (store.HookRunQuery, error) {
	query := store.HookRunQuery{
		SessionID: strings.TrimSpace(i.SessionID),
		Event:     strings.TrimSpace(i.Event),
		Limit:     i.Last,
	}
	if strings.TrimSpace(i.Since) != "" {
		parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(i.Since))
		if err != nil {
			return store.HookRunQuery{}, err
		}
		query.Since = parsed
	}
	if outcome := strings.TrimSpace(i.Outcome); outcome != "" {
		query.Outcome = hookspkg.HookRunOutcome(outcome)
		if err := query.Outcome.Validate(); err != nil {
			return store.HookRunQuery{}, err
		}
	}
	if query.Event != "" {
		if err := hookspkg.HookEvent(query.Event).Validate(); err != nil {
			return store.HookRunQuery{}, err
		}
	}
	if err := query.Validate(); err != nil {
		return store.HookRunQuery{}, err
	}
	return query, nil
}

type hookMutationInput struct {
	Name      string                     `json:"name"`
	Scope     string                     `json:"scope,omitempty"`
	Workspace string                     `json:"workspace,omitempty"`
	Event     *string                    `json:"event,omitzero"`
	Mode      *string                    `json:"mode,omitzero"`
	Required  *bool                      `json:"required,omitzero"`
	Priority  *int                       `json:"priority,omitzero"`
	Timeout   *string                    `json:"timeout,omitzero"`
	Matcher   *hookspkg.HookMatcherInput `json:"matcher,omitzero"`
	Command   *string                    `json:"command,omitzero"`
	Args      *[]string                  `json:"args,omitzero"`
	Env       *map[string]string         `json:"env,omitzero"`
	SecretEnv *map[string]string         `json:"secret_env,omitzero"`
	Enabled   *bool                      `json:"enabled,omitzero"`
	Source    *string                    `json:"source,omitzero"`
}

func (i hookMutationInput) newDecl() (hookspkg.HookDecl, error) {
	decl := hookspkg.HookDecl{
		Name:   strings.TrimSpace(i.Name),
		Source: hookspkg.HookSourceConfig,
	}
	return i.apply(decl)
}

func (i hookMutationInput) apply(decl hookspkg.HookDecl) (hookspkg.HookDecl, error) {
	decl.Name = strings.TrimSpace(firstNonEmpty(i.Name, decl.Name))
	decl.Source = hookspkg.HookSourceConfig
	if i.Event != nil {
		decl.Event = hookspkg.HookEvent(strings.TrimSpace(*i.Event))
	}
	if i.Mode != nil {
		decl.Mode = hookspkg.HookMode(strings.TrimSpace(*i.Mode))
	}
	if i.Required != nil {
		decl.Required = *i.Required
	}
	if i.Priority != nil {
		priority, err := hookspkg.PriorityFromInt(*i.Priority)
		if err != nil {
			return hookspkg.HookDecl{}, err
		}
		decl.Priority = priority
		decl.PrioritySet = true
	}
	if i.Timeout != nil {
		timeout, err := time.ParseDuration(strings.TrimSpace(*i.Timeout))
		if err != nil {
			return hookspkg.HookDecl{}, err
		}
		decl.Timeout = timeout
	}
	if i.Matcher != nil {
		matcher := cloneHookMatcher(i.Matcher.Matcher())
		if hookMatcherHasUnsupportedConfigFields(matcher) {
			return hookspkg.HookDecl{}, errors.New("hook matcher contains fields not supported by config overlays")
		}
		decl.Matcher = matcher
	}
	if i.Command != nil {
		decl.Command = strings.TrimSpace(*i.Command)
	}
	if i.Args != nil {
		decl.Args = append([]string(nil), (*i.Args)...)
	}
	if i.Env != nil {
		decl.Env = cloneStringMap(*i.Env)
	}
	if i.SecretEnv != nil {
		decl.SecretEnv = cloneStringMap(*i.SecretEnv)
	}
	if i.Enabled != nil {
		decl.Enabled = new(*i.Enabled)
	}
	return decl, nil
}

func hookMatcherHasUnsupportedConfigFields(matcher hookspkg.HookMatcher) bool {
	if matcher.Autonomy == nil {
		return false
	}
	other := *matcher.Autonomy
	other.LoopName, other.LoopRunID, other.NodeID = "", "", ""
	return other != (hookspkg.AutonomyMatcher{})
}

type hookNameMutationInput struct {
	Name      string `json:"name"`
	Scope     string `json:"scope,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}
