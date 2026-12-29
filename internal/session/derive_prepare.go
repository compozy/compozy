package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// preparedDerive is everything the commit needs, built before the child exists.
type preparedDerive struct {
	createOpts CreateOpts
	receipt    store.SessionDerivationReceipt
}

func (m *Manager) prepareDerive(
	ctx context.Context,
	spec deriveSpec,
	snapshot *deriveSnapshot,
) (preparedDerive, error) {
	if err := m.validateDeriveSource(ctx, spec, snapshot); err != nil {
		return preparedDerive{}, err
	}
	meta := &snapshot.meta
	agentName := firstTrimmedNonEmpty(spec.agentName, meta.AgentName)
	agentDef, workspace, err := m.resolveSnapshotTargetAgent(ctx, spec, snapshot, agentName)
	if err != nil {
		return preparedDerive{}, err
	}
	if err := validateDeriveTranscript(spec.fences, snapshot); err != nil {
		return preparedDerive{}, err
	}
	pendingRoute, routeSelection, err := derivePendingRoute(&workspace.Config, agentName, agentDef, spec.route)
	if err != nil {
		return preparedDerive{}, err
	}
	runtime, inherit, err := deriveChildRuntime(spec, meta, agentName, agentDef, &workspace.Config)
	if err != nil {
		return preparedDerive{}, err
	}
	var fork forkChildRoute
	if inherit {
		if fork, err = m.resolveForkChildRoute(&workspace, agentDef, meta); err != nil {
			return preparedDerive{}, err
		}
		pendingRoute, routeSelection = fork.pending, fork.route
	}
	imported, err := m.preparedImportedContext(ctx, snapshot, spec)
	if err != nil {
		return preparedDerive{}, err
	}
	childID, err := m.createSessionID("")
	if err != nil {
		return preparedDerive{}, err
	}
	profileID := deriveChildProfileID(spec.childProfileID(), meta)
	now := m.now().UTC()
	firstPrompt, outcomePrompt, err := m.prepareDerivedPrompt(ctx, spec)
	if err != nil {
		return preparedDerive{}, err
	}
	seed := m.derivedChildSeed(ctx, spec, snapshot, agentName, inherit, &fork)
	derivation := &store.SessionDerivation{
		Kind: spec.kind, SourceSessionID: meta.ID, IdempotencyKey: spec.key,
		ReplaceSource: spec.replaceSource, Seed: seed.seed, Native: seed.native, PendingRoute: pendingRoute,
		FirstPrompt: firstPrompt, CreatedAt: now, History: deriveHistory(snapshot, imported, spec.kind),
	}
	receipt := store.SessionDerivationReceipt{
		WorkspaceID: spec.workspaceID, ProfileID: profileID, IdempotencyKey: spec.key,
		RequestFingerprint: spec.fingerprint, SourceSessionID: meta.ID, ChildSessionID: childID,
		Kind: spec.kind, Outcome: deriveOutcome(imported, outcomePrompt, seed, spec.replaceSource), CreatedAt: now,
	}
	opts := CreateOpts{
		DesiredSessionID: childID, ProfileID: profileID,
		AgentName: agentName, Name: deriveChildName(spec.name, meta.Name),
		Workspace: meta.WorkspaceID, Scope: workspace.Scope,
		Worktree: meta.WorktreeIDValue(), CWD: deriveSourceCWD(meta),
		Type: SessionTypeUser,
		Lineage: &store.SessionLineage{
			ParentSessionID: meta.ID, Kind: spec.kind,
			OriginAgentName: strings.TrimSpace(meta.AgentName), OriginMessageID: spec.messageID,
		},
		Derivation:      derivation,
		ImportedContext: imported,
		deriveReceipt:   &receipt,
	}
	if err := m.applyDerivedCreator(ctx, &opts, spec.creator, meta); err != nil {
		return preparedDerive{}, err
	}
	placeDeriveChild(&opts, spec, workspace.Scope)
	applyDeriveRuntime(&opts, runtime, routeSelection, agentDef.SpeedValue())
	applyDerivedSideLineage(&opts, meta, spec)
	return preparedDerive{createOpts: opts, receipt: receipt}, nil
}

