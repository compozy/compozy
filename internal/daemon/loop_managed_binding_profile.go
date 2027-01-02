package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	workspacepkg "github.com/compozy/compozy/internal/workspace"

	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

func (b *loopActionSessionBinder) resolveEffectiveCreationProfile(
	ctx context.Context,
	req looppkg.ActionSessionBindRequest,
	pinnedProfileRef string,
) (store.SessionCreationProfile, session.CreateOpts, *worktree.Worktree, error) {
	agent := strings.TrimSpace(req.Agent)
	var opts session.CreateOpts
	var materialized *worktree.Worktree
	if strings.TrimSpace(pinnedProfileRef) != "" {
		return b.resolvePinnedCreationProfile(ctx, req, pinnedProfileRef, true, false)
	}
	if agent == "" {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, fmt.Errorf(
			"%w: managed Goal agent is required",
			looppkg.ErrValidation,
		)
	}
	opts = b.baseCreateOptions(req, agent, loopManagedGoalKind)
	opts.ProvenanceParentSessionID = strings.TrimSpace(req.ProvenanceParentSessionID)
	resolution, err := b.policyGate.applyResolved(ctx, &opts, agent, opts.AllowedToolsOverride)
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
	}
	materialized, err = b.applyLoopActionEnvironment(ctx, &opts, req)
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
	}
	return b.validateLoopCreationProfile(ctx, req, pinnedProfileRef, &(opts), &resolution, materialized)
}

func (b *loopActionSessionBinder) resolvePinnedCreationProfile(
	ctx context.Context,
	req looppkg.ActionSessionBindRequest,
	pinnedProfileRef string,
	recreate bool,
	allowRuntimeOverride bool,
) (store.SessionCreationProfile, session.CreateOpts, *worktree.Worktree, error) {
	profile, err := b.creationStore.GetSessionCreationProfile(ctx, pinnedProfileRef)
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
	}
	if !allowRuntimeOverride {
		if err := validatePinnedRuntime(req.RuntimeValue(), profile); err != nil {
			return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
		}
	}
	opts := createOptionsFromProfile(req, profile)
	opts.ProvenanceParentSessionID = strings.TrimSpace(req.ProvenanceParentSessionID)
	if len(req.AllowedTools) > 0 {
		opts.AllowedToolsOverride = slices.Clone(req.AllowedTools)
	}
	if !recreate {
		opts.DeniedToolsOverride = append([]string(nil), profile.DeniedTools...)
	}
	pinnedOptions := opts.ACPOptions
	pinnedCWD := opts.CWD
	pinnedWorktree := opts.Worktree
	opts.CWD = ""
	opts.Worktree = ""
	resolution, err := b.policyGate.applyResolved(
		ctx,
		&opts,
		profile.AgentName,
		opts.AllowedToolsOverride,
	)
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
	}
	opts.CWD = pinnedCWD
	opts.Worktree = pinnedWorktree
	if origin := strings.TrimSpace(req.OriginSessionID); !recreate && origin != "" {
		// A borrowed origin already exists. It is not a new child of the run's provenance parent.
		opts.ProvenanceParentSessionID = ""
		manager, ok := b.sessions.(loopManagedSessionManager)
		if !ok {
			return store.SessionCreationProfile{}, session.CreateOpts{}, nil,
				bindingMismatch("origin session policy is unavailable")
		}
		if err := manager.ApplyOriginLimits(
			ctx, origin, &opts, &resolution.workspace, &resolution.agent, pinnedOptions,
		); err != nil {
			return store.SessionCreationProfile{}, session.CreateOpts{}, nil, err
		}
	}
	return b.validateLoopCreationProfile(ctx, req, pinnedProfileRef, &(opts), &resolution, nil)
}

func (b *loopActionSessionBinder) validateLoopCreationProfile(
	ctx context.Context,
	req looppkg.ActionSessionBindRequest,
	pinnedProfileRef string,
	optsInput *session.CreateOpts,
	resolution *loopSessionPolicyResolution,
	materialized *worktree.Worktree,
) (store.SessionCreationProfile, session.CreateOpts, *worktree.Worktree, error) {
	opts := *optsInput

	profile := profileFromPolicyResolution(&(opts), resolution)
	if resolver, ok := b.sessions.(loopManagedSessionManager); ok && opts.ProvenanceParentSessionID != "" {
		effective, err := resolver.ResolveCreationProfile(ctx, &opts)
		if err != nil {
			return store.SessionCreationProfile{}, session.CreateOpts{}, nil,
				b.rollbackLoopActionEnvironment(ctx, req, materialized, err)
		}
		profile = effective
	}
	profileRef, err := profile.Ref()
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil,
			b.rollbackLoopActionEnvironment(ctx, req, materialized, err)
	}
	if pinned := strings.TrimSpace(pinnedProfileRef); pinned != "" && profileRef != pinned {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil, bindingMismatch("creation profile drifted")
	}
	policyDigest, err := profile.PolicySpecDigest()
	if err != nil {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil,
			b.rollbackLoopActionEnvironment(ctx, req, materialized, err)
	}
	if staticDigest := strings.TrimSpace(req.StaticPolicySpecDigest); staticDigest != "" &&
		staticDigest != policyDigest {
		return store.SessionCreationProfile{}, session.CreateOpts{}, nil,
			b.rollbackLoopActionEnvironment(
				ctx,
				req,
				materialized,
				bindingMismatch("static policy digest drifted"),
			)
	}
	return profile, opts, materialized, nil
}

