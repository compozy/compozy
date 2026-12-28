package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

var (
	ErrSideUnavailable            = store.ErrSessionSideUnavailable
	ErrSideMessageRequired        = errors.New("write a question for the side chat")
	ErrSideAttachmentsUnsupported = errors.New("the session attachment store is unavailable")
	ErrSideSourceEmpty            = errors.New("send a message first, then open a side chat")
	ErrSideNested                 = errors.New("side chats can't open side chats")
	ErrSideUnsupported            = errors.New("side chats are available on your own sessions")
	ErrSideParentArchived         = store.ErrSessionSideParentArchived
	ErrSideNotDerivable           = errors.New("side chats only support replacing the current agent")
	ErrSideFixedParent            = errors.New("side chats stay with their session")
	ErrSideWorktreeFixed          = errors.New("change worktrees in the main session")
	ErrSideLaterUnsupported       = errors.New("side chats can't be parked. Park the main session instead")
	ErrSideGoalUnsupported        = errors.New("set Goals in the main session")
	ErrNotSide                    = store.ErrSessionNotSide
	ErrSideFamilyChanged          = store.ErrSessionSideFamilyChanged
	ErrSideDeletePartial          = errors.New("side chat deletion failed")
	ErrSideSpawnUnsupported       = errors.New("start that from the main session")
)

const sideBoundary = `<compozy_side_chat>
Everything before this boundary is history inherited from the main session. It is reference only, not your task.
Only messages after this boundary are active.
Do not continue, execute, or complete plans, tool calls, approvals, or edits from the inherited history.
You are a side chat: answer questions and do read-only inspection without disrupting the main session.
Do not modify files, git state, permissions, configuration, or workspace state unless the user explicitly asks in this
side chat. Keep any requested change minimal.
Do not start subagents, Loops, Goals, monitors, or scheduled work, and do not change worktrees.
Point the user to the main session for those.
</compozy_side_chat>`

type SideAttachmentInput struct {
	SourceAttachmentID string
	LocalFilePath      string
	Bytes              []byte
	ContentSHA256      string
	DisplayName        string
}

type SideRuntimeOverride struct {
	Provider        string
	Model           string
	ReasoningEffort string
	Speed           speedpkg.Speed
	ACPOptions      []acp.SessionConfigOptionSelection
}

type OpenSideOpts struct {
	AgentName       string
	Runtime         *SideRuntimeOverride
	Attachments     []SideAttachmentInput
	SourceSessionID string
	WorkspaceID     string
	ProfileID       string
	Message         string
	Name            string
	IdempotencyKey  string
}

func (m *Manager) OpenSide(ctx context.Context, opts OpenSideOpts) (DeriveResult, error) {
	if ctx == nil || m == nil {
		return DeriveResult{}, fmt.Errorf("%w: manager and context are required", ErrValidation)
	}
	if !hasFirstPromptContent(opts.Message, opts.Attachments) {
		return DeriveResult{}, ErrSideMessageRequired
	}
	inputs, err := normalizeSideAttachments(opts.Attachments)
	if err != nil {
		return DeriveResult{}, err
	}
	var runtime *DeriveRuntime
	if opts.Runtime != nil {
		runtime = normalizeDeriveRuntime(new(DeriveRuntime(*opts.Runtime)))
		if runtime != nil {
			runtime.Speed, runtime.ACPOptions, err = normalizeCreateRuntimeOptions(
				&CreateOpts{Speed: runtime.Speed, ACPOptions: runtime.ACPOptions},
			)
			if err != nil {
				return DeriveResult{}, err
			}
		}
	}
	return m.deriveSession(ctx, deriveSpec{
		agentName: strings.TrimSpace(opts.AgentName), runtime: runtime, attachments: inputs,
		kind: store.LineageKindSide, sourceID: strings.TrimSpace(opts.SourceSessionID),
		workspaceID: strings.TrimSpace(opts.WorkspaceID), profileID: strings.TrimSpace(opts.ProfileID),
		sourceProfileID: strings.TrimSpace(opts.ProfileID), message: strings.TrimSpace(opts.Message),
		name: strings.TrimSpace(opts.Name), key: strings.TrimSpace(opts.IdempotencyKey),
	})
}