// resolveSnapshotTargetAgent resolves the child's agent in the workspace that bounded the snapshot.
func (m *Manager) resolveSnapshotTargetAgent(
	ctx context.Context, spec deriveSpec, snapshot *deriveSnapshot, agentName string,
) (compozyconfig.AgentDef, workspacepkg.ResolvedWorkspace, error) {
	if snapshot.workspace == nil {
		return m.resolveDeriveTargetAgent(ctx, deriveResolutionMeta(spec, &snapshot.meta), agentName)
	}
	if snapshot.workspaceErr != nil {
		return compozyconfig.AgentDef{}, workspacepkg.ResolvedWorkspace{}, snapshot.workspaceErr
	}
	agentDef, err := m.deriveTargetAgent(snapshot.workspace, agentName)
	return agentDef, *snapshot.workspace, err
}

func applyDerivedSideLineage(opts *CreateOpts, meta *store.SessionMeta, spec deriveSpec) {
	if spec.kind == store.LineageKindSide {
		applySideCreate(opts, meta, spec.name)
	} else if spec.replaceSource && isSideLineage(meta.Lineage) {
		opts.Lineage.Kind = store.LineageKindSide
		opts.Lineage.ParentSessionID = meta.Lineage.ParentSessionID
		opts.Lineage.RootSessionID = meta.Lineage.RootSessionID
		applySideCreate(opts, meta, opts.Name)
		if route := opts.Derivation.PendingRoute; route != nil {
			opts.ACPOptions = RestrictInheritedACPOptions(opts.Provider, opts.Permissions, opts.ACPOptions)
			route.ACPOptions = storeOptionSelectionsFromACP(opts.ACPOptions)
		}
	}
}

func (m *Manager) preparedImportedContext(
	ctx context.Context, snapshot *deriveSnapshot, spec deriveSpec,
) (*store.SessionImportedContext, error) {
	if snapshot.imported != nil {
		return snapshot.imported, nil
	}
	return m.buildImportedContext(ctx, snapshot, spec, snapshot.budget)
}

func deriveHistory(
	snapshot *deriveSnapshot,
	imported *store.SessionImportedContext,
	kind store.LineageKind,
) *store.SessionDerivedHistory {
	if kind == store.LineageKindSide {
		return nil
	}
	return &store.SessionDerivedHistory{
		ThroughSequence: snapshot.cut.ThroughSequence, MessageCount: snapshot.visibleMessageCount,
		ReplayMessageCount: imported.MessageCount, ReplayOmittedCount: imported.OmittedCount,
	}
}

// deriveFirstPrompt returns the child's initial first-prompt record and the receipt's.
// The child's meta starts staged and moves to admitted only once the first message's
// admission is claimed (a crash in between leaves it staged for the retry to finish);
// the receipt's immutable outcome records the request's intent.
func deriveFirstPrompt(spec deriveSpec) (store.SessionFirstPrompt, store.SessionFirstPrompt) {
	firstPrompt := store.SessionFirstPrompt{State: store.SessionDerivationFirstPromptStaged}
	if !hasFirstPromptContent(spec.message, spec.attachments) {
		return firstPrompt, firstPrompt
	}
	if spec.kind == store.LineageKindSide {
		firstPrompt.Message = spec.message
	}
	firstPrompt.AdmissionKey = deriveFirstAdmissionKey(spec.key)
	firstPrompt.MessageID = deriveFirstMessageID(spec.workspaceID, spec.key)
	outcome := firstPrompt
	outcome.State = store.SessionDerivationFirstPromptAdmitted
	return firstPrompt, outcome
}

