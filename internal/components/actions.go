package components

import (
	"cmp"
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/acp"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var (
	ErrActionBlockNotFound = errors.New("component_block_not_found")
	ErrActionNotFound      = errors.New("component_action_not_found")
	ErrActionForbidden     = errors.New("component_action_forbidden")
	ErrActionStale         = errors.New("component_action_stale")
	ErrActionInvalidInput  = errors.New("component_action_invalid_input")
)

type actionStore interface {
	ComponentBlock(context.Context, string, string) (store.ComponentRecord, error)
}

type actionPermissions interface {
	TranscriptActionPermissions(context.Context, extensionpkg.InstanceKey) (active, canPrompt bool, err error)
}

type actionSessions interface {
	Status(context.Context, string) (*session.Info, error)
	SendPrompt(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error)
}

type ActionDependencies struct {
	Sessions    actionSessions
	Tools       tools.Registry
	Approvals   tools.ApprovalCoordinator
	Tokens      tools.ApprovalTokenIssuer
	ApprovalTTL time.Duration
	Now         func() time.Time
}

type ActionReference struct {
	BlockID      string
	ActionID     string
	ViewSession  string
	Revision     string
	DraftVariant string
}

type ActionResult struct {
	Kind       transcriptblock.ActionKind
	ApprovalID string
	InputID    string
	App        string
}

type actionSnapshot struct {
	record store.ComponentRecord
	block  transcriptblock.Block
}

func (s *Service) loadActionSnapshot(ctx context.Context, sessionID, blockID string) (actionSnapshot, error) {
	storage, ok := s.store.(actionStore)
	if !ok {
		return actionSnapshot{}, errors.New("component snapshot reader unavailable")
	}
	record, err := storage.ComponentBlock(ctx, sessionID, blockID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && record.BlockID == "") {
		return actionSnapshot{}, ErrActionBlockNotFound
	}
	if err != nil {
		return actionSnapshot{}, err
	}
	snapshot := actionSnapshot{record: record}
	if record.Status == store.ComponentOK {
		if err := jsonv2.Unmarshal(record.Block, &snapshot.block); err != nil {
			return actionSnapshot{}, err
		}
	}
	return snapshot, nil
}

func (s *Service) AvailableActions(ctx context.Context, info *session.Info, blockID string) ([]string, error) {
	snapshot, err := s.loadActionSnapshot(ctx, info.ID, blockID)
	if err != nil {
		return nil, err
	}
	return s.availableActions(ctx, info, snapshot.record.Extension, transcriptblock.Actions(snapshot.block))
}