func isSideLineage(lineage *store.SessionLineage) bool {
	return lineage != nil && lineage.Kind == store.LineageKindSide
}

func (m *Manager) snapshotSideRuntime(snapshot *deriveSnapshot) {
	meta := &snapshot.meta
	if live, ok := m.Get(meta.ID); ok {
		live.mu.RLock()
		*meta = live.metaLocked()
		info := live.infoLocked()
		live.mu.RUnlock()
		runtime := info.EffectiveRuntime()
		meta.Provider, meta.Model, meta.ReasoningEffort = runtime.Provider, runtime.Model, runtime.ReasoningEffort
		meta.Speed = runtime.Speed
		meta.SetACPOptions(storeOptionSelectionsFromACP(runtime.ACPOptions))
	} else if selected, _ := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue()); selected != nil {
		meta.Provider, meta.Model, meta.ReasoningEffort = selected.Provider, selected.Model, selected.ReasoningEffort
		meta.Speed = selected.Speed
		meta.SetACPOptions(selected.ACPOptions)
	}
}

func sidePermissions(meta *store.SessionMeta) compozyconfig.PermissionMode {
	mode := meta.EffectivePermissionsValue()
	if mode == "" && meta.CreationProfile != nil {
		mode = meta.CreationProfile.Permissions
	}
	return compozyconfig.PermissionMode(mode)
}

func applySideCreate(opts *CreateOpts, meta *store.SessionMeta, name string) {
	opts.Name = strings.TrimSpace(name)
	opts.Permissions = sidePermissions(meta)
	opts.PromptOverlay = sideBoundaryV2
	lineage := store.NormalizeSessionLineage(meta.ID, meta.Lineage)
	opts.Lineage.PermissionPolicy = store.NormalizeSessionPermissionPolicy(lineage.PermissionPolicy)
}

func validateUserParentLineageShape(lineage *store.SessionLineage) error {
	if !isSideLineage(lineage) {
		return validateProvenanceLineageShape(lineage)
	}
	parentLineage := *lineage
	parentLineage.PermissionPolicy = store.SessionPermissionPolicy{}
	return validateProvenanceLineageShape(&parentLineage)
}

func sideInProgressNote(source string, at time.Time) transcript.Message {
	note := abortedReplayNote(at)
	note.ID = "sys_turn_in_progress"
	note.Content = "<compozy_turn_in_progress>The source session was still working on this turn " +
		"when this side chat was opened. The messages above are a snapshot of it; the source continues after this point. " +
		"Use compozy__session_history on " + source + " if the user asks what happened since.</compozy_turn_in_progress>"
	return note
}

func sideDispatchMessage(s *Session, delivery PromptDelivery, replay, question string) (string, int64) {
	meta := s.Meta()
	if isSideLineage(meta.Lineage) && meta.ImportedContext != nil &&
		meta.ImportedContext.Consumed == nil && delivery == PromptDeliveryNormal {
		question = effectiveSideBoundary(&meta) + "\n\n" + question
	}
	if meta.Lineage != nil && meta.Lineage.Kind == store.LineageKindMove && replay != "" &&
		strings.HasPrefix(question, "<compozy-environment-change>") {
		const closeNotice = "</compozy-environment-change>"
		if notice, continuation, found := strings.Cut(question, closeNotice); found {
			return notice + closeNotice + "\n\n" + promptWithResumeReplay(replay, continuation), 0
		}
	}
	return promotedPrompt(&meta, delivery, promptWithResumeReplay(replay, question))
}

