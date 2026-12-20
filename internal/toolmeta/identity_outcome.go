package toolmeta

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	schemaPath = regexp.MustCompile(`/mcp/[^/]+/[^/]+\.json$`)
	agyCache   = regexp.MustCompile(`/\.local/share/agy-[^/]+/(.*/)?mcp/`)
)

// ClassifyInternalSchemaRead defaults to visible when replay lacks a trusted workspace root.
func ClassifyInternalSchemaRead(
	category ToolCategory,
	outcome ToolOutcome,
	target, workspaceRoot string,
	knownWorkspaceRoot bool,
) ToolVisibility {
	if category != CategoryRead {
		return VisibilityVisible
	}
	return classifyRead(
		outcome,
		target,
		IdentityInput{WorkspaceRoot: workspaceRoot, KnownWorkspaceRoot: knownWorkspaceRoot},
	)
}

func withinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(relative)
}

func classifyRead(outcome ToolOutcome, target string, in IdentityInput) ToolVisibility {
	if !in.KnownWorkspaceRoot || !filepath.IsAbs(in.WorkspaceRoot) || target == "" || failureVisible(outcome) {
		return VisibilityVisible
	}
	path := filepath.Clean(target)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cmp.Or(in.WorktreeRoot, in.WorkspaceRoot), path)
	}
	if withinRoot(in.WorkspaceRoot, path) || in.WorktreeRoot != "" && withinRoot(in.WorktreeRoot, path) {
		return VisibilityVisible
	}
	slash := filepath.ToSlash(path)
	if schemaPath.MatchString(slash) &&
		(agyCache.MatchString(slash) || in.CompozyHome == "" && strings.Contains(slash, "/.compozy/") ||
			filepath.IsAbs(in.CompozyHome) && withinRoot(in.CompozyHome, path)) {
		return VisibilityInternal
	}
	return VisibilityVisible
}

func failureVisible(outcome ToolOutcome) bool {
	return outcome == OutcomeDeclined || outcome == OutcomeTimedOut || outcome == OutcomeFailed
}

// MergeIdentity ranks display facts separately from terminal results and exact permission decisions.
func MergeIdentity(prev, next ToolIdentity) ToolIdentity {
	merged := prev
	if next.Strength > prev.Strength {
		merged = next
	} else if next.Strength == prev.Strength {
		merged.CanonicalToolID = cmp.Or(prev.CanonicalToolID, next.CanonicalToolID)
		merged.Category = cmp.Or(prev.Category, next.Category)
		merged.ToolKind = cmp.Or(prev.ToolKind, next.ToolKind)
		merged.MCPServer = cmp.Or(prev.MCPServer, next.MCPServer)
		merged.MCPTool = cmp.Or(prev.MCPTool, next.MCPTool)
		merged.Target = cmp.Or(prev.Target, next.Target)
	}
	merged.Outcome = cmp.Or(next.Outcome, prev.Outcome)
	if (prev.Outcome == OutcomeDeclined || prev.Outcome == OutcomeTimedOut || prev.Outcome == OutcomeCanceled) &&
		(next.Outcome == OutcomeFailed || next.Outcome == OutcomeCompleted) {
		merged.Outcome = prev.Outcome
	}
	merged.Visibility = cmp.Or(merged.Visibility, next.Visibility, prev.Visibility)
	if next.Visibility == VisibilityInternal && next.Target != "" && next.Target == merged.Target {
		merged.Visibility = VisibilityInternal
	}
	if failureVisible(merged.Outcome) {
		merged.Visibility = VisibilityVisible
	}
	return merged
}

// PermissionOutcome classifies a decision after the caller verifies the call ID.
func PermissionOutcome(decision, resolvedBy, originalDenialActor string) ToolOutcome {
	switch {
	case resolvedBy == "timeout" || resolvedBy == "repeat_denied" && originalDenialActor == "timeout":
		return OutcomeTimedOut
	case resolvedBy == "repeat_denied":
		return OutcomeDeclined
	case decision == "canceled":
		return OutcomeCanceled
	case decision == "reject-once" || decision == "reject-always":
		switch resolvedBy {
		case "user", "operator", "policy", "rule":
			return OutcomeDeclined
		}
	}
	return ""
}

// ExtractHostedResultOutcome accepts either an ACP rawOutput envelope or its retained contents.
func ExtractHostedResultOutcome(rawResult json.RawMessage, toolError bool) ToolOutcome {
	var envelope struct {
		RawOutput json.RawMessage `json:"rawOutput"`
		Output    json.RawMessage `json:"raw_output"`
	}
	if json.Unmarshal(rawResult, &envelope) == nil {
		if envelope.RawOutput != nil {
			rawResult = envelope.RawOutput
		} else if envelope.Output != nil {
			rawResult = envelope.Output
		}
	}
	type failure struct {
		Code    string   `json:"code"`
		Reasons []string `json:"reason_codes"`
	}
	var result struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Error *failure `json:"error"`
		} `json:"structuredContent"`
		Error *failure `json:"error"`
	}
	if json.Unmarshal(rawResult, &result) == nil {
		if err := cmp.Or(result.Structured.Error, result.Error); err != nil {
			outcome := OutcomeFailed
			for _, code := range append(err.Reasons, err.Code) {
				switch code {
				case "approval_timed_out":
					return OutcomeTimedOut
				case "approval_canceled":
					outcome = OutcomeCanceled
				case "policy_denied",
					"approval_self_denied",
					"self_target_denied",
					"session_denied",
					"workspace_access_denied",
					"hook_denied",
					"visibility_denied":
					if outcome != OutcomeCanceled {
						outcome = OutcomeDeclined
					}
				}
			}
			return outcome
		}
	}
	if toolError || result.IsError {
		return OutcomeFailed
	}
	return OutcomeCompleted
}
