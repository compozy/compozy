package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type moveRequestJournal interface {
	AdmitSessionMove(context.Context, *store.SessionMove, string) error
	SessionMoveRequest(context.Context, string) (store.SessionMoveRequest, bool, error)
	OpenSessionMoveRequest(context.Context, string) (store.SessionMoveRequest, bool, error)
	ExpiredSessionMoveRequest(context.Context, string, time.Time) (store.SessionMoveRequest, bool, error)
	ProposeSessionMoveRequest(context.Context, store.SessionMoveRequest) (store.SessionMoveRequest, error)
	ResolveSessionMoveRequest(context.Context, string, string, time.Time) (store.SessionMoveRequest, error)
}

type ErrMoveRequestClosed struct {
	Status       string
	SupersededBy string
}

func (e *ErrMoveRequestClosed) Error() string { return "This move request was " + e.Status + "." }

func (s *MoveService) requestJournal() (moveRequestJournal, error) {
	requests, ok := s.journal.(moveRequestJournal)
	if !ok {
		return nil, errors.New("session: move request journal is unavailable")
	}
	return requests, nil
}

func (s *MoveService) pendingMoveRequest(
	ctx context.Context,
	sessionID, requestID string,
) (store.SessionMoveRequest, error) {
	requests, err := s.requestJournal()
	if err != nil {
		return store.SessionMoveRequest{}, err
	}
	row, found, err := requests.SessionMoveRequest(ctx, requestID)
	if err == nil {
		switch {
		case !found || (sessionID != "" && row.SessionID != sessionID):
			err = moveError("move_request_not_found")
		case row.Status != store.MovePending:
			err = &ErrMoveRequestClosed{Status: row.Status, SupersededBy: row.SupersededBy}
		}
	}
	return row, err
}

func (s *MoveService) insertAdmittedMove(ctx context.Context, row *store.SessionMove, requestID string) error {
	if requestID == "" {
		return s.journal.InsertSessionMove(ctx, row)
	}
	requests, err := s.requestJournal()
	if err != nil {
		return err
	}
	err = requests.AdmitSessionMove(ctx, row, requestID)
	if errors.Is(err, ErrMoveConflict) {
		if _, requestErr := s.pendingMoveRequest(ctx, row.SessionID, requestID); requestErr != nil {
			return requestErr
		}
	}
	return err
}

func (s *MoveService) Propose(
	ctx context.Context,
	id, computerID, prompt, reason string,
) (store.SessionMoveRequest, error) {
	if len(prompt) > 16<<10 || len(reason) > 1<<10 {
		return store.SessionMoveRequest{}, &MoveError{
			Code:  "invalid_request",
			Cause: errors.New("move proposal text exceeds its limits"),
		}
	}
	ctx, release, err := s.manager.guardMove(ctx, id, moveMetadata)
	if err != nil {
		return store.SessionMoveRequest{}, err
	}
	defer release()
	info, err := s.manager.Status(ctx, id)
	if err != nil {
		return store.SessionMoveRequest{}, err
	}
	if info.ArchivedAt != nil || info.Type != SessionTypeUser || info.InstanceID != "" ||
		store.HierarchyParentSessionID(info.Lineage) != "" {
		return store.SessionMoveRequest{}, moveError("move_not_eligible")
	}
	if info.ComputerMove != nil && info.ComputerMove.Phase != store.MovePending {
		if err := checkMoveOperation(info.ComputerMove, moveWrite); err != nil {
			return store.SessionMoveRequest{}, err
		}
	}
	requests, err := s.requestJournal()
	if err != nil {
		return store.SessionMoveRequest{}, err
	}
	row := store.SessionMoveRequest{
		RequestID: "mvr_" + ulid.Make().String(), SessionID: info.ID, ComputerID: computerID,
		ContinuationPrompt: prompt, Reason: reason, Status: store.MovePending, CreatedAt: s.manager.now(),
	}
	old, err := requests.ProposeSessionMoveRequest(ctx, row)
	if err != nil {
		return store.SessionMoveRequest{}, err
	}
	s.manager.recordMoveRequestReceiptBestEffort(ctx, old)
	s.manager.PublishMoveEvent(
		ctx,
		row.SessionID,
		events.SessionMoveRequested,
		row.RequestID,
		map[string]any{
			"by":              LinkProvenanceAgent,
			"request_id":      row.RequestID,
			sessionIDFieldKey: row.SessionID,
			"computer_id":     row.ComputerID,
		},
	)
	if updated, err := s.manager.Status(ctx, info.ID); err == nil {
		s.manager.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, updated))
	}
	return row, nil
}

