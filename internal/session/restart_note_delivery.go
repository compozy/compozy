package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

type restartNoteStore interface {
	PromoteRestartNotes(context.Context, string, time.Time) error
	AddRestartNoteItems(context.Context, string, time.Time, map[string][]string) error
	AttachedRestartTurns(context.Context) ([]store.RestartNoteTurn, error)
	AttachRestartNotes(context.Context, store.RestartNoteTurn) ([]string, error)
	SettleRestartNotes(context.Context, store.RestartNoteTurn, bool) error
	RestartNoteTerminal(context.Context, string, string) (store.RestartNoteTerminal, error)
	RestartNotePermission(context.Context, string, string) (string, error)
}

func (m *Manager) restartNotes() restartNoteStore {
	if repo, ok := m.inputQueueStore.(restartNoteStore); ok {
		return repo
	}
	if repo, ok := m.sessionCatalog.(restartNoteStore); ok {
		return repo
	}
	return nil
}

// During shutdown the next boot has no ID yet. Only that boot can expose these notes.
func (m *Manager) RecordCanceledPermission(ctx context.Context, sessionID, requestID string) error {
	repo := m.restartNotes()
	if repo == nil || sessionID == "" || requestID == "" {
		return errors.New("session: missing restart note store or permission identity")
	}
	id := m.restartBoot.id
	if m.daemonShuttingDown() {
		id = ""
	}
	ref, err := json.Marshal(RestartNoteItem{Kind: RestartPermission, ID: requestID})
	if err != nil {
		return err
	}
	return repo.AddRestartNoteItems(ctx, id, m.restartBoot.at, map[string][]string{sessionID: {string(ref)}})
}

func (m *Manager) RecoverRestartNotes(ctx context.Context, processes *sessionprocess.Service) error {
	repo := m.restartNotes()
	if repo == nil || m.restartBoot.id == "" {
		return nil
	}
	m.restartBoot.processes = processes
	turns, err := repo.AttachedRestartTurns(ctx)
	if err != nil {
		return err
	}
	for _, turn := range turns {
		completed, err := m.restartNoteCompleted(ctx, turn)
		if err != nil {
			m.logger.WarnContext(
				ctx,
				"session: cannot confirm restart note delivery",
				"session_id",
				turn.SessionID,
				"error",
				err,
			)
		}
		if err := repo.SettleRestartNotes(ctx, turn, completed); err != nil {
			return err
		}
	}
	if err := repo.PromoteRestartNotes(ctx, m.restartBoot.id, m.restartBoot.at); err != nil {
		return err
	}
	if processes == nil {
		return nil
	}
	refs := make(map[string][]string)
	for id, alive := range processes.SurvivingProcesses(m.restartBoot.at) {
		for _, p := range alive {
			ref, err := json.Marshal(RestartNoteItem{Kind: RestartProcess, Process: &p})
			if err != nil {
				return err
			}
			refs[id] = append(refs[id], string(ref))
		}
	}
	if len(refs) == 0 {
		return nil
	}
	return repo.AddRestartNoteItems(ctx, m.restartBoot.id, m.restartBoot.at, refs)
}

func (m *Manager) restartNoteCompleted(ctx context.Context, turn store.RestartNoteTurn) (bool, error) {
	rows, err := m.Events(ctx, turn.SessionID, store.EventQuery{
		TurnID: turn.TurnID, TopLevelOnly: true, Types: []string{acp.EventTypeError, acp.EventTypeDone}, Limit: 2,
	})
	if err != nil {
		return false, err
	}
	if replyTurnOutcome(rows).Outcome != store.ReplyOutcomeCompleted {
		return false, nil
	}
	completed, err := subagentTurnCompleted(rows)
	if !completed || err != nil {
		return false, err
	}
	canceled, err := restartTurnCanceled(ctx, m, turn.SessionID, turn.TurnID)
	return !canceled && err == nil, err
}

func (m *Manager) injectRestartNotes(
	ctx context.Context,
	sessionID string,
	state *promptTurnDispatchState,
	req *acp.PromptRequest,
) error {
	if req.BypassesContext() {
		return nil
	}
	if state.restartNotesAttached {
		if block := state.restartNoteBlock; block != "" && !strings.Contains(req.Message, block) {
			req.Message = block + req.Message
		}
		return nil
	}
	repo := m.restartNotes()
	if repo == nil {
		return nil
	}
	rows, err := repo.AttachRestartNotes(ctx, store.RestartNoteTurn{SessionID: sessionID, TurnID: state.turnID})
	if err != nil || len(rows) == 0 {
		return err
	}
	state.restartNotesAttached = true
	notes := make([]RestartNote, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row), &notes[i]); err != nil {
			return fmt.Errorf("session: decode restart note: %w", err)
		}
	}
	view := restartNoteView{
		repo:      repo,
		sessionID: sessionID,
		admitted:  m.SyntheticWakeAdmitted,
		processes: m.restartBoot.processes,
	}
	block, err := BuildRestartNote(ctx, notes, view.resolve)
	if err != nil {
		return err
	}
	if block != "" {
		state.restartNoteBlock = block + "\n\n"
		req.Message = state.restartNoteBlock + req.Message
	}
	return nil
}

func (m *Manager) finishRestartNotes(ctx context.Context, state *promptTurnDispatchState, success bool) {
	if !state.restartNotesAttached {
		return
	}
	turn := store.RestartNoteTurn{SessionID: state.session.ID, TurnID: state.turnID}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	completed := false
	if success {
		var err error
		completed, err = m.restartNoteCompleted(cleanup, turn)
		if err != nil {
			m.logger.WarnContext(
				cleanup,
				"session: cannot confirm restart note delivery",
				"session_id",
				turn.SessionID,
				"error",
				err,
			)
		}
	}
	if err := m.restartNotes().SettleRestartNotes(cleanup, turn, completed); err != nil {
		m.logger.WarnContext(cleanup, "session: cannot settle restart note", "session_id", turn.SessionID, "error", err)
	}
}
