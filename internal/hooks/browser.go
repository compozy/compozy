package hooks

import (
	"context"
	"net/url"
	"strings"
	"time"
)

const (
	HookBrowserPreNavigate    HookEvent = "browser.pre_navigate"
	HookBrowserNavigated      HookEvent = "browser.navigated"
	HookBrowserConsoleError   HookEvent = "browser.console_error"
	HookBrowserControlTaken   HookEvent = "browser.control_taken"
	HookBrowserLoginRequested HookEvent = "browser.login_requested"
	HookBrowserTabOpened      HookEvent = "browser.tab_opened"
	HookBrowserTabClosed      HookEvent = "browser.tab_closed"
)

func browserHookEventDefinitions() []hookEventDefinition {
	return []hookEventDefinition{
		{event: HookBrowserPreNavigate, family: HookEventFamilyBrowser, syncEligible: true},
		{event: HookBrowserNavigated, family: HookEventFamilyBrowser},
		{event: HookBrowserConsoleError, family: HookEventFamilyBrowser},
		{event: HookBrowserControlTaken, family: HookEventFamilyBrowser},
		{event: HookBrowserLoginRequested, family: HookEventFamilyBrowser},
		{event: HookBrowserTabOpened, family: HookEventFamilyBrowser},
		{event: HookBrowserTabClosed, family: HookEventFamilyBrowser},
	}
}

func browserHookEventDescriptors() map[HookEvent]EventDescriptor {
	out := make(map[HookEvent]EventDescriptor)
	for _, def := range browserHookEventDefinitions() {
		patch := "BrowserObservationPatch"
		if def.syncEligible {
			patch = "ControlPatch"
		}
		out[def.event] = EventDescriptor{
			Event:         def.event,
			Family:        def.family,
			SyncEligible:  def.syncEligible,
			PayloadSchema: "BrowserPayload",
			PatchSchema:   patch,
		}
	}
	return out
}

