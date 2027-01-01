package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"math"
	"strings"
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

const childCheckoutUndoTimeout = 30 * time.Second

var childWorkspaceHashSeed = maphash.MakeSeed()

type childCreationIntent struct {
	LandingWorktreeID string `json:"landing_worktree_id,omitempty"`
	ParentID          string `json:"parent_session_id"`
	Agent             string `json:"agent"`
	WorktreeID        string `json:"worktree_id,omitempty"`
	WorktreeName      string `json:"worktree_name,omitempty"`
}

type childCreationReceipt struct {
	Owner  string                                      `json:"owner,omitempty"`
	Intent childCreationIntent                         `json:"intent"`
	Result extensioncontract.SessionsChildCreateResult `json:"result"`
}

func (h *HostAPIHandler) handleSessionsChildCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.SessionsChildCreateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := normalizeChildCreateParams(&params); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	parent, err := h.invocationSession(ctx, params.InvocationID)
	if err != nil {
		return nil, err
	}
	if parent.WorkspaceID == "" {
		return nil, invalidParamsRPCError(errors.New("the parent must belong to a workspace"))
	}
	if h.children.manager == nil || h.children.store == nil {
		return nil, unavailableRPCError(errors.New("child session service is not configured"))
	}
	annotation, err := ownedSessionAnnotation(ctx, &params.Annotation)
	if err != nil {
		return nil, err
	}
	hash := maphash.String(childWorkspaceHashSeed, parent.WorkspaceID)
	lock := &h.childCreateMu[hash%uint64(len(h.childCreateMu))]
	lock.Lock()
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return h.createOrReplayChild(ctx, &params, parent, annotation)
}

func normalizeChildCreateParams(params *extensioncontract.SessionsChildCreateParams) error {
	params.Agent = strings.TrimSpace(params.Agent)
	params.Name = strings.TrimSpace(params.Name)
	if params.Agent == "" {
		return errors.New("agent is required")
	}
	if id := params.LandingWorktreeID; id != "" {
		if strings.TrimSpace(id) != id || params.WorktreeID != "" ||
			(params.Worktree != nil && params.Worktree.Base != worktree.CallerHeadBase) {
			return errors.New("use a landing worktree with a shared checkout or caller_head")
		}
	}
	if params.WorktreeID != "" {
		if params.Worktree != nil {
			return errors.New("specify either worktree or worktree_id")
		}
		params.WorktreeID = strings.TrimSpace(params.WorktreeID)
		if params.WorktreeID == "" {
			return errors.New("worktree_id cannot be blank")
		}
	}
	if params.Worktree == nil {
		return nil
	}
	wt := params.Worktree
	wt.ID, wt.Name = strings.TrimSpace(wt.ID), strings.TrimSpace(wt.Name)
	wt.Branch, wt.Base = strings.TrimSpace(wt.Branch), strings.TrimSpace(wt.Base)
	if wt.Name == "" || wt.Branch == "" || wt.Base == "" {
		return errors.New("worktree name, branch, and base are required")
	}
	return worktree.ValidateChildWorktreeID(wt.ID)
}

