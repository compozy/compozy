package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/events"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

var errWorkspaceScopedResourceNotFound = errors.New("api: workspace-scoped resource not found")

type workspaceScope struct {
	Resolved   workspacepkg.ResolvedWorkspace
	ID         string
	RegistryID string
	// AllUserProfiles marks a User session route read under the all-profiles lens; the routed
	// session's own profile becomes the concrete scope profile.
	AllUserProfiles bool
	// Profile is the profile scope a session route was authorized in; zero for routes without a session.
	Profile profilepkg.ReadScope
}

func (s *workspaceScope) SessionWorkspaceID() string {
	return strings.TrimSpace(s.RegistryID)
}

func (h *BaseHandlers) resolveWorkspaceScope(c *gin.Context) (workspaceScope, bool) {
	if c == nil {
		return workspaceScope{}, false
	}
	workspaceRef := workspaceRefFromRoute(c)
	if !h.RequireProjectReference(c, workspaceRef) {
		return workspaceScope{}, false
	}
	if workspaceRef == "" {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("%s: workspace_id path is required", h.transportName()))
		return workspaceScope{}, false
	}
	if h.Workspaces == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			fmt.Errorf("%s: %w", h.transportName(), workspacepkg.ErrWorkspaceResolverUnavailable),
		)
		return workspaceScope{}, false
	}
	if workspacepkg.ParseRef(workspaceRef).Kind == workspacepkg.RefUser {
		profile, err := h.resolveProfileReadScope(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return workspaceScope{}, false
		}
		if profile.AllProfiles {
			// Reading one existing User session under the all-profiles lens is allowed; the session
			// supplies the concrete profile (USW BR-7). Collection routes still need one profile.
			if routeSessionID(c) == "" {
				h.respondError(
					c,
					http.StatusBadRequest,
					errors.New("session routes in the User scope require one profile"),
				)
				return workspaceScope{}, false
			}
			return workspaceScope{
				Resolved:        workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser},
				AllUserProfiles: true,
			}, true
		}
		return workspaceScope{
			Resolved: workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser, ProfileID: profile.ProfileID},
		}, true
	}
	resolved, err := h.Workspaces.Resolve(c.Request.Context(), workspaceRef)
	if errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) && allowsMissingWorkspace(c) {
		var registration workspacepkg.Workspace
		registration, err = h.Workspaces.Get(c.Request.Context(), workspaceRef)
		registration.RootMissing = true
		resolved = workspacepkg.ResolvedWorkspace{
			Workspace: registration, WorkspaceID: registration.ID, Scope: workspacepkg.ScopeWorkspace,
		}
		c.Set("workspace_root_missing", registration.ID)
	}
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return workspaceScope{}, false
	}
	workspaceID := strings.TrimSpace(resolved.WorkspaceID)
	if workspaceID == "" {
		h.respondError(
			c,
			http.StatusInternalServerError,
			fmt.Errorf("%s: resolved workspace_id is empty", h.transportName()),
		)
		return workspaceScope{}, false
	}
	registryID := strings.TrimSpace(resolved.ID)
	if registryID == "" {
		h.respondError(
			c,
			http.StatusInternalServerError,
			fmt.Errorf("%s: resolved workspace registry id is empty", h.transportName()),
		)
		return workspaceScope{}, false
	}
	return workspaceScope{Resolved: resolved, ID: workspaceID, RegistryID: registryID}, true
}

func allowsMissingWorkspace(c *gin.Context) bool {
	if c.Request.Method == http.MethodGet {
		return true
	}
	if c.Request.Method == http.MethodDelete && strings.HasSuffix(c.FullPath(), "/worktrees/:worktree_id") {
		return true
	}
	return routeSessionID(c) != "" && c.Request.Method == http.MethodPost &&
		(strings.HasSuffix(c.FullPath(), "/stop") || strings.HasSuffix(c.FullPath(), "/archive") ||
			strings.HasSuffix(c.FullPath(), "/rewind") || strings.HasSuffix(c.FullPath(), "/rewind/preview"))
}

const workspaceRootMissingCode = "workspace_root_missing"