// forkRuntimeFromMeta locks a fork child to the source's selected runtime.
func forkRuntimeFromMeta(meta *store.SessionMeta) *DeriveRuntime {
	speed, err := normalizeRequestedSpeed(meta.Speed)
	if err != nil {
		speed = ""
	}
	return normalizeDeriveRuntime(&DeriveRuntime{
		Provider: meta.Provider, Model: meta.Model, ReasoningEffort: meta.ReasoningEffort, Speed: speed,
		ACPOptions: ACPOptionSelectionsFromStore(meta.ACPOptionsValue()),
	})
}

// applyDeriveRuntime applies an explicit runtime or declared route to the child; a
// speed left unset takes the target agent's default, as the bind would resolve it.
func applyDeriveRuntime(
	opts *CreateOpts,
	runtime *DeriveRuntime,
	route *FallbackRoute,
	defaultSpeed speedpkg.Speed,
) {
	switch {
	case runtime != nil:
		opts.Provider, opts.Model = runtime.Provider, runtime.Model
		opts.ReasoningEffort, opts.Speed = runtime.ReasoningEffort, runtime.Speed
		opts.ACPOptions = acp.CloneSessionConfigOptionSelections(runtime.ACPOptions)
	case route != nil:
		opts.Provider, opts.Model = route.Provider, route.Model
		opts.ReasoningEffort, opts.Speed = route.ReasoningEffort, route.Speed
		opts.ACPOptions = acp.CloneSessionConfigOptionSelections(route.ACPOptions)
	default:
		return
	}
	if strings.TrimSpace(string(opts.Speed)) == "" {
		opts.Speed = defaultSpeed
	}
	// The chosen runtime is the child's selected runtime, not only its create-time
	// default: an unbound child publishes no effective runtime, so prompt surfaces read
	// the selection, and a prompt without its own runtime binds it.
	opts.deriveSelectsRuntime = true
}

// derivePendingRoute resolves a 1-based declared route through the fallback-account
// resolver; the chosen route is recorded on the child and applied at its first bind.
func derivePendingRoute(
	cfg *compozyconfig.Config,
	agentName string,
	agentDef compozyconfig.AgentDef,
	index int,
) (*store.SessionPendingRoute, *FallbackRoute, error) {
	if index <= 0 {
		return nil, nil, nil
	}
	routes := fallbackRoutesForAgent(cfg, agentDef)
	if index > len(routes) {
		return nil, nil, deriveErr(
			ErrDeriveRouteNotFound,
			"agent %q declares %d route(s); route %d does not exist", agentName, len(routes), index,
		)
	}
	route := routes[index-1]
	return &store.SessionPendingRoute{
		Index: index, Provider: route.Provider, Model: route.Model,
		ReasoningEffort: route.ReasoningEffort, Speed: route.Speed,
		ACPOptions:         storeOptionSelectionsFromACP(route.ACPOptions),
		CommandFingerprint: fallbackRouteFingerprint(route),
	}, &route, nil
}