func (h *HostAPIHandler) createOrReplayChild(
	ctx context.Context, params *extensioncontract.SessionsChildCreateParams,
	parent *session.Info, annotation *store.SessionAnnotation,
) (any, error) {
	intent := childCreationIntent{
		LandingWorktreeID: params.LandingWorktreeID,
		ParentID:          parent.ID,
		Agent:             params.Agent,
		WorktreeID:        params.WorktreeID,
	}
	if params.Worktree != nil {
		intent.WorktreeID, intent.WorktreeName = params.Worktree.ID, params.Worktree.Name
	}
	existing, err := h.replayChildCreation(ctx, parent.WorkspaceID, annotation, intent)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return *existing, nil
	}

	ceiling, err := h.authorizeChildParent(ctx, parent)
	if err != nil {
		return nil, err
	}
	if ceiling != nil {
		if err := h.admitInstanceChild(ctx, parent, ceiling, intent.WorktreeID); err != nil {
			return nil, err
		}
	}
	manager, ok := h.sessions.(hostAPISessionAcceptanceManager)
	if !ok {
		return nil, unavailableRPCError(errors.New("session manager does not support durable acceptance"))
	}
	opts := session.CreateOpts{
		Origin: workspaceaccess.Origin{Kind: workspaceaccess.ActorExtension, ID: annotation.Namespace},
		Name:   params.Name, AgentName: params.Agent, ProfileID: hostAPIProfileID(ctx),
		Workspace: parent.WorkspaceID, Worktree: parent.WorktreeID, Type: session.SessionTypeUser,
		Lineage: &store.SessionLineage{ParentSessionID: parent.ID, Kind: store.LineageKindProvenance},
	}
	if ceiling != nil {
		// The manager intersects the stored parent policy at acceptance. Provenance input cannot carry a policy.
		opts.SpendInstanceID = ceiling.InstanceID
	}
	if runtime := apicontract.PromptRuntimeSelectionFromPayload(params.Runtime); runtime != nil {
		opts.Provider, opts.Model, opts.ReasoningEffort = runtime.Provider, runtime.Model, runtime.ReasoningEffort
		opts.Speed, opts.ACPOptions = runtime.Speed, runtime.ACPOptions
		if err := h.children.manager.ValidateChildRuntime(ctx, &opts); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, childSessionRPCError(HostAPIUnavailableCode, "runtime_unavailable",
				"The requested child runtime is unavailable")
		}
	}
	return h.acceptChild(ctx, params, parent, annotation, intent, &opts, manager)
}

func (h *HostAPIHandler) replayChildCreation(
	ctx context.Context, workspaceID string, annotation *store.SessionAnnotation, intent childCreationIntent,
) (*extensioncontract.SessionsChildCreateResult, error) {
	rows, err := h.children.store.ListSessions(ctx, store.SessionListQuery{
		WorkspaceID: workspaceID, ReadScope: store.ReadScope{ProfileID: hostAPIProfileID(ctx)},
		Archive: store.SessionArchiveInclude, Limit: math.MaxInt,
		AnnotationFilter: &store.SessionAnnotationFilter{Namespace: annotation.Namespace, Key: annotation.Key},
	})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		if row.Annotation == nil || row.Annotation.Name != annotation.Name || row.WorkspaceID != workspaceID {
			continue
		}
		var receipt childCreationReceipt
		if row.AnnotationIntent == "" {
			return nil, annotationConflictRPCError()
		}
		if err := json.Unmarshal([]byte(row.AnnotationIntent), &receipt); err != nil {
			return nil, fmt.Errorf("extension: decode child creation receipt: %w", err)
		}
		if receipt.Intent != intent {
			return nil, annotationConflictRPCError()
		}
		receipt.Result.SessionID = row.ID
		return &receipt.Result, nil
	}
	return nil, nil
}

func (h *HostAPIHandler) acceptChild(
	ctx context.Context, params *extensioncontract.SessionsChildCreateParams, parent *session.Info,
	annotation *store.SessionAnnotation, intent childCreationIntent, opts *session.CreateOpts,
	manager hostAPISessionAcceptanceManager,
) (_ any, err error) {
	result, checkout, err := h.prepareChildCheckout(ctx, parent, params)
	if err != nil {
		return nil, err
	}
	if checkout.release != nil {
		// After the acceptance, the removal guard finds the session that uses the checkout.
		defer checkout.release()
	}
	if checkout.created {
		defer func() {
			if err != nil {
				err = h.undoFailedChildCheckout(ctx, checkout.item, err)
			}
		}()
	}
	if checkout.item != nil {
		opts.Worktree = checkout.item.ID
	}
	accepted, err := childAcceptanceOptions(ctx, params, annotation, intent, opts, &result)
	if err != nil {
		return nil, err
	}
	info, err := manager.CreateAccepted(ctx, accepted)
	if errors.Is(err, store.ErrSessionAnnotationConflict) {
		return nil, annotationConflictRPCError()
	}
	if err != nil {
		return nil, err
	}
	if accepted.ChildToolGrant != nil {
		result.Grant = "skipped"
		if accepted.ChildToolGrant.Applied {
			result.Grant = "applied"
		}
	}
	result.SessionID, result.Created = info.ID, true
	return result, nil
}