// SessionDirectoryMissingDiagnostics reports a catalog row whose session directory is gone.
// The row stays readable and removable; only historical execution surfaces are unavailable.
func SessionDirectoryMissingDiagnostics(sessionID string) []contract.DiagnosticItem {
	if sessionID == "" {
		return nil
	}
	return []contract.DiagnosticItem{{
		ID: "session_directory_missing:" + sessionID, Code: contract.CodeSessionDirectoryMissing,
		Severity: contract.SeverityWarn, Category: contract.CategorySession, DataFreshness: contract.FreshnessLive,
		Title:    "Session folder is missing",
		Message:  "The session record exists but its folder is gone. You can inspect or remove the session.",
		Evidence: map[string]any{"session_id": sessionID},
	}}
}

// decorateOrphanedSessionDiagnostics gives every catalog row whose session
// directory is gone the same diagnostic the detail routes report. The list and
// the detail must agree: a row that reads as `orphaned` in one surface and
// carries no diagnostic in the other tells the operator two different stories
// about the same session.
func decorateOrphanedSessionDiagnostics(payloads []contract.SessionPayload) {
	for index := range payloads {
		if payloads[index].State != session.StateOrphaned {
			continue
		}
		payloads[index].Diagnostics = append(
			payloads[index].Diagnostics,
			SessionDirectoryMissingDiagnostics(payloads[index].ID)...,
		)
	}
}

// MissingWorkspaceDiagnostics describes unavailable execution files without invalidating retained state.
func MissingWorkspaceDiagnostics(workspaceID string) []contract.DiagnosticItem {
	if workspaceID == "" {
		return nil
	}
	return []contract.DiagnosticItem{{
		ID: "workspace_root_missing:" + workspaceID, Code: workspaceRootMissingCode,
		Severity: "warn", Category: events.ComponentSession, DataFreshness: "live",
		Title:    "Workspace folder is missing",
		Message:  "The workspace folder is missing. Session state is retained; stop and archive remain available.",
		Evidence: map[string]any{workspaceIDKey: workspaceID},
	}}
}

func workspaceRefFromRoute(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if value := strings.TrimSpace(c.Param("workspace_id")); value != "" {
		return value
	}
	return strings.TrimSpace(c.Param("id"))
}

func (h *BaseHandlers) requireSessionInWorkspace(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (*session.Info, error) {
	if h == nil || h.Sessions == nil {
		return nil, errors.New("api: sessions are required")
	}
	trimmedSessionID := strings.TrimSpace(sessionID)
	if trimmedSessionID == "" {
		return nil, errors.New("api: session_id is required")
	}
	info, err := h.Sessions.Status(ctx, trimmedSessionID)
	if err != nil {
		return nil, err
	}
	if info == nil || info.Type == session.SessionTypeTriage ||
		strings.TrimSpace(info.WorkspaceID) != strings.TrimSpace(workspaceID) {
		return nil, errWorkspaceScopedResourceNotFound
	}
	return info, nil
}

func (h *BaseHandlers) requireSessionInProfile(
	c *gin.Context,
	info *session.Info,
	scope profilepkg.ReadScope,
) bool {
	if info == nil || info.Type == session.SessionTypeTriage || !scope.Matches(info.ProfileID) {
		h.respondError(c, http.StatusNotFound, errWorkspaceScopedResourceNotFound)
		return false
	}
	return true
}

func statusForWorkspaceScopedResourceError(err error) int {
	if errors.Is(err, errWorkspaceScopedResourceNotFound) {
		return http.StatusNotFound
	}
	return StatusForSessionError(err)
}

// routeSessionInWorkspace authorizes a session runtime route (prompt, stream, transcript, queue,
// and the rest of the per-session surface). An operator request that selects no profile acts in
// the owner profile it identified by session id.
func (h *BaseHandlers) routeSessionInWorkspace(
	c *gin.Context,
) (workspaceScope, string, *session.Info, bool) {
	return h.routeSessionInProfile(c, false)
}

// routeScopedSessionInWorkspace authorizes a catalog detail or lifecycle route (get, rename,
// delete, stop, archive, later, parent, rewind, monitors, descendants, links, processes). These
// stay scoped reads: an operator request that selects no profile resolves the default profile.
func (h *BaseHandlers) routeScopedSessionInWorkspace(
	c *gin.Context,
) (workspaceScope, string, *session.Info, bool) {
	return h.routeSessionInProfile(c, true)
}

func (h *BaseHandlers) routeSessionInProfile(
	c *gin.Context,
	scopedWithoutSelection bool,
) (workspaceScope, string, *session.Info, bool) {
	return h.routeSessionInProfileOrError(c, scopedWithoutSelection, errWorkspaceScopedResourceNotFound)
}

func (h *BaseHandlers) routeSessionInProfileOrError(
	c *gin.Context,
	scopedWithoutSelection bool,
	missing error,
) (workspaceScope, string, *session.Info, bool) {
	scope, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return workspaceScope{}, "", nil, false
	}
	sessionID := strings.TrimSpace(c.Param("session_id"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.Param("id"))
	}
	if sessionID == "" {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("%s: session_id path is required", h.transportName()))
		return workspaceScope{}, "", nil, false
	}
	info, err := h.requireSessionInWorkspace(c.Request.Context(), scope.SessionWorkspaceID(), sessionID)
	if err != nil {
		h.respondError(c, statusForWorkspaceScopedResourceError(err), err)
		return workspaceScope{}, "", nil, false
	}
	if !scope.bindUserSessionProfile(c, info.ProfileID, scopedWithoutSelection) {
		h.respondError(c, http.StatusNotFound, missing)
		return workspaceScope{}, "", nil, false
	}
	profile, err := h.sessionProfileScope(c, info.ProfileID, !scopedWithoutSelection)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return workspaceScope{}, "", nil, false
	}
	if info == nil || info.Type == session.SessionTypeTriage || !profile.Matches(info.ProfileID) {
		h.respondError(c, http.StatusNotFound, missing)
		return workspaceScope{}, "", nil, false
	}
	scope.Profile = profile
	return scope, sessionID, info, true
}