func (b *loopActionSessionBinder) baseCreateOptions(
	req looppkg.ActionSessionBindRequest,
	agent string,
	kind string,
) session.CreateOpts {
	runtime := req.RuntimeValue()
	opts := session.CreateOpts{
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAutomation,
			ID:      string(req.LoopRunID),
			Ceiling: req.GrantCeiling,
		},
		ProfileID:       strings.TrimSpace(req.ProfileID),
		AgentName:       strings.TrimSpace(agent),
		Provider:        strings.TrimSpace(runtime.Provider),
		Model:           strings.TrimSpace(runtime.Model),
		ReasoningEffort: strings.TrimSpace(runtime.Reasoning),
		Speed:           runtime.Speed,
		ACPOptions:      loopACPOptionsForSession(runtime.ACPOptions),
		Name:            loopRuntimeSessionName(kind, agent, req.Handle),

		PromptOverlay:        strings.TrimSpace(req.ContractBlock),
		ContractOverlay:      strings.TrimSpace(req.ContractBlock),
		Type:                 session.SessionTypeSystem,
		AllowedToolsOverride: slices.Clone(req.AllowedTools),
		DeniedToolsOverride:  loopActionTerminalTools(),
	}
	applyLoopDirectoryBeforePolicy(&opts, req.EnvironmentValue())
	if workspaceID := strings.TrimSpace(string(req.WorkspaceID)); workspaceID != "" {
		opts.Workspace = workspaceID
	} else {
		opts.Scope = workspacepkg.ScopeUser
	}
	return opts
}

func validatePinnedRuntime(runtime looppkg.RuntimeSpec, profile store.SessionCreationProfile) error {
	if provider := strings.TrimSpace(runtime.Provider); provider != "" &&
		compozyconfig.CanonicalProviderName(provider) != compozyconfig.CanonicalProviderName(profile.Provider) {
		return bindingMismatch("requested runtime provider differs from pinned creation profile")
	}
	if model := strings.TrimSpace(runtime.Model); model != "" && model != strings.TrimSpace(profile.Model) {
		return bindingMismatch("requested runtime model differs from pinned creation profile")
	}
	if reasoning := strings.TrimSpace(runtime.Reasoning); reasoning != "" &&
		reasoning != strings.TrimSpace(profile.ReasoningEffort) {
		return bindingMismatch("requested runtime reasoning differs from pinned creation profile")
	}
	if requested := runtime.Speed; requested != "" && requested != profile.Speed {
		return bindingMismatch("requested runtime speed differs from pinned creation profile")
	}
	if len(runtime.ACPOptions) > 0 && !loopACPOptionsMatchStore(runtime.ACPOptions, profile.ACPOptions) {
		return bindingMismatch("requested runtime ACP options differ from pinned creation profile")
	}
	return nil
}

func appliedRuntimeFromCreateOptions(optsInput *session.CreateOpts) looppkg.RuntimeSpec {
	opts := *optsInput

	return looppkg.RuntimeSpec{
		Provider:   strings.TrimSpace(opts.Provider),
		Model:      strings.TrimSpace(opts.Model),
		Reasoning:  strings.TrimSpace(opts.ReasoningEffort),
		Speed:      opts.Speed,
		ACPOptions: loopACPOptionsFromSession(opts.ACPOptions),
	}
}

