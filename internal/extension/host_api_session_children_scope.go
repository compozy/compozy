package extensionpkg

import (
	"cmp"
	"context"
	"errors"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/worktree"
)

type hostAPISessionAnnotationStore interface {
	CountLiveInstanceChildren(context.Context, string) (int64, error)
	ChildWorktreeOccupied(context.Context, string, string) (bool, error)
	ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
	CompareAndSetSessionAnnotation(context.Context, store.SessionAnnotationUpdate) error
}

type hostAPIChildSessionManager interface {
	ListPage(context.Context, session.ListQuery) (session.ListPage, error)
	ValidateChildRuntime(context.Context, *session.CreateOpts) error
	ChildCeiling(context.Context, string) (*session.InstanceCeiling, error)
	CheckInstanceBudget(context.Context, string) error
	PublishSessionCatalogChanged(context.Context, string)
}

type hostAPIChildWorktrees interface {
	Get(context.Context, string, string) (*worktree.Worktree, error)
	BindChild(context.Context, string, string) (*worktree.Worktree, func(), error)
	ChildCheckoutBase(context.Context, string, string) (string, int, error)
	CreateOrAdoptChild(context.Context, string, worktree.CreateOptions) (*worktree.Worktree, bool, error)
	UndoChildCreation(context.Context, *worktree.Worktree) error
}

type hostAPISessionChildren struct {
	store     hostAPISessionAnnotationStore
	manager   hostAPIChildSessionManager
	worktrees hostAPIChildWorktrees
}

// WithHostAPISessionChildren wires annotation persistence and child-session provisioning.
func WithHostAPISessionChildren(
	annotations hostAPISessionAnnotationStore, manager hostAPIChildSessionManager, worktrees hostAPIChildWorktrees,
) HostAPIOption {
	return func(h *HostAPIHandler) {
		h.children = hostAPISessionChildren{store: annotations, manager: manager, worktrees: worktrees}
	}
}

func childSessionRPCError(status int, code, message string) error {
	return subprocess.NewRPCError(status, message, map[string]string{hostAPIErrorCodeKey: code})
}

func annotationConflictRPCError() error {
	return childSessionRPCError(HostAPIInvalidParamsCode, "annotation_conflict",
		"The session annotation conflicts with the requested operation")
}

func (h *HostAPIHandler) invocationSession(ctx context.Context, id string) (*session.Info, error) {
	inv, ok := h.activeToolInvocation(ctx, id)
	if !ok {
		return nil, childSessionRPCError(
			HostAPINotFoundCode,
			"invocation_not_found",
			"Active tool invocation not found",
		)
	}
	if inv.sessionID == "" {
		return nil, childSessionRPCError(HostAPIInvalidParamsCode, "parent_required", "The invocation needs a session")
	}
	if h.sessions == nil {
		return nil, unavailableRPCError(errors.New("session manager is not configured"))
	}
	info, err := h.sessions.Status(ctx, inv.sessionID)
	if err != nil {
		return nil, err
	}
	if info == nil || cmp.Or(info.ProfileID, store.DefaultProfileID) != hostAPIProfileID(ctx) {
		return nil, notFoundRPCError("session", inv.sessionID, session.ErrSessionNotFound)
	}
	if err := requireInvocationWorkspace(ctx, info); err != nil {
		return nil, err
	}
	return info, nil
}

func requireInvocationWorkspace(ctx context.Context, info *session.Info) error {
	boundID, bound, err := hostAPIBoundWorkspaceID(ctx)
	if err != nil {
		return err
	}
	if key, ok := hostAPIInstanceKeyFromContext(
		ctx,
	); ok && key.WorkspaceID != "" &&
		key.WorkspaceID != info.WorkspaceID {
		return notFoundRPCError("session", info.ID, session.ErrSessionNotFound)
	}
	if bound && info.WorkspaceID != boundID {
		return notFoundRPCError("session", info.ID, session.ErrSessionNotFound)
	}
	return nil
}

func requireAnnotationNamespace(ctx context.Context, namespace string) error {
	if namespace != hostAPIExtensionNameFromContext(ctx) {
		return childSessionRPCError(
			CapabilityDeniedCode, "capability_denied", "Annotation namespace must match the extension",
		)
	}
	return nil
}

func ownedSessionAnnotation(
	ctx context.Context, payload *apicontract.SessionAnnotationPayload,
) (*store.SessionAnnotation, error) {
	if payload == nil {
		return nil, nil
	}
	if err := requireAnnotationNamespace(ctx, payload.Namespace); err != nil {
		return nil, err
	}
	annotation := store.SessionAnnotation(*payload)
	if err := annotation.Validate(); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	return &annotation, nil
}

func parentPolicyRestricted() error {
	return childSessionRPCError(CapabilityDeniedCode, "parent_policy_restricted",
		"The parent session does not permit extension children.")
}
