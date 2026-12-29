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
	"github.com/compozy/compozy/internal/attachments"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const deriveFingerprintVersion = "session-derive/v1"

// deriveSpec is the normalized input shared by continue and fork.
type deriveSpec struct {
	creator          Creator
	kind             store.LineageKind
	workspaceID      string
	profileID        string
	sourceProfileID  string
	sourceID         string
	agentName        string
	runtime          *DeriveRuntime
	route            int
	name             string
	message          string
	attachments      []SideAttachmentInput
	firstAttachments []store.SessionInputAttachment
	messageID        string
	key              string
	fingerprint      string
	fences           DeriveFences
	preview          bool
	replaceSource    bool
	// relocation places the child in another profile and checkout; only the
	// move-to-profile owner sets it, after archiving the source itself.
	relocation *deriveRelocation
}

// deriveRelocation is where a move-to-profile copy lands instead of the source's place.
type deriveRelocation struct {
	profileID  string
	worktreeID string
	cwd        string
}

// childProfileID is the profile the child and its derive receipt belong to.
func (spec deriveSpec) childProfileID() string {
	if spec.relocation != nil {
		return spec.relocation.profileID
	}
	return spec.profileID
}

// ContinueSession continues a user session with another agent, runtime, or declared route.
// A retry with the same key returns the recorded outcome. Replacement is opt-in.
func (m *Manager) ContinueSession(ctx context.Context, opts ContinueSessionOpts) (DeriveResult, error) {
	if m == nil {
		return DeriveResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return DeriveResult{}, errors.New("session: continue context is required")
	}
	spec := deriveSpec{
		creator:         opts.Creator,
		kind:            store.LineageKindContinue,
		workspaceID:     strings.TrimSpace(opts.WorkspaceID),
		profileID:       strings.TrimSpace(opts.ProfileID),
		sourceProfileID: strings.TrimSpace(opts.SourceProfileID),
		sourceID:        strings.TrimSpace(opts.SourceSessionID),
		agentName:       strings.TrimSpace(opts.AgentName),
		runtime:         normalizeDeriveRuntime(opts.Runtime),
		route:           opts.Route,
		name:            strings.TrimSpace(opts.Name),
		message:         strings.TrimSpace(opts.Message),
		key:             strings.TrimSpace(opts.IdempotencyKey),
		fences:          opts.Fences,
		replaceSource:   opts.ReplaceSource,
	}
	if spec.agentName == "" {
		return DeriveResult{}, fmt.Errorf("%w: agent name is required", ErrValidation)
	}
	if spec.runtime != nil && spec.route != 0 {
		return DeriveResult{}, fmt.Errorf("%w: runtime and route are mutually exclusive", ErrValidation)
	}
	if spec.route < 0 {
		return DeriveResult{}, fmt.Errorf("%w: route must be a positive 1-based index", ErrValidation)
	}
	return m.deriveSession(ctx, spec)
}

// ForkSession forks a user session with the same agent: the whole conversation through
// its last settled turn, or through one durable user message and its turn. When the
// agent can clone its own session (ADR-003) the child loads that clone at its first
// bind; otherwise, and as the clone's fallback, it carries the bounded context.
func (m *Manager) ForkSession(ctx context.Context, opts ForkSessionOpts) (DeriveResult, error) {
	if m == nil {
		return DeriveResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return DeriveResult{}, errors.New("session: fork context is required")
	}
	return m.deriveSession(ctx, deriveSpec{
		creator:         opts.Creator,
		kind:            store.LineageKindFork,
		workspaceID:     strings.TrimSpace(opts.WorkspaceID),
		profileID:       strings.TrimSpace(opts.ProfileID),
		sourceProfileID: strings.TrimSpace(opts.SourceProfileID),
		sourceID:        strings.TrimSpace(opts.SourceSessionID),
		name:            strings.TrimSpace(opts.Name),
		messageID:       strings.TrimSpace(opts.MessageID),
		key:             strings.TrimSpace(opts.IdempotencyKey),
		fences:          opts.Fences,
	})
}

