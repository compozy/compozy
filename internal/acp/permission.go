package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

const (
	permissionSourcePolicy       = "policy"
	permissionSourceRule         = "rule"
	permissionSourceInspection   = "inspection"
	permissionSourceRepeatDenied = "repeat_denied"
	permissionActorProvider      = "provider"
	permissionActorTimeout       = "timeout"
	// permissionActorSystem marks daemon-originated Compozy tool approvals.
	permissionActorSystem = "system"
	// PermissionRequestIDMetaKey pins the externally addressable permission request ID in ACP metadata.
	PermissionRequestIDMetaKey = "request_id"
	// PermissionTurnIDMetaKey carries the daemon's original turn ID. An empty value means the origin is unknown.
	PermissionTurnIDMetaKey = "compozy_turn_id"
	// PermissionToolIDMetaKey preserves the canonical Compozy tool identity for attention projections.
	PermissionToolIDMetaKey = "compozy_tool_id"
)

var (
	// ErrPermissionDenied reports that the configured static policy rejected an operation.
	ErrPermissionDenied = errors.New("acp: permission denied")
	// ErrInvalidPath reports malformed tool paths rejected before filesystem access.
	ErrInvalidPath = errors.New("acp: invalid path")
	// ErrPathOutsideWorkspace reports that a requested path escapes the session root.
	ErrPathOutsideWorkspace = errors.New("acp: path outside session workspace")
	// ErrPendingPermissionNotFound reports that no waiting permission request matched the approval request.
	ErrPendingPermissionNotFound = errors.New("acp: pending permission not found")
	ErrPendingPermissionExpired  = fmt.Errorf("%w: permission request expired", ErrPendingPermissionNotFound)
	// ErrPendingPermissionConflict reports that a fallback lookup by turn ID matched multiple pending requests.
	ErrPendingPermissionConflict = errors.New("acp: pending permission lookup is ambiguous")
	// ErrPermissionDecisionUnsupported reports a persisted decision that the provider did not offer.
	ErrPermissionDecisionUnsupported = errors.New("acp: permission decision unsupported")
)

type permissionPolicy struct {
	repeatGate         RepeatGate
	inspectionPatterns func(context.Context) [][]string
	rules              []compozyconfig.PermissionRule
	mode               compozyconfig.PermissionMode
	root               string
	roots              []string
	nativeAgy          bool
	homeRoot           string
	requireToolGateway bool
}

// ApproveRequest resolves one pending permission request.
type ApproveRequest struct {
	RequestID  string `json:"request_id,omitempty"`
	TurnID     string `json:"turn_id,omitempty"`
	Decision   string `json:"decision"`
	ResolvedBy string `json:"-"`
	// Resolver names the agent that decides. It is nil for a person or a device.
	Resolver *store.InteractionResolver `json:"-"`
}

// RequestPermissionRequest asks the session permission bridge for a tool-call decision.
type RequestPermissionRequest = acpsdk.RequestPermissionRequest

// RequestPermissionResponse reports the selected or canceled permission outcome.
type RequestPermissionResponse = acpsdk.RequestPermissionResponse

// Validate ensures the approval request can be matched to a pending permission.
func (r ApproveRequest) Validate() error {
	if strings.TrimSpace(r.RequestID) == "" && strings.TrimSpace(r.TurnID) == "" {
		return errors.New("acp: request_id or turn_id is required")
	}
	if _, err := parsePermissionDecision(r.Decision); err != nil {
		return err
	}
	return nil
}

type permissionEventRaw struct {
	RequestID string                  `json:"request_id"`
	ToolID    string                  `json:"tool_id,omitempty"`
	Decision  string                  `json:"decision,omitempty"`
	ToolInput json.RawMessage         `json:"tool_input,omitempty"`
	Options   []permissionEventOption `json:"options,omitempty"`
	ToolCall  permissionToolCallRaw   `json:"tool_call"`
}

type permissionEventOption struct {
	Decision string `json:"decision,omitempty"`
	OptionID string `json:"option_id"`
	Kind     string `json:"kind"`
	Label    string `json:"label,omitempty"`
}

type permissionToolCallRaw struct {
	ID        string                    `json:"id"`
	Kind      string                    `json:"kind,omitempty"`
	Title     string                    `json:"title,omitempty"`
	Status    string                    `json:"status,omitempty"`
	Locations []acpsdk.ToolCallLocation `json:"locations,omitempty"`
}