// childCheckout is the checkout of a new child. The caller must call release after the acceptance, if it is set.
type childCheckout struct {
	item    *worktree.Worktree
	created bool
	release func()
}

func (h *HostAPIHandler) prepareChildCheckout(
	ctx context.Context, parent *session.Info, params *extensioncontract.SessionsChildCreateParams,
) (result extensioncontract.SessionsChildCreateResult, checkout childCheckout, err error) {
	result.ParentSessionID = parent.ID
	path := parent.Workspace
	if params.Worktree == nil && params.WorktreeID == "" && parent.WorktreeID == "" && params.LandingWorktreeID == "" {
		return result, childCheckout{}, nil
	}
	if h.children.worktrees == nil {
		return result, childCheckout{}, unavailableRPCError(errors.New("worktree service is not configured"))
	}
	switch {
	case params.LandingWorktreeID != "":
		checkout.item, checkout.release, err = h.bindLanding(ctx, parent.WorkspaceID, params.LandingWorktreeID)
		if err != nil {
			return result, childCheckout{}, err
		}
		path = checkout.item.Path
	case params.WorktreeID != "":
		checkout.item, checkout.release, err = h.bindChildCheckout(ctx, parent.WorkspaceID, params.WorktreeID)
		if err != nil {
			return result, childCheckout{}, err
		}
	case parent.WorktreeID != "":
		checkout.item, err = h.children.worktrees.Get(ctx, parent.WorkspaceID, parent.WorktreeID)
		if err != nil {
			return result, childCheckout{}, err
		}
		path = checkout.item.Path
	}
	if params.Worktree != nil {
		checkout.item, checkout.created, result.UncommittedInCaller, err = h.provisionChildCheckout(
			ctx,
			parent.WorkspaceID,
			path,
			params.Worktree,
		)
		if checkout.release != nil {
			checkout.release()
			checkout.release = nil
		}
		if err != nil {
			return result, childCheckout{}, err
		}
	}
	result.Worktree = &extensioncontract.SessionChildWorktreeInfo{
		ID:         checkout.item.ID,
		Path:       checkout.item.Path,
		Branch:     checkout.item.Branch,
		BaseCommit: checkout.item.CreatedHead,
	}
	return result, checkout, nil
}