func (m *Manager) deriveSession(ctx context.Context, spec deriveSpec) (_ DeriveResult, retErr error) {
	timing := deriveTiming{started: time.Now()}
	defer func() { m.logDeriveTiming(ctx, spec, "derive", &timing, retErr) }()
	if err := validateDeriveSpec(spec); err != nil {
		return DeriveResult{}, err
	}
	if sender := remoteSenderKey(ctx); sender != "" {
		spec.key = remoteproto.RemoteID(sender, spec.key)
	}
	ctx, releaseMove, err := m.guardDeriveMove(ctx, spec)
	if err != nil {
		return DeriveResult{}, err
	}
	defer releaseMove()
	defer m.trackSessionStartAdmission()()
	if err := m.checkSessionCreationAdmission(ctx); err != nil {
		return DeriveResult{}, err
	}
	derivations, err := m.derivationStore()
	if err != nil {
		return DeriveResult{}, err
	}
	spec.fingerprint, err = deriveRequestFingerprint(spec)
	if err != nil {
		return DeriveResult{}, err
	}
	unlock, err := m.lockDeriveAdmission(ctx, spec.workspaceID, spec.key)
	if err != nil {
		return DeriveResult{}, err
	}
	defer unlock()
	if result, found, err := m.replayDeriveReceipt(ctx, derivations, spec); err != nil || found {
		return result, err
	}
	snapshot, release, err := m.readDeriveSnapshot(ctx, spec, &timing)
	if err != nil {
		return DeriveResult{}, err
	}
	defer release()
	prepared, err := m.prepareDerive(ctx, spec, &snapshot)
	if err != nil {
		return DeriveResult{}, err
	}
	endReservation, err := m.reserveDerivedSource(ctx, spec, &snapshot)
	if err != nil {
		return DeriveResult{}, err
	}
	defer endReservation()

	return m.commitDerivedSession(ctx, spec, derivations, snapshot.sealedMove, &prepared, release, &timing)
}

func (m *Manager) commitDerivedSession(
	ctx context.Context,
	spec deriveSpec,
	derivations store.SessionDerivationStore,
	sealedMove *store.SessionMove,
	prepared *preparedDerive,
	release func(),
	timing *deriveTiming,
) (_ DeriveResult, retErr error) {
	var childCommitted bool
	if len(spec.attachments) > 0 {
		staging, ok := m.attachmentOpener.(attachments.StagingStore)
		if !ok {
			return DeriveResult{}, ErrSideAttachmentsUnsupported
		}
		childID := prepared.receipt.ChildSessionID
		staging.RegisterStagingPins(childID, spec.stagingPins(childID))
		defer staging.ReleaseStagingPins(childID)
		defer func() {
			if !childCommitted {
				retErr = errors.Join(retErr, staging.DiscardStagedSession(spec.workspaceID, childID))
			}
		}()
		refs, err := stageSideAttachments(ctx, staging, spec, childID)
		if err != nil {
			return DeriveResult{}, err
		}
		prepared.createOpts.Derivation.FirstPrompt.Attachments = refs
		spec.firstAttachments = refs
		spec.attachments = nil
	}
	if sealedMove != nil {
		rollback, err := m.prepareMovedForkCheckout(ctx, sealedMove, prepared)
		if err != nil {
			return DeriveResult{}, err
		}
		defer func() {
			if !childCommitted {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
				defer cancel()
				retErr = errors.Join(retErr, rollback(cleanup))
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return DeriveResult{}, err
	}
	commitStarted := time.Now()
	child, err := m.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: prepared.createOpts}))
	timing.commit = time.Since(commitStarted)
	if errors.Is(err, store.ErrSessionDerivationExists) {
		release()
		result, found, replayErr := m.replayDeriveReceipt(ctx, derivations, spec)
		if !found {
			return DeriveResult{}, errors.Join(err, replayErr)
		}
		return result, replayErr
	}
	if err != nil {
		err = deriveCreateError(err)
		result := m.committedDeriveFailure(ctx, derivations, spec)
		childCommitted = result.ChildSessionID == prepared.receipt.ChildSessionID
		release()
		m.settleDerivedReplacement(ctx, spec, result.ChildSessionID)
		return result, err
	}
	childCommitted = true
	release()
	return m.finishDerivedChild(ctx, spec, child, prepared)
}

func (m *Manager) finishDerivedChild(
	ctx context.Context, spec deriveSpec, child *Info, prepared *preparedDerive,
) (DeriveResult, error) {
	result := deriveResultFromReceipt(prepared.receipt)
	result.Child = child
	result.OriginAgentName = prepared.createOpts.Lineage.OriginAgentName
	defer m.settleDerivedReplacement(ctx, spec, child.ID)
	if hasFirstPromptContent(spec.message, spec.firstAttachments) {
		if err := m.admitDeriveFirstMessage(ctx, spec, child.ID); err != nil {
			return result, err
		}
		if refreshed, ok := m.Get(child.ID); ok {
			result.Child = refreshed.Info()
			if derivation := result.Child.Derivation; derivation != nil && derivation.Native != nil {
				result.NativeState = derivation.Native.State
			}
		}
	}
	return result, nil
}