func createOptionsFromProfile(
	req looppkg.ActionSessionBindRequest,
	profile store.SessionCreationProfile,
) session.CreateOpts {
	opts := session.CreateOpts{
		ProfileID:       profile.ProfileID,
		AgentName:       profile.AgentName,
		Provider:        profile.Provider,
		Model:           profile.Model,
		ReasoningEffort: profile.ReasoningEffort,
		Speed:           profile.Speed,
		ACPOptions:      session.ACPOptionSelectionsFromStore(profile.ACPOptions),
		CWD:             profile.CWD,
		Worktree:        profile.WorktreeRef,

		Permissions: compozyconfig.PermissionMode(profile.Permissions),
		Name:        loopRuntimeSessionName(loopManagedGoalKind, profile.AgentName, req.Handle),
		Workspace:   profile.WorkspaceID,

		PromptOverlay:        profile.PromptOverlay,
		ContractOverlay:      profile.ContractOverlay,
		RuntimeMode:          profile.RuntimeMode,
		Type:                 session.SessionTypeSystem,
		AllowedToolsOverride: append([]string(nil), profile.AllowedTools...),
		DeniedToolsOverride:  mergeLoopActionDeniedTools(profile.DeniedTools, loopActionTerminalTools()),
		// A pinned recreation keeps the loop run's persisted grant ceiling (USW BR-9).
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAutomation,
			ID:      string(req.LoopRunID),
			Ceiling: req.GrantCeiling,
		},
	}
	if profile.WorkspaceID == workspaceaccess.UserSelector {
		opts.Scope = workspacepkg.ScopeUser
		opts.Workspace = ""
	}
	return opts
}

func profileFromPolicyResolution(
	optsInput *session.CreateOpts,
	resolution *loopSessionPolicyResolution,
) store.SessionCreationProfile {
	opts := *optsInput

	permissions := strings.TrimSpace(string(opts.Permissions))
	if permissions == "" {
		permissions = strings.TrimSpace(resolution.agent.Permissions)
	}
	return session.BuildCreationProfile(session.CreationProfileInput{
		Scope:           resolution.workspace.Scope,
		AgentName:       resolution.agent.Name,
		Provider:        resolution.agent.Provider,
		Model:           resolution.agent.Model,
		ReasoningEffort: opts.ReasoningEffort,
		Speed:           opts.Speed,
		ACPOptions:      opts.ACPOptions,
		ProfileID:       opts.ProfileID,
		WorkspaceID:     resolution.workspace.ID,
		CWD:             opts.CWD,
		WorktreeRef:     opts.Worktree,

		Permissions:     permissions,
		AllowedTools:    opts.AllowedToolsOverride,
		AgentTools:      resolution.agent.Tools,
		AgentToolsets:   resolution.agent.Toolsets,
		DeniedTools:     resolution.agent.DenyTools,
		RuntimeMode:     opts.RuntimeMode,
		PromptOverlay:   opts.PromptOverlay,
		ContractOverlay: opts.ContractOverlay,
	})
}

func bindingCreationIdentity(
	profile store.SessionCreationProfile,
	optsInput *session.CreateOpts,
	sessionID string,
) (store.SessionCreationIdentity, error) {
	opts := *optsInput

	profileRef, err := profile.Ref()
	if err != nil {
		return store.SessionCreationIdentity{}, err
	}
	policyDigest, err := profile.PolicySpecDigest()
	if err != nil {
		return store.SessionCreationIdentity{}, err
	}
	creationDigest, err := profile.CreationDigest(bindingCreationOptions(&(opts), sessionID))
	if err != nil {
		return store.SessionCreationIdentity{}, err
	}
	return store.SessionCreationIdentity{
		CreationProfileRef: profileRef,
		PolicySpecDigest:   policyDigest,
		CreationDigest:     creationDigest,
	}, nil
}

func bindingCreationOptions(optsInput *session.CreateOpts, sessionID string) store.SessionCreationOptions {
	opts := *optsInput

	return store.SessionCreationOptions{
		SessionID: strings.TrimSpace(sessionID),
		Name:      opts.Name,

		SessionType: string(opts.Type),
	}
}

func bindingAttemptIdentity(req looppkg.ActionSessionBindRequest, epoch int64) (string, string) {
	if epoch == req.TargetBindingEpoch {
		attemptID := strings.TrimSpace(req.BindingAttemptID)
		sessionID := strings.TrimSpace(req.DesiredSessionID)
		if attemptID != "" && sessionID != "" {
			return attemptID, sessionID
		}
	}
	return deterministicBindingValue("bind", req, epoch), deterministicBindingValue("sess", req, epoch)
}

func deterministicBindingValue(prefix string, req looppkg.ActionSessionBindRequest, epoch int64) string {
	material := fmt.Sprintf(
		"%s\x00%s\x00%d\x00%s\x00%d\x00%s\x00%d",
		req.LoopRunID,
		req.WorkspaceID,
		req.Generation,
		req.NodeID,
		req.ItemIndex,
		strings.TrimSpace(req.Handle),
		epoch,
	)
	return prefix + "_" + shortSHA256(material)
}

func shortSHA256(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])[:32]
}

func cloneStoreCreationProfile(profile store.SessionCreationProfile) *store.SessionCreationProfile {
	return new(store.NormalizeSessionCreationProfile(profile))
}

func cloneStoreCreationIdentity(identity store.SessionCreationIdentity) *store.SessionCreationIdentity {
	return new(identity)
}