func (m *Manager) ListSides(ctx context.Context, workspaceID, sourceID string, includeArchived bool) ([]*Info, error) {
	source, err := m.readSessionMetaReadOnly(ctx, sourceID)
	if errors.Is(err, ErrSessionNotFound) {
		info, catalogErr := m.durableSessionInfoForLifecycleTransition(ctx, sourceID)
		if catalogErr != nil {
			return nil, catalogErr
		}
		source = store.SessionMeta{
			ID: info.ID, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID,
			SessionType: string(info.Type), Lineage: info.Lineage,
		}
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if source.WorkspaceID != strings.TrimSpace(workspaceID) {
		return nil, ErrSessionNotFound
	}
	if isSideLineage(source.Lineage) {
		return nil, ErrSideNested
	}
	if normalizeSessionType(Type(source.SessionType)) != SessionTypeUser ||
		(source.Lineage != nil && source.Lineage.Kind == store.LineageKindSpawn) {
		return nil, ErrSideUnsupported
	}
	sides, ok := m.sessionCatalog.(store.SessionSideStore)
	if !ok {
		return nil, ErrSideUnavailable
	}
	for range maxDeleteTreePasses {
		infos, err := m.listSideSnapshot(ctx, sides, workspaceID, source.ID, source.ProfileID, includeArchived)
		if !errors.Is(err, ErrSideFamilyChanged) {
			return infos, err
		}
	}
	return nil, ErrSideFamilyChanged
}

func (m *Manager) listSideSnapshot(
	ctx context.Context, sides store.SessionSideStore, workspaceID, sourceID, profileID string, includeArchived bool,
) ([]*Info, error) {
	rows, err := sides.ListSessionSides(ctx, workspaceID, sourceID, includeArchived)
	if err != nil {
		return nil, err
	}
	infos := sessionInfosFromCatalog(rows)
	for i, info := range infos {
		if info.ProfileID != profileID {
			return nil, ErrSessionNotFound
		}
		if live, ok := m.Get(info.ID); ok {
			infos[i] = live.Info()
			infos[i].ArchivedAt = info.ArchivedAt
		}
		revision, err := m.lastReplyRevision(ctx, info.ID)
		if err != nil {
			return nil, err
		}
		infos[i].LastReplyRevision = revision
	}
	if err := m.projectSideFamilies(ctx, infos); err != nil {
		return nil, err
	}
	return infos, nil
}

func (m *Manager) lastReplyRevision(ctx context.Context, id string) (_ int64, err error) {
	reader, cleanup, err := m.openQueryRecorder(ctx, id)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, cleanup()) }()
	counter, ok := reader.(interface {
		LastReplyRevision(context.Context) (int64, error)
	})
	if !ok {
		return 0, errors.New("session: transcript reader cannot read the last reply")
	}
	return counter.LastReplyRevision(ctx)
}

func (m *Manager) refuseSideOperation(ctx context.Context, id string, refusal error) error {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return err
	}
	if isSideLineage(meta.Lineage) {
		return refusal
	}
	return nil
}

func (m *Manager) requireSideParentUnarchived(ctx context.Context, id string) error {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return err
	}
	if !isSideLineage(meta.Lineage) {
		return nil
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, meta.Lineage.ParentSessionID); err != nil {
		if errors.Is(err, ErrSessionArchived) {
			return ErrSideParentArchived
		}
		return err
	}
	return nil
}

// SideErrorMessage presents the approved side-chat copy independently of internal error formatting.
func SideErrorMessage(err error) string {
	for _, refusal := range []struct {
		err     error
		message string
	}{
		{ErrSideMessageRequired, "Write a question for the side chat."},
		{ErrSideAttachmentsUnsupported, "The session attachment store is unavailable."},
		{ErrSideSourceEmpty, "Send a message first, then open a side chat."},
		{ErrSideNested, "Side chats can't open side chats."},
		{ErrSideUnsupported, "Side chats are available on your own sessions."},
		{ErrSideNotDerivable, "Side chats can't be forked. Promote this side chat to a session first."},
		{ErrSideFixedParent, "Side chats stay with their session."},
		{ErrSideWorktreeFixed, "Change worktrees in the main session."},
		{ErrSideLaterUnsupported, "Side chats can't be parked. Park the main session instead."},
		{ErrSideGoalUnsupported, "Set Goals in the main session."},
		{ErrSideSpawnUnsupported, "Start governed workers from the main session, or delegate a subagent instead."},
		{ErrSideLoopUnsupported, "Start Loops from the main session."},
		{ErrNotSide, "Only side chats can be promoted."},
		{ErrSideFamilyChanged, "This side chat changed while the dialog was open. " +
			"Review the updated summary and confirm again."},
		{ErrSideParentArchived, "Unarchive its session first."},
	} {
		if errors.Is(err, refusal.err) {
			return refusal.message
		}
	}
	return ""
}