func newPermissionPolicy(
	mode compozyconfig.PermissionMode,
	root string,
	additionalRoots ...string,
) (permissionPolicy, error) {
	effectiveMode := mode
	if effectiveMode == "" {
		effectiveMode = compozyconfig.PermissionModeApproveReads
	}
	if err := effectiveMode.Validate("permissions.mode"); err != nil {
		return permissionPolicy{}, err
	}

	primaryRoot, err := canonicalPermissionRoot(root, "permission root")
	if err != nil {
		return permissionPolicy{}, err
	}
	roots := []string{primaryRoot}
	seen := map[string]struct{}{primaryRoot: {}}
	for index, additionalRoot := range additionalRoots {
		if strings.TrimSpace(additionalRoot) == "" {
			continue
		}
		canonicalRoot, err := canonicalPermissionRoot(
			additionalRoot,
			fmt.Sprintf("additional permission root[%d]", index),
		)
		if err != nil {
			return permissionPolicy{}, err
		}
		if _, exists := seen[canonicalRoot]; exists {
			continue
		}
		seen[canonicalRoot] = struct{}{}
		roots = append(roots, canonicalRoot)
	}

	return permissionPolicy{
		mode:     effectiveMode,
		root:     primaryRoot,
		roots:    roots,
		homeRoot: permissionHomeRoot(roots),
	}, nil
}

func permissionHomeRoot(roots []string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	info, err := os.Stat(home)
	if err != nil {
		return ""
	}
	for _, root := range roots {
		if dir, statErr := os.Stat(root); statErr == nil && os.SameFile(dir, info) {
			return root
		}
	}
	return ""
}

func canonicalPermissionRoot(root string, label string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("acp: resolve %s: %w", label, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("acp: evaluate %s %q: %w", label, absRoot, err)
	}
	return filepath.Clean(resolvedRoot), nil
}

func (p permissionPolicy) authorize(op permissionOperation) error {
	if p.isAllowed(op) {
		return nil
	}
	return fmt.Errorf("%w: %s blocked by %s", ErrPermissionDenied, op, p.mode)
}

func (p permissionPolicy) isAllowed(op permissionOperation) bool {
	switch p.mode {
	case compozyconfig.PermissionModeApproveAll:
		return true
	case compozyconfig.PermissionModeApproveEdits, compozyconfig.PermissionModeAuto:
		return op == permissionReadTextFile || op == permissionWriteTextFile
	case compozyconfig.PermissionModeApproveReads:
		return op == permissionReadTextFile
	case compozyconfig.PermissionModeDenyAll:
		return false
	default:
		return false
	}
}

func (p permissionPolicy) permissionDecision(request acpsdk.RequestPermissionRequest) (permissionDecision, bool) {
	decision, interactive, _ := p.permissionDecisionSource(request)
	return decision, interactive
}

func (p permissionPolicy) permissionDecisionSource(
	request acpsdk.RequestPermissionRequest,
) (permissionDecision, bool, string) {
	return p.decide(context.Background(), request, true)
}

// daemonPermissionDecisionSource decides a daemon-originated Compozy tool
// approval. Permission rules cover only what a provider asks, so they never
// apply here; the level alone decides.
func (p permissionPolicy) daemonPermissionDecisionSource(
	request acpsdk.RequestPermissionRequest,
) (permissionDecision, bool, string) {
	return p.decide(context.Background(), request, false)
}

func (p permissionPolicy) decide(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
	providerRequest bool,
) (permissionDecision, bool, string) {
	allowOutsideRoots := providerRequest && p.nativeAgyFilePermission(request.ToolCall.Kind.Ptr())
	locations, _ := request.ToolCall.Locations.Value()
	paths, err := p.resolveRequestPathList(locations, allowOutsideRoots)
	if err != nil || p.mode == compozyconfig.PermissionModeDenyAll {
		return decisionRejectOnce, false, permissionSourcePolicy
	}
	if providerRequest {
		if decision, matched := p.ruleDecision(request, paths); matched {
			return decision, false, permissionSourceRule
		}
		if p.inspection(ctx, &request.ToolCall) {
			return decisionAllowOnce, false, permissionSourceInspection
		}
	}
	decision, interactive := p.levelDecision(&request.ToolCall, paths)
	return decision, interactive, permissionSourcePolicy
}

func (p permissionPolicy) nativeAgyFilePermission(kind *acpsdk.ToolKind) bool {
	return p.nativeAgy && p.mode == compozyconfig.PermissionModeApproveAll && kind != nil &&
		(*kind == acpsdk.ToolKindRead || *kind == acpsdk.ToolKindEdit)
}

func (p permissionPolicy) levelDecision(call *acpsdk.ToolCallUpdate, paths []string) (permissionDecision, bool) {
	kind, _ := call.Kind.Value()
	switch p.mode {
	case compozyconfig.PermissionModeApproveAll:
		return decisionAllowOnce, false
	case compozyconfig.PermissionModeApproveEdits, compozyconfig.PermissionModeAuto:
		if kind == acpsdk.ToolKindRead {
			return decisionAllowOnce, false
		}
		// An edit is approved only when every target location passed containment.
		if kind == acpsdk.ToolKindEdit && len(paths) > 0 {
			locations, _ := call.Locations.Value()
			for i, resolved := range paths {
				if p.sensitiveHomeEdit(locations[i].Path, resolved) {
					return decisionPending, true
				}
			}
			return decisionAllowOnce, false
		}
		return decisionPending, true
	case compozyconfig.PermissionModeApproveReads:
		if kind == acpsdk.ToolKindRead {
			return decisionAllowOnce, false
		}
		return decisionPending, true
	default:
		return decisionRejectOnce, false
	}
}