func (s *MoveService) Dismiss(ctx context.Context, sessionID, requestID string) error {
	row, err := s.pendingMoveRequest(ctx, sessionID, requestID)
	if err != nil {
		return err
	}
	ctx, release, err := s.manager.lockMoveAdmission(ctx, row.SessionID, false)
	if err != nil {
		return err
	}
	defer release()
	if _, err := s.pendingMoveRequest(ctx, row.SessionID, requestID); err != nil {
		return err
	}
	requests, err := s.requestJournal()
	if err != nil {
		return err
	}
	closed, err := requests.ResolveSessionMoveRequest(ctx, requestID, "dismissed", s.manager.now())
	if errors.Is(err, ErrMoveConflict) {
		if _, requestErr := s.pendingMoveRequest(ctx, row.SessionID, requestID); requestErr != nil {
			return requestErr
		}
	}
	if err == nil {
		s.manager.recordMoveRequestReceiptBestEffort(ctx, closed)
	}
	return err
}

func (s *MoveService) recordConfirmedMoveRequest(ctx context.Context, move *store.SessionMove, id string) error {
	if id == "" {
		return nil
	}
	requests, err := s.requestJournal()
	if err != nil {
		return err
	}
	request, found, err := requests.SessionMoveRequest(ctx, id)
	if err != nil || !found {
		return err
	}
	return s.manager.recordMoveRequestReceipt(ctx, request, cmp.Or(move.TargetComputerName, move.TargetComputerID))
}

func (m *Manager) recordMoveRequestReceiptBestEffort(ctx context.Context, request store.SessionMoveRequest) {
	if err := m.recordMoveRequestReceipt(ctx, request, ""); err != nil {
		m.logger.WarnContext(
			ctx,
			"could not record session move receipt",
			"request_id",
			request.RequestID,
			"error",
			err,
		)
	}
}

func (m *Manager) recordMoveRequestReceipt(
	ctx context.Context,
	request store.SessionMoveRequest,
	computer string,
) error {
	var summary string
	switch request.Status {
	case "moved":
		summary = "Moved to " + computer
	case "dismissed":
		summary = "Dismissed"
	case "dismissed_by_input":
		summary = "Dismissed: you sent a message"
	case store.MoveFailed:
		summary = fmt.Sprintf("Move to %s failed: %s", computer, request.ErrorCode)
	case sessionStateExpired:
		summary = "Expired"
	case "superseded":
		summary = "Superseded"
	default:
		return nil
	}
	err := m.recordSessionMoveMarker(ctx, request.SessionID, transcript.MarkerSessionMoveRequest,
		request.RequestID, summary, "request_id")
	if err != nil {
		m.logger.WarnContext(ctx, "record session move request receipt", "request_id", request.RequestID, "error", err)
	}
	if info, statusErr := m.Status(ctx, request.SessionID); statusErr == nil {
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, info))
	}
	return err
}

func (m *Manager) recordExpiredMoveRequest(ctx context.Context, info *Info) {
	if info.ArchivedAt == nil {
		return
	}
	if journal, ok := m.moveReader().(moveRequestJournal); ok {
		if row, found, err := journal.ExpiredSessionMoveRequest(ctx, info.ID, *info.ArchivedAt); err == nil && found {
			m.recordMoveRequestReceiptBestEffort(ctx, row)
		}
	}
}

func (m *Manager) onMoveDurableInput(ctx context.Context, admission store.SessionPromptAdmission, created bool) {
	if created && admission.HumanIngress && !admission.AppIngress &&
		ctx.Value(moveHumanPromptContextKey{}) == admission.SessionID {
		m.onMoveHumanInput(ctx, admission.SessionID)
	}
}

func (m *Manager) onMovePromptResult(ctx context.Context, id string, result SendPromptResult) {
	if result.Replayed {
		return
	}
	switch result.Status {
	case store.SessionPromptResultStatusAccepted, store.SessionPromptResultStatusQueued,
		store.SessionPromptResultStatusInterrupting, store.SessionPromptResultStatusSteering:
		m.onMoveHumanInput(ctx, cmp.Or(result.TargetSessionID, id))
	}
}

func (m *Manager) onMoveHumanInput(ctx context.Context, id string) {
	m.mu.RLock()
	service := m.moveService
	m.mu.RUnlock()
	if service == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := service.cancelMoveByInput(ctx, id); err != nil {
		m.logger.ErrorContext(ctx, "cancel session move after admitted input", "session_id", id, "error", err)
	}
}

func (s *MoveService) cancelMoveByInput(ctx context.Context, id string) error {
	row, err := s.manager.sessionMove(ctx, id)
	if err != nil {
		return err
	}
	if row.Role == store.MoveRoleSource && row.Phase == store.MovePending {
		if _, err := s.decideSource(
			ctx,
			&row,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: remoteproto.MoveCanceledByInputCode},
			true,
		); err != nil {
			return err
		}
	}
	requests, ok := s.journal.(moveRequestJournal)
	if !ok {
		return nil
	}
	request, found, err := requests.OpenSessionMoveRequest(ctx, id)
	if err != nil || !found || request.Status != store.MovePending {
		return err
	}
	closed, err := requests.ResolveSessionMoveRequest(ctx, request.RequestID, "dismissed_by_input", s.manager.now())
	if err == nil {
		s.manager.recordMoveRequestReceiptBestEffort(ctx, closed)
	}
	return err
}