// buildImportedContext bounds the snapshot's carried messages into the child's durable
// imported context. A source that is itself derived carries its imported context
// flattened in front of its own messages (one level, never nested).
func (m *Manager) buildImportedContext(
	ctx context.Context,
	snapshot *deriveSnapshot,
	spec deriveSpec,
	budget replayBudget,
) (*store.SessionImportedContext, error) {
	started := time.Now()
	if snapshot == nil {
		return nil, errors.New("session: derive snapshot is required")
	}
	if snapshot.timing != nil {
		defer func() { snapshot.timing.bound = time.Since(started) }()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	messages := append([]transcript.Message(nil), snapshot.messages...)
	inherited, err := decodeImportedMessages(snapshot.meta.ImportedContext)
	if err != nil {
		return nil, err
	}
	if len(inherited) > 0 {
		messages = append(inherited, messages...)
	}
	bodyStart := snapshot.bodyStart
	if bodyStart > 0 {
		bodyStart += len(inherited)
	}
	var aborted *transcript.Message
	if snapshot.sourceTurnInProgress {
		note := abortedReplayNote(m.now().UTC())
		if spec.kind == store.LineageKindSide {
			note = sideInProgressNote(snapshot.meta.ID, m.now().UTC())
		}
		aborted = &note
		budget.MaxBytes -= replayMessageBytes(note) + 1
	}
	bounded, stats := boundReplayFrom(messages, budget, bodyStart)
	if imported := snapshot.meta.ImportedContext; imported != nil {
		stats.OmittedCount += imported.OmittedCount
		stats.Truncated = stats.Truncated || imported.Truncated
	}
	if aborted != nil {
		bounded = append(bounded, *aborted)
	}
	if bounded == nil {
		bounded = []transcript.Message{}
	}
	encoded, err := json.Marshal(bounded)
	if err != nil {
		return nil, fmt.Errorf("session: encode imported context: %w", err)
	}
	return &store.SessionImportedContext{
		SourceSessionID: snapshot.meta.ID, Kind: spec.kind,
		OriginAgentName: strings.TrimSpace(snapshot.meta.AgentName), OriginMessageID: spec.messageID,
		ThroughTurnID: snapshot.cut.TurnID, MessagesJSON: string(encoded),
		MessageCount: stats.MessageCount, Bytes: len(encoded),
		Truncated: stats.Truncated, OmittedCount: stats.OmittedCount,
		SourceTurnInProgress: snapshot.sourceTurnInProgress,
		SourceEpoch:          snapshot.epoch, SourceGeneration: snapshot.generation,
		SourceMaxSequence: snapshot.maxSequence, CreatedAt: m.now().UTC(),
	}, nil
}

func deriveOutcome(
	imported *store.SessionImportedContext,
	firstPrompt store.SessionFirstPrompt,
	seed deriveSeedOutcome,
	replaceSource bool,
) store.SessionDerivationOutcome {
	outcome := store.SessionDerivationOutcome{
		Seed: seed.seed, NativeForkError: seed.nativeError, OriginMessageID: imported.OriginMessageID,
		NativeForkRefusalReason: seed.refusalReason,
		OriginAgentName:         imported.OriginAgentName, ThroughTurnID: imported.ThroughTurnID,
		ReplayMessageCount: imported.MessageCount,
		ReplayBytes:        imported.Bytes, Truncated: imported.Truncated, OmittedCount: imported.OmittedCount,
		SourceTurnInProgress: imported.SourceTurnInProgress, SourceEpoch: imported.SourceEpoch,
		SourceGeneration: imported.SourceGeneration, SourceMaxSequence: imported.SourceMaxSequence,
		FirstPrompt: firstPrompt.State, FirstAdmissionKey: firstPrompt.AdmissionKey, ReplaceSource: replaceSource,
	}
	if seed.native != nil {
		outcome.NativeState = seed.native.State
		outcome.ACPSessionID = seed.native.ACPSessionID
	}
	return outcome
}

// deriveBudget bounds the carried context with the source workspace's
// `[session.derive]` (global config plus that workspace's overlay); a workspace
// without a resolved derive section falls back to the manager's global config.
func (m *Manager) deriveBudget(workspace *workspacepkg.ResolvedWorkspace) replayBudget {
	cfg := m.deriveConfig
	if workspace != nil && workspace.Config.Session.Derive.MaxReplayBytes > 0 {
		cfg = workspace.Config.Session.Derive
	}
	if cfg.MaxReplayBytes <= 0 {
		cfg.MaxReplayBytes = compozyconfig.DefaultSessionDeriveMaxReplayBytes
	}
	if cfg.MaxMessageBytes <= 0 {
		cfg.MaxMessageBytes = compozyconfig.DefaultSessionDeriveMaxMessageBytes
	}
	return replayBudget{
		MaxBytes: cfg.MaxReplayBytes, MaxMessageBytes: cfg.MaxMessageBytes,
		PinFirstUser: true,
	}
}

// placeDeriveChild drops a User child's cwd and moves a relocated child to its checkout.
func placeDeriveChild(opts *CreateOpts, spec deriveSpec, scope workspacepkg.ScopeKind) {
	if scope == workspacepkg.ScopeUser {
		opts.CWD = ""
		return
	}
	if spec.relocation != nil {
		opts.Worktree, opts.CWD = spec.relocation.worktreeID, spec.relocation.cwd
	}
}

// deriveResolutionMeta is the source as seen from the child's profile: the child resolves its
// agent, declared route, and context budget from the layers of the profile it binds in (a
// relocated copy's target profile, else the requested profile), so a route index selected
// here names the same route the child's first bind resolves.
func deriveResolutionMeta(spec deriveSpec, meta *store.SessionMeta) *store.SessionMeta {
	if meta == nil {
		return nil
	}
	profileID := deriveChildProfileID(spec.childProfileID(), meta)
	if profileID == normalizeCreateProfileID(meta.ProfileID) {
		return meta
	}
	resolved := *meta
	resolved.ProfileID = profileID
	return &resolved
}

// deriveChildProfileID keeps the requested profile, else the source session's profile.
func deriveChildProfileID(requested string, meta *store.SessionMeta) string {
	if requested != "" || meta == nil {
		return requested
	}
	return normalizeCreateProfileID(meta.ProfileID)
}

func deriveChildName(requested string, sourceName string) string {
	if name := strings.TrimSpace(requested); name != "" {
		return name
	}
	return strings.TrimSpace(sourceName)
}

func deriveSourceCWD(meta *store.SessionMeta) string {
	if meta == nil {
		return ""
	}
	if cwd := strings.TrimSpace(meta.CWDValue()); cwd != "" {
		return cwd
	}
	if meta.CreationProfile != nil && strings.TrimSpace(meta.CreationProfile.CWD) != "" {
		return strings.TrimSpace(meta.CreationProfile.CWD)
	}
	return strings.TrimSpace(meta.CWDValue())
}

func deriveFirstAdmissionKey(key string) string {
	return strings.TrimSpace(key) + ":first"
}

// deriveFirstMessageID is deterministic so a retried derive re-admits the same message.
func deriveFirstMessageID(workspaceID string, key string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(workspaceID) + "\x00" + strings.TrimSpace(key)))
	return "msg_derive_" + hex.EncodeToString(digest[:12])
}