func (p permissionPolicy) resolvePath(requestPath string) (string, error) {
	return p.resolveRequestPath(requestPath, false)
}

func (p permissionPolicy) absoluteRequestPath(requestPath string) string {
	target := strings.TrimSpace(requestPath)
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return filepath.Join(p.root, target)
}

func (p permissionPolicy) resolveRequestPath(requestPath string, allowOutsideRoots bool) (string, error) {
	target := strings.TrimSpace(requestPath)
	if target == "" {
		return "", fmt.Errorf("%w: request path is required", ErrInvalidPath)
	}
	if strings.ContainsRune(target, 0) {
		return "", fmt.Errorf("%w: request path contains NUL byte", ErrInvalidPath)
	}

	resolvedTarget, unresolvedLink, err := resolveExistingAwarePath(p.absoluteRequestPath(target))
	if err != nil {
		return "", err
	}
	if allowOutsideRoots {
		return resolvedTarget, nil
	}
	if unresolvedLink {
		return "", fmt.Errorf(
			"%w: %s uses a symbolic link with a missing target",
			ErrPathOutsideWorkspace,
			requestPath,
		)
	}
	if _, allowed := p.allowedRoot(resolvedTarget); !allowed {
		return "", fmt.Errorf("%w: %s", ErrPathOutsideWorkspace, requestPath)
	}

	return resolvedTarget, nil
}

// allowedRoot returns the approved root that contains a resolved path.
func (p permissionPolicy) allowedRoot(target string) (string, bool) {
	roots := p.roots
	if len(roots) == 0 {
		roots = []string{p.root}
	}
	for _, root := range roots {
		if isWithinRoot(root, target) {
			return root, true
		}
	}
	return "", false
}

func (p permissionPolicy) resolvePathList(locations []acpsdk.ToolCallLocation) ([]string, error) {
	return p.resolveRequestPathList(locations, false)
}

func (p permissionPolicy) resolveRequestPathList(
	locations []acpsdk.ToolCallLocation,
	allowOutsideRoots bool,
) ([]string, error) {
	if len(locations) == 0 {
		return nil, nil
	}

	resolved := make([]string, 0, len(locations))
	for _, location := range locations {
		path, err := p.resolveRequestPath(location.Path, allowOutsideRoots)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, path)
	}
	return resolved, nil
}

// resolveExistingAwarePath resolves the links of the deepest existing part of target and keeps the
// missing part as written. It also reports a symbolic link with a missing target: a write follows
// that link, so the returned path does not show where the file would appear.
func resolveExistingAwarePath(target string) (string, bool, error) {
	cleanTarget := filepath.Clean(target)
	existing, unresolvedLink, err := firstExistingAncestor(cleanTarget)
	if err != nil {
		return "", false, err
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", false, fmt.Errorf("acp: evaluate request path %q: %w", existing, err)
	}
	missing, err := filepath.Rel(existing, cleanTarget)
	if err != nil {
		return "", false, fmt.Errorf("acp: resolve ancestor relationship for %q: %w", cleanTarget, err)
	}
	return filepath.Join(resolved, missing), unresolvedLink, nil
}

// firstExistingAncestor returns the deepest existing part of path, and whether the walk to it
// passed a symbolic link with a missing target.
func firstExistingAncestor(path string) (string, bool, error) {
	current := filepath.Clean(path)
	unresolvedLink := false
	for {
		if _, err := os.Stat(current); err == nil {
			return current, unresolvedLink, nil
		} else if !os.IsNotExist(err) {
			return "", false, fmt.Errorf("acp: stat request path %q: %w", current, err)
		}
		// Windows reports a directory junction as an irregular file.
		if info, err := os.Lstat(current); err == nil {
			unresolvedLink = unresolvedLink || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
		} else if !os.IsNotExist(err) {
			return "", false, fmt.Errorf("acp: inspect request path %q: %w", current, err)
		}

		next := filepath.Dir(current)
		if next == current {
			return "", false, fmt.Errorf("acp: no existing ancestor for %q", path)
		}
		current = next
	}
}

func isWithinRoot(root, target string) bool {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	if cleanRoot == cleanTarget {
		return true
	}
	return strings.HasPrefix(cleanTarget, cleanRoot+string(os.PathSeparator))
}

func parsePermissionDecision(raw string) (permissionDecision, error) {
	switch permissionDecision(strings.TrimSpace(raw)) {
	case decisionAllowOnce,
		PermissionDecisionAllowSession,
		decisionAllowAlways,
		decisionRejectOnce,
		decisionRejectAlways:
		return permissionDecision(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("acp: invalid decision %q", raw)
	}
}