func (h *HostAPIHandler) bindChildCheckout(
	ctx context.Context, workspaceID, id string,
) (*worktree.Worktree, func(), error) {
	owned, err := h.requireOwnedWorktree(ctx, workspaceID, id)
	if err != nil {
		return nil, nil, err
	}
	checkout, release, err := h.children.worktrees.BindChild(ctx, workspaceID, id)
	if err == nil {
		// A row can change while the caller waits for the repository lock.
		if checkout.ProfileID != owned.ProfileID || checkout.ExtensionOwner != owned.ExtensionOwner ||
			!checkout.CreatedAt.Equal(owned.CreatedAt) {
			release()
			return nil, nil, worktreeRPCError(worktree.ErrNotFound)
		}
		return checkout, release, nil
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if errors.Is(err, worktree.ErrNotFound) {
		return nil, nil, worktreeRPCError(err)
	}
	reason := worktree.ErrSafetyCheckFailed
	for _, refusal := range []error{
		worktree.ErrMissing, worktree.ErrNotReady, worktree.ErrOperationInProgress,
		worktree.ErrAdoptionForeignRepo, worktree.ErrStatusUnreadable,
	} {
		if errors.Is(err, refusal) {
			reason = refusal
			break
		}
	}
	return nil, nil, hostAPIStatusRPCError(HostAPIUnavailableCode, "The checkout is unavailable", map[string]string{
		hostAPIErrorCodeKey: "checkout_unavailable", "reason": reason.Error(),
	})
}

func (h *HostAPIHandler) provisionChildCheckout(
	ctx context.Context, workspaceID, path string, request *extensioncontract.SessionChildWorktree,
) (*worktree.Worktree, bool, int, error) {
	base, changed, err := h.children.worktrees.ChildCheckoutBase(ctx, path, request.Base)
	if errors.Is(err, worktree.ErrWorkspaceNotGitBacked) {
		err = childSessionRPCError(HostAPIInvalidParamsCode, "workspace_not_git_backed",
			"Use a shared checkout in a workspace without Git")
	}
	if err != nil {
		return nil, false, 0, childCheckoutRefusal(err)
	}
	fromCallerHead := request.Base == worktree.CallerHeadBase
	donor := ""
	if fromCallerHead {
		donor = path
	}
	checkout, created, err := h.children.worktrees.CreateOrAdoptChild(ctx, workspaceID, worktree.CreateOptions{
		ID: request.ID, Name: request.Name, Branch: request.Branch, BaseRef: base, ProfileID: hostAPIProfileID(ctx),
		ExtensionOwner: hostAPIExtensionNameFromContext(ctx), DonorPath: donor, BaseFromCallerHead: fromCallerHead,
	})
	return checkout, created, changed, childCheckoutRefusal(err)
}

func childCheckoutRefusal(err error) error {
	for _, refusal := range []error{
		worktree.ErrNameTaken, worktree.ErrPathExists, worktree.ErrRefInvalid,
		worktree.ErrBaseRefNotFound, worktree.ErrRepoHasNoCommits, worktree.ErrDeniedByHook,
	} {
		if errors.Is(err, refusal) {
			return childSessionRPCError(HostAPIInvalidParamsCode, refusal.Error(), "The requested checkout was refused")
		}
	}
	return err
}

func (h *HostAPIHandler) undoFailedChildCheckout(ctx context.Context, checkout *worktree.Worktree, cause error) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), childCheckoutUndoTimeout)
	defer cancel()
	if err := h.children.worktrees.UndoChildCreation(cleanupCtx, checkout); err != nil {
		return errors.Join(cause, fmt.Errorf("extension: could not roll back child checkout %q at %q: %w",
			checkout.ID, checkout.Path, err))
	}
	return cause
}

func childAcceptanceOptions(
	ctx context.Context, params *extensioncontract.SessionsChildCreateParams, annotation *store.SessionAnnotation,
	intent childCreationIntent, opts *session.CreateOpts, result *extensioncontract.SessionsChildCreateResult,
) (*session.CreateAcceptedOpts, error) {
	accepted := &session.CreateAcceptedOpts{Session: *opts, Annotation: annotation}
	receipt := childCreationReceipt{Owner: annotation.Namespace, Intent: intent, Result: *result}
	if params.GrantOwnTools {
		receipt.Result.Grant = "skipped"
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return nil, fmt.Errorf("extension: encode child creation receipt: %w", err)
	}
	accepted.AnnotationIntent = string(raw)
	if !params.GrantOwnTools {
		return accepted, nil
	}
	publisher := annotation.Namespace
	namespace, err := toolspkg.CanonicalToolID("ext", publisher)
	if err != nil {
		return nil, err
	}
	receiptID := subprocess.InboundRequestID(ctx)
	if receiptID == "" {
		receiptID, err = store.NewID("create")
		if err != nil {
			return nil, err
		}
	}
	receipt.Result.Grant = "applied"
	raw, err = json.Marshal(receipt)
	if err != nil {
		return nil, fmt.Errorf("extension: encode child grant receipt: %w", err)
	}
	accepted.ChildToolGrant = &store.ChildToolGrant{
		ReceiptID: receiptID, AppliedAnnotationIntent: string(raw),
		Grant: store.SessionToolGrant{
			Publisher: publisher, Pattern: namespace.String() + "__*", Source: "create:" + publisher,
		},
	}
	return accepted, nil
}
