package acp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/bmatcuk/doublestar"
	acpsdk "github.com/coder/acp-go-sdk"
)

// permissionRuleDecisionDeny is the permission_rules decision that rejects a matching request.
const permissionRuleDecisionDeny = "deny"

func (p permissionPolicy) ruleDecision(
	request acpsdk.RequestPermissionRequest,
	paths []string,
) (permissionDecision, bool) {
	kind, _ := request.ToolCall.Kind.Value()
	allowed := false
	for _, rule := range p.rules {
		if rule.Kind != "" && string(kind) != rule.Kind {
			continue
		}
		if rule.Path != "" && !p.rulePathsMatch(rule, paths) {
			continue
		}

		if rule.Decision == permissionRuleDecisionDeny {
			return decisionRejectOnce, true
		}
		allowed = true
	}
	return decisionAllowOnce, allowed
}

// An allow must cover the entire operation; any denied location vetoes it.
func (p permissionPolicy) rulePathsMatch(rule compozyconfig.PermissionRule, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	allow := rule.Decision == "allow"
	for _, location := range paths {
		relative, err := filepath.Rel(p.root, location)
		match := false
		if err == nil {
			pattern, target := rule.Path, filepath.ToSlash(relative)
			if !allow {
				// Case-insensitive volumes resolve SECRETS/key to secrets/key, so a deny
				// rule matches regardless of case; over-matching a deny only narrows.
				pattern, target = strings.ToLower(pattern), strings.ToLower(target)
			}
			match, err = doublestar.Match(pattern, target)
		}
		matched := err == nil && match
		if allow && !matched {
			return false
		}
		if !allow && matched {
			return true
		}
	}
	return allow
}

type permissionDecisionSourceHost interface {
	PermissionDecisionSource(acpsdk.RequestPermissionRequest) (PermissionDecision, bool, string)
	DaemonPermissionDecisionSource(acpsdk.RequestPermissionRequest) (PermissionDecision, bool, string)
}

// resolveHostPermissionDecision applies permission rules only to provider-asked
// requests. Daemon-originated Compozy tool approvals are identified by their call
// path (the system actor), never by request metadata a provider could forge.
func resolveHostPermissionDecision(
	ctx context.Context,
	host ToolHost,
	request acpsdk.RequestPermissionRequest,
	actor string,
) (PermissionDecision, bool, string) {
	if local, ok := host.(*localToolHost); ok {
		return local.permissions.decide(ctx, request, actor != permissionActorSystem)
	}
	if sourced, ok := host.(permissionDecisionSourceHost); ok {
		if actor == permissionActorSystem {
			return sourced.DaemonPermissionDecisionSource(request)
		}
		return sourced.PermissionDecisionSource(request)
	}
	decision, interactive := host.PermissionDecision(request)
	return decision, interactive, permissionSourcePolicy
}

func (p *AgentProcess) automaticPermissionOutcome(requestID string, request acpsdk.RequestPermissionRequest,
	decision permissionDecision, source string) (acpsdk.RequestPermissionOutcome, permissionDecision, json.RawMessage) {
	options := request.Options
	if source == permissionSourceRule || source == permissionSourceInspection {
		// A rule grants or rejects one operation, never a provider-wide remembered grant.
		options = slices.DeleteFunc(slices.Clone(options), func(option acpsdk.PermissionOption) bool {
			return option.Kind == acpsdk.PermissionOptionKindAllowAlways ||
				option.Kind == acpsdk.PermissionOptionKindRejectAlways
		})
	}
	outcome, applied := selectPermissionOutcome(options, decision)
	if applied == "" {
		applied = decisionCanceled
	}
	raw := buildPermissionEventRaw(requestID, applied, request)
	if source == permissionSourceRule {
		locations, _ := request.ToolCall.Locations.Value()
		kind, _ := request.ToolCall.Kind.Value()
		paths, err := p.permissions.resolveRequestPathList(
			locations,
			p.permissions.nativeAgyFilePermission(request.ToolCall.Kind.Ptr()),
		)
		if err == nil {
			for index, rule := range p.permissions.rules {
				if rule.Kind != "" && string(kind) != rule.Kind {
					continue
				}
				if rule.Path != "" && !p.permissions.rulePathsMatch(rule, paths) {
					continue
				}
				if (rule.Decision == permissionRuleDecisionDeny) != (decision == decisionRejectOnce) {
					continue
				}
				var payload map[string]json.RawMessage
				if json.Unmarshal(raw, &payload) != nil {
					break
				}
				encodedRule, err := json.Marshal(map[string]any{
					"index":    index,
					"kind":     rule.Kind,
					"path":     rule.Path,
					"decision": rule.Decision,
				})
				if err != nil {
					break
				}
				payload["permission_rule"] = encodedRule
				if encoded, err := json.Marshal(payload); err == nil {
					raw = encoded
				}
				break
			}
		}
	}
	return outcome, applied, raw
}

func (p *AgentProcess) permissionModeDegraded(caps Caps) bool {
	return !p.hasProviderGate() && p.providerReviewerMissing(caps)
}

func (p *AgentProcess) providerReviewerMissing(caps Caps) bool {
	if p.permissions.mode != compozyconfig.PermissionModeAuto {
		return false
	}
	if p.reviewerMode == "" || compozyconfig.IsUnrestrictedACPMode(p.permissionModeProvider(), p.reviewerMode) {
		return true
	}
	for _, option := range caps.ConfigOptions {
		if option.ID == sessionConfigModeKey {
			return strings.TrimSpace(option.CurrentValueID) != p.reviewerMode
		}
	}
	return true
}

func (p *AgentProcess) permissionModeProvider() string {
	if p.modeProviderName != "" {
		return p.modeProviderName
	}
	return p.providerName
}