// A phone cannot send a profile selector with an answer. For an admitted runtime operation,
// bind the User workspace to the session owner as for a project. sessionProfileScope still
// checks the caller, explicit selectors and the read-only use of all_profiles.
func (s *workspaceScope) bindUserSessionProfile(c *gin.Context, owner string, scoped bool) bool {
	if s.Resolved.Scope != workspacepkg.ScopeUser {
		return true
	}
	operation, phone := mobileOperation(c)
	if s.AllUserProfiles || (phone && !operation.Managed && !scoped) {
		s.Resolved.ProfileID = owner
	}
	return s.Resolved.ProfileID == owner
}

// sessionProfileScope resolves the profile a request for one identified session acts in; the
// session's own profile is authoritative (#1193). A selected profile (profile=, or the binding of
// an authenticated agent session) must own the session and all_profiles admits reads only. An
// operator request that selects nothing acts in the owner profile when actInOwner is set, and
// otherwise resolves the default profile like every scoped read. A phone manages sessions of the
// default profile only, so its management operations never act in another owner profile.
func (h *BaseHandlers) sessionProfileScope(
	c *gin.Context,
	ownerProfileID string,
	actInOwner bool,
) (profilepkg.ReadScope, error) {
	allProfiles, err := parseBoolQuery(c, "all_profiles")
	if err != nil {
		return profilepkg.ReadScope{}, fmt.Errorf("%w: %v", profilepkg.ErrInvalidInput, err)
	}
	if actInOwner && !mobileManagement(c) && strings.TrimSpace(c.Query("profile")) == "" && !allProfiles &&
		!hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		if _, err := h.resolveProfileReadCaller(c, ""); err != nil {
			return profilepkg.ReadScope{}, err
		}
		return profilepkg.ReadScope{ProfileID: strings.TrimSpace(ownerProfileID)}, nil
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead:
		return h.resolveProfileReadScope(c)
	default:
		return h.resolveProfileMutationScope(c)
	}
}

// RequireRouteSessionInWorkspace validates that the route session id belongs to
// the workspace route scope before transport-specific handlers open the session.
func (h *BaseHandlers) RequireRouteSessionInWorkspace(c *gin.Context) (string, bool) {
	_, sessionID, _, ok := h.routeSessionInWorkspace(c)
	return sessionID, ok
}

func routeSessionID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if sessionID := strings.TrimSpace(c.Param("session_id")); sessionID != "" {
		return sessionID
	}
	if strings.Contains(c.FullPath(), "/sessions/:id") {
		return strings.TrimSpace(c.Param("id"))
	}
	return ""
}