// committedDeriveFailure is the result a failed child creation returns: the child its
// receipt names when the registration committed before the failure (activation, lifecycle
// persistence), so the caller can still open it; empty when nothing was committed.
func (m *Manager) committedDeriveFailure(
	ctx context.Context,
	derivations store.SessionDerivationStore,
	spec deriveSpec,
) DeriveResult {
	// The request may already be canceled; the receipt lookup still answers it.
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	receipt, found, err := derivations.SessionDerivationReceipt(
		lookupCtx, spec.workspaceID, spec.key, spec.childProfileID(),
	)
	if err != nil || !found || receipt.RequestFingerprint != spec.fingerprint {
		return DeriveResult{}
	}
	return deriveResultFromReceipt(receipt)
}

func validateDeriveSpec(spec deriveSpec) error {
	switch {
	case spec.sourceID == "":
		return fmt.Errorf("%w: source session id is required", ErrValidation)
	case spec.key == "":
		return fmt.Errorf("%w: idempotency key is required", ErrValidation)
	case spec.workspaceID == "" && spec.profileID == "":
		return fmt.Errorf("%w: workspace id is required", ErrValidation)
	}
	fences := spec.fences
	set := 0
	for _, fence := range []*int64{fences.ExpectedEpoch, fences.ExpectedGeneration, fences.ExpectedMaxSequence} {
		if fence == nil {
			continue
		}
		if *fence < 0 {
			return fmt.Errorf("%w: transcript fences cannot be negative", ErrValidation)
		}
		set++
	}
	if set != 0 && set != 3 {
		return fmt.Errorf("%w: set all transcript fences together or omit all three", ErrValidation)
	}
	return nil
}

func normalizeDeriveRuntime(runtime *DeriveRuntime) *DeriveRuntime {
	if runtime == nil {
		return nil
	}
	normalized := DeriveRuntime{
		Provider:        strings.TrimSpace(runtime.Provider),
		Model:           strings.TrimSpace(runtime.Model),
		ReasoningEffort: strings.TrimSpace(runtime.ReasoningEffort),
		Speed:           runtime.Speed,
		ACPOptions:      acp.CloneSessionConfigOptionSelections(runtime.ACPOptions),
	}
	if normalized.Provider == "" && normalized.Model == "" && normalized.ReasoningEffort == "" &&
		normalized.Speed == "" && len(normalized.ACPOptions) == 0 {
		return nil
	}
	return &normalized
}

// deriveRequestFingerprint identifies one derive request; fences are excluded so a retry
// after the source moved still matches its recorded outcome.
func deriveRequestFingerprint(spec deriveSpec) (string, error) {
	canonical := struct {
		Version       string                `json:"version"`
		Operation     string                `json:"operation"`
		Source        string                `json:"source_session_id"`
		Workspace     string                `json:"workspace_id"`
		Profile       string                `json:"profile_id"`
		TargetProfile string                `json:"target_profile_id,omitempty"`
		Agent         string                `json:"agent_name,omitempty"`
		Runtime       *DeriveRuntime        `json:"runtime,omitzero"`
		Route         int                   `json:"route,omitzero"`
		Name          string                `json:"name,omitempty"`
		Message       string                `json:"message,omitempty"`
		MessageID     string                `json:"message_id,omitempty"`
		ReplaceSource bool                  `json:"replace_source,omitempty"`
		Attachments   []sideAttachmentToken `json:"attachments,omitempty"`
	}{
		Version: deriveFingerprintVersion, Operation: string(spec.kind), Source: spec.sourceID,
		Workspace: spec.workspaceID, Profile: spec.profileID, Agent: spec.agentName, Runtime: spec.runtime,
		Route: spec.route, Name: spec.name, Message: spec.message, MessageID: spec.messageID,
		ReplaceSource: spec.replaceSource, Attachments: spec.attachmentTokens(),
	}
	if spec.relocation != nil {
		canonical.TargetProfile = spec.relocation.profileID
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("session: encode derive fingerprint: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func (m *Manager) derivationStore() (store.SessionDerivationStore, error) {
	derivations, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok || derivations == nil {
		return nil, errors.New("session: derivation receipt store is unavailable")
	}
	return derivations, nil
}

func (m *Manager) lockDeriveAdmission(ctx context.Context, workspaceID, key string) (func(), error) {
	_, release, err := m.lockConversationOperation(ctx, "\x00derive\x00"+workspaceID+"\x00"+key)
	return release, err
}

// validateDeriveSource refuses sources that cannot be continued or forked.
func (m *Manager) validateDeriveSource(ctx context.Context, spec deriveSpec, snapshot *deriveSnapshot) error {
	if snapshot == nil {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, spec.sourceID)
	}
	meta := &snapshot.meta
	if !matchesDeriveSourceScope(spec, meta) {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, spec.sourceID)
	}
	lineage := store.NormalizeSessionLineage(meta.ID, meta.Lineage)
	if lineage.Kind == store.LineageKindSide {
		if spec.kind == store.LineageKindSide {
			return ErrSideNested
		}
		if spec.kind != store.LineageKindContinue || !spec.replaceSource {
			return ErrSideNotDerivable
		}
	}
	if normalizeSessionType(Type(meta.SessionType)) != SessionTypeUser ||
		(lineage != nil && lineage.Kind == store.LineageKindSpawn) {
		if spec.kind == store.LineageKindSide {
			return ErrSideUnsupported
		}
		return fmt.Errorf("%w: %s", ErrSessionNotDerivable, spec.sourceID)
	}
	// A move-to-profile archives its source before copying it.
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, meta.ID); err != nil {
		if !errors.Is(err, ErrSessionArchived) {
			return err
		}
		if spec.relocation == nil && snapshot.sealedMove == nil {
			return deriveErr(ErrDeriveSourceArchived, "session %s is archived; unarchive it first", spec.sourceID)
		}
	}
	if spec.kind == store.LineageKindSide && len(snapshot.messages) == 0 {
		return ErrSideSourceEmpty
	}

	return nil
}