type BrowserTabOrigin struct {
	CreatorKind string `json:"creator_kind"`
	CreatorID   string `json:"creator_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Background  bool   `json:"background"`
}

// BrowserPayload excludes cookies, request headers, console text, login reasons and DOM content.
type BrowserPayload struct {
	PayloadBase
	HomeSessionID string            `json:"home_session_id"`
	Origin        *BrowserTabOrigin `json:"origin,omitempty"`
	Reason        string            `json:"reason,omitempty"`
	WorkspaceID   string            `json:"workspace_id"`
	ProfileID     string            `json:"profile_id"`
	TabID         string            `json:"tab_id"`
	SessionID     string            `json:"session_id,omitempty"`
	URL           string            `json:"url,omitempty"`
	Actor         string            `json:"actor,omitempty"`
	FromURL       string            `json:"from_url,omitempty"`
	ToURL         string            `json:"to_url,omitempty"`
	IsRedirect    bool              `json:"is_redirect,omitempty"`
	TopLevel      bool              `json:"top_level,omitempty"`
	VaultTainted  bool              `json:"vault_tainted,omitempty"`
}

type BrowserObservationPatch struct{}

func (p BrowserPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

func matchBrowser(m HookMatcher, p BrowserPayload) bool {
	return matchStringField(m.WorkspaceID, p.WorkspaceID)
}

func (p BrowserPayload) scrub(event HookEvent) BrowserPayload {
	p.Event = event
	keepPath := event == HookBrowserPreNavigate && !p.VaultTainted
	p.URL = scrubURL(p.URL, keepPath)
	p.FromURL = scrubURL(p.FromURL, keepPath)
	p.ToURL = scrubURL(p.ToURL, keepPath)
	return p
}

func scrubURL(raw string, keepPath bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	result := u.Scheme + "://" + u.Host
	if keepPath {
		result += u.EscapedPath()
	}
	return result
}

type BrowserNavigationPolicy struct {
	HasPreNavigateHook         bool  `json:"-"`
	PolicyVersion              int64 `json:"policy_version"`
	HasRequiredPreNavigateHook bool  `json:"has_required_pre_navigate_hook"`
	ChainTimeoutMS             int64 `json:"chain_timeout_ms"`
}

// AllowsUnavailable reports whether an offline relay can skip this check.
// A relay must retain the last required policy until a current policy replaces it.
func (p BrowserNavigationPolicy) AllowsUnavailable(lastVersion int64) bool {
	return p.PolicyVersion >= lastVersion && !p.HasRequiredPreNavigateHook
}

func (h *Hooks) BrowserPolicy(profileID, workspaceID string) BrowserNavigationPolicy {
	h.mu.RLock()
	defer h.mu.RUnlock()
	selected, _ := selectMatchingHooks(
		h.snapshot[HookBrowserPreNavigate],
		BrowserPayload{ProfileID: profileID, WorkspaceID: workspaceID},
		matchBrowser,
	)
	policy := BrowserNavigationPolicy{
		HasPreNavigateHook: len(selected) > 0,
		PolicyVersion:      h.Version(),
		ChainTimeoutMS:     browserHookTimeout(selected).Milliseconds(),
	}
	for _, hook := range selected {
		policy.HasRequiredPreNavigateHook = policy.HasRequiredPreNavigateHook || hook.Required
	}
	return policy
}

func browserHookTimeout(selected []*ResolvedHook) time.Duration {
	total := time.Second
	const limit = 30 * time.Second
	for _, hook := range selected {
		if hook.Timeout >= limit-total {
			return limit
		}
		total += hook.Timeout
	}
	return total
}

// DispatchBrowserPreNavigate runs once at the interception point before network access.
func (h *Hooks) DispatchBrowserPreNavigate(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.executeDispatch(
		ctx,
		HookBrowserPreNavigate,
		p.scrub(HookBrowserPreNavigate),
		dispatchConfig[BrowserPayload, ControlPatch]{
			match:  matchBrowser,
			apply:  applyNoop[BrowserPayload, ControlPatch],
			guard:  func(ctx context.Context, _ RegisteredHook, _ BrowserPayload, _ ControlPatch) error { return ctx.Err() },
			denied: func(patch ControlPatch) bool { return patch.Deny },
			denyErr: func(_ BrowserPayload, r dispatchReport) error {
				return hookDeniedByError(HookBrowserPreNavigate, r.DenySource, r.DenyReason)
			},
		},
	)
}

func (h *Hooks) dispatchBrowserObservation(
	ctx context.Context,
	event HookEvent,
	p BrowserPayload,
) (BrowserPayload, error) {
	return h.executeDispatch(ctx, event, p.scrub(event), dispatchConfig[BrowserPayload, BrowserObservationPatch]{
		match: matchBrowser, apply: applyNoop[BrowserPayload, BrowserObservationPatch],
	})
}

func (h *Hooks) DispatchBrowserNavigated(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.dispatchBrowserObservation(ctx, HookBrowserNavigated, p)
}
func (h *Hooks) DispatchBrowserConsoleError(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.dispatchBrowserObservation(ctx, HookBrowserConsoleError, p)
}
func (h *Hooks) DispatchBrowserControlTaken(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.dispatchBrowserObservation(ctx, HookBrowserControlTaken, p)
}
func (h *Hooks) DispatchBrowserLoginRequested(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.dispatchBrowserObservation(ctx, HookBrowserLoginRequested, p)
}

func (h *Hooks) DispatchBrowserTabOpened(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	return h.dispatchBrowserObservation(ctx, HookBrowserTabOpened, p)
}

func (h *Hooks) DispatchBrowserTabClosed(ctx context.Context, p BrowserPayload) (BrowserPayload, error) {
	p.URL = ""
	return h.dispatchBrowserObservation(ctx, HookBrowserTabClosed, p)
}