func (m *Manager) prepareDerivedPrompt(
	ctx context.Context, spec deriveSpec,
) (store.SessionFirstPrompt, store.SessionFirstPrompt, error) {
	firstPrompt, outcomePrompt := deriveFirstPrompt(spec)
	if firstPrompt.AdmissionKey != "" {
		origin, err := m.interactionAnswerOrigin(ctx)
		if err != nil {
			return store.SessionFirstPrompt{}, store.SessionFirstPrompt{}, err
		}
		firstPrompt.Origin = origin
		if remote := ActingRemoteCaller(ctx); remote != nil {
			firstPrompt.OriginSenderKey = remote.SenderKey()
			firstPrompt.RemoteVerifiedAt = remote.VerifiedAt
		}
	}
	return firstPrompt, outcomePrompt, nil
}

func (m *Manager) applyDerivedCreator(
	ctx context.Context, opts *CreateOpts, creator Creator, meta *store.SessionMeta,
) error {
	opts.Creator = creator
	if opts.Creator.Limits != nil {
		source, err := creatorPolicy(ctx, m, sessionInfoFromMeta(meta))
		if err != nil {
			return err
		}
		opts.Creator.Limits = derivedCreatorLimits(opts.Creator.Limits, meta, source)
		opts.Origin = opts.Creator.Origin
	}
	return nil
}

func (m *Manager) derivedChildSeed(
	ctx context.Context,
	spec deriveSpec,
	snapshot *deriveSnapshot,
	agentName string,
	inherit bool,
	fork *forkChildRoute,
) deriveSeedOutcome {
	seed := deriveSeedOutcome{seed: store.SessionDerivationSeedReplay, refusalReason: nativeForkReasonContinue}
	switch {
	case snapshot.sealedMove != nil:
		seed.refusalReason = nativeForkReasonMoved
	case inherit:
		seed = m.deriveForkSeed(ctx, spec, snapshot, agentName, fork.resolved)
	}
	return seed
}