func matchesDeriveSourceScope(spec deriveSpec, meta *store.SessionMeta) bool {
	if strings.TrimSpace(meta.WorkspaceID) != spec.workspaceID {
		return false
	}
	if spec.sourceProfileID != "" && meta.ProfileID != spec.sourceProfileID {
		return false
	}
	return (spec.relocation == nil && spec.workspaceID != "") || meta.ProfileID == spec.profileID
}

func (m *Manager) guardDeriveMove(ctx context.Context, spec deriveSpec) (context.Context, func(), error) {
	operation := moveWrite
	if spec.kind == store.LineageKindFork {
		operation = moveFork
	}
	return m.guardMove(ctx, spec.sourceID, operation)
}

func deriveCreateError(err error) error {
	switch {
	case errors.Is(err, store.ErrSessionArchived):
		return ErrDeriveSourceArchived
	case errors.Is(err, store.ErrSessionNotFound):
		return ErrSessionNotFound
	case errors.Is(err, store.ErrSessionNotReplaceable):
		return deriveErr(ErrSessionNotDerivable, "The source session cannot be replaced.")
	default:
		if blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err); ok {
			return deriveErr(errors.Join(ErrDeriveSourceBusy, blocked), "%s", blocked.Error())
		}
		return err
	}
}

func validateDeriveTranscript(fences DeriveFences, snapshot *deriveSnapshot) error {
	if fences.ExpectedEpoch != nil && (*fences.ExpectedEpoch != snapshot.epoch ||
		*fences.ExpectedGeneration != snapshot.generation ||
		*fences.ExpectedMaxSequence != snapshot.maxSequence) {
		return deriveErr(ErrDeriveFenceConflict, "transcript changed since the fences were read")
	}
	return snapshot.cutErr
}

// resolveDeriveTargetAgent resolves the child's agent in the source workspace.
func (m *Manager) resolveDeriveTargetAgent(
	ctx context.Context,
	meta *store.SessionMeta,
	agentName string,
) (compozyconfig.AgentDef, workspacepkg.ResolvedWorkspace, error) {
	resolved, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		return compozyconfig.AgentDef{}, workspacepkg.ResolvedWorkspace{}, err
	}
	agentDef, err := m.deriveTargetAgent(&resolved, agentName)
	return agentDef, resolved, err
}

func (m *Manager) deriveTargetAgent(
	workspace *workspacepkg.ResolvedWorkspace, agentName string,
) (compozyconfig.AgentDef, error) {
	artifacts, err := m.resolveWorkspaceAgentArtifactsForSession(agentName, SessionTypeUser, workspace)
	if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		return compozyconfig.AgentDef{}, deriveErr(ErrDeriveAgentNotFound, "no agent named %q", agentName)
	}
	if err != nil {
		return compozyconfig.AgentDef{}, err
	}
	return artifacts.Agent, nil
}