func (s *Service) availableActions(
	ctx context.Context, info *session.Info, owner string, actions map[string]transcriptblock.Action,
) ([]string, error) {
	ids := make([]string, 0, len(actions))
	if len(actions) == 0 {
		return ids, nil
	}
	var active, canPrompt bool
	if info.ArchivedAt == nil && owner != "" {
		var err error
		active, canPrompt, err = s.actionPermissions(ctx, info, owner)
		if err != nil {
			return nil, err
		}
	}
	deps := s.actionDependencies()
	scope := componentToolScope(info)
	for id, action := range actions {
		if action.Kind == transcriptblock.ActionCopy || action.Kind == transcriptblock.ActionURL {
			ids = append(ids, id)
			continue
		}
		if !active || authorizeAction(owner, action, canPrompt) != nil {
			continue
		}
		switch action.Kind {
		case transcriptblock.ActionTool:
			if err := checkComponentTool(ctx, deps.Tools, scope, owner, action); err != nil {
				if errors.Is(err, ErrActionForbidden) {
					continue
				}
				return nil, err
			}
		case transcriptblock.ActionPromptSession:
			if deps.Sessions == nil {
				continue
			}
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

func (s *Service) RunAction(
	ctx context.Context, info *session.Info, caller session.PromptCaller, ref ActionReference,
) (result ActionResult, err error) {
	snapshot, action, err := s.resolveAction(ctx, info.ID, ref)
	if err != nil {
		return ActionResult{}, err
	}
	defer func() { s.recordAction(ctx, info, snapshot.record, action, result, err) }()
	if err := s.checkAction(ctx, info, snapshot.record.Extension, action); err != nil {
		return ActionResult{}, err
	}
	deps := s.actionDependencies()
	if ref.DraftVariant != "" &&
		(action.Kind != transcriptblock.ActionPromptSession || action.Content != transcriptblock.ActiveDraftContent) {
		return ActionResult{}, ErrActionInvalidInput
	}
	switch action.Kind {
	case transcriptblock.ActionTool:
		return beginComponentToolAction(ctx, deps, info, ref, snapshot.record.Extension, action)
	case transcriptblock.ActionPromptSession:
		return sendComponentPrompt(ctx, deps, info.ID, caller, snapshot, action, ref.DraftVariant)
	case transcriptblock.ActionNavigate:
		return ActionResult{Kind: action.Kind, App: action.App}, nil
	default:
		return ActionResult{}, ErrActionForbidden
	}
}

func (s *Service) resolveAction(
	ctx context.Context, sessionID string, ref ActionReference,
) (actionSnapshot, transcriptblock.Action, error) {
	snapshot, err := s.loadActionSnapshot(ctx, sessionID, ref.BlockID)
	if err != nil {
		return actionSnapshot{}, transcriptblock.Action{}, err
	}
	if (ref.ViewSession == "") != (ref.Revision == "") {
		return actionSnapshot{}, transcriptblock.Action{}, ErrActionInvalidInput
	}
	if ref.ViewSession != "" {
		snapshot.block, err = s.liveActionBlock(sessionID, ref)
		if err != nil {
			return actionSnapshot{}, transcriptblock.Action{}, err
		}
	}
	action, found := transcriptblock.Actions(snapshot.block)[ref.ActionID]
	if !found {
		return actionSnapshot{}, transcriptblock.Action{}, ErrActionNotFound
	}
	if action.Kind == transcriptblock.ActionTool {
		toolID, err := componentToolID(snapshot.record.Extension, action.Tool)
		if err != nil {
			return actionSnapshot{}, transcriptblock.Action{}, err
		}
		action.Tool = toolID.String()
	}
	return snapshot, action, nil
}

func (s *Service) checkAction(
	ctx context.Context,
	info *session.Info,
	owner string,
	action transcriptblock.Action,
) error {
	if info.ArchivedAt != nil {
		return ErrActionForbidden
	}
	if err := authorizeAction(owner, action, true); err != nil {
		return err
	}
	active, canPrompt, err := s.actionPermissions(ctx, info, owner)
	if err != nil {
		return err
	}
	if active {
		return authorizeAction(owner, action, canPrompt)
	}
	return extensionpkg.ErrComponentExtensionInactive
}

func authorizeAction(owner string, action transcriptblock.Action, canPrompt bool) error {
	if owner == "" {
		return ErrActionForbidden
	}
	switch action.Kind {
	case transcriptblock.ActionTool:
		_, err := componentToolID(owner, action.Tool)
		return err
	case transcriptblock.ActionPromptSession:
		if canPrompt {
			return nil
		}
	case transcriptblock.ActionNavigate:
		return nil
	}
	return ErrActionForbidden
}

func (s *Service) actionPermissions(ctx context.Context, info *session.Info, owner string) (bool, bool, error) {
	runtime, ok := s.renderer().(actionPermissions)
	if !ok {
		return false, false, nil
	}
	return runtime.TranscriptActionPermissions(
		ctx,
		extensionpkg.ProfileInstanceKey(owner, info.ProfileID, info.WorkspaceID),
	)
}

func (s *Service) actionDependencies() ActionDependencies {
	if s.actions == nil {
		return ActionDependencies{}
	}
	return s.actions()
}

func sendComponentPrompt(
	ctx context.Context, deps ActionDependencies, sessionID string, caller session.PromptCaller,
	snapshot actionSnapshot, action transcriptblock.Action, variant string,
) (ActionResult, error) {
	content, ok := transcriptblock.PromptContent(snapshot.block, action.Content, variant)
	if !ok || strings.TrimSpace(content) == "" {
		return ActionResult{}, ErrActionInvalidInput
	}
	if deps.Sessions == nil {
		return ActionResult{}, errors.New("component prompt runtime unavailable")
	}
	inputID := "in_" + ulid.Make().String()
	result, err := deps.Sessions.SendPrompt(ctx, sessionID, session.SendPromptOpts{
		Message: content, MessageID: inputID, IdempotencyKey: inputID,
		Mode: session.BusyInputModeQueue, Caller: caller,
		Origin: &acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindComponent, Provenance: "component:" + snapshot.record.ComponentID,
			TitleAtSend: snapshot.record.Title,
		},
	})
	if err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Kind: action.Kind, InputID: cmp.Or(result.QueueEntryID, result.MessageID)}, nil
}

func componentToolScope(info *session.Info) tools.Scope {
	return tools.Scope{
		WorkspaceID: info.WorkspaceID, SessionID: info.ID, ProfileID: cmp.Or(info.ProfileID, store.DefaultProfileID),
		ActorKind: string(workspaceaccess.ActorHuman), Operator: true,
	}
}

func (s *Service) recordAction(
	ctx context.Context, info *session.Info, record store.ComponentRecord,
	action transcriptblock.Action, result ActionResult, err error,
) {
	outcome := "completed"
	switch {
	case err != nil:
		outcome = "failed"
	case result.ApprovalID != "":
		outcome = "approval_pending"
	}
	s.logger.InfoContext(ctx, "component.action",
		"session_id", info.ID, "workspace_id", info.WorkspaceID,
		"component_id", record.ComponentID, "action_kind", action.Kind, "result", outcome,
		"error_code", componentActionErrorCode(err))
	s.countAction(info, action.Kind, outcome)
}

func componentActionErrorCode(err error) string {
	for _, code := range []error{
		ErrActionInvalidInput, ErrActionForbidden, extensionpkg.ErrComponentExtensionInactive,
	} {
		if errors.Is(err, code) {
			return code.Error()
		}
	}
	if err != nil {
		return "action_failed"
	}
	return ""
}
