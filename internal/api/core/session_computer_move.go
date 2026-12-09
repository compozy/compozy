package core

import (
	"encoding/json/v2"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/store"
)

func computerMovePayload(move *store.SessionMove) *contract.ComputerMovePayload {
	if move == nil {
		return nil
	}
	payload := &contract.ComputerMovePayload{
		MoveID: move.MoveID, Role: move.Role, Phase: move.Phase, Generation: move.Generation,
		PendingReason: move.PendingReason, PrepareStep: move.PrepareStep,
		DeadlineAt: moveTimePayload(move.DeadlineAt), RetainedUntil: moveTimePayload(move.RetainedUntil),
		UpdatedAt: move.UpdatedAt,
		Source: contract.ComputerMoveLocationPayload{
			ComputerID: move.SourceComputerID, ComputerName: move.SourceComputerName, SessionID: move.SourceSessionID,
		},
		Target: contract.ComputerMoveLocationPayload{
			ComputerID: move.TargetComputerID, ComputerName: move.TargetComputerName, SessionID: move.TargetSessionID,
		},
	}
	if move.WorktreeDisposition != "" {
		payload.Worktree = &contract.ComputerMoveWorktreePayload{
			Disposition: move.WorktreeDisposition, Reason: move.WorktreeReason,
		}
	}
	var writers struct {
		Current   []session.MoveWriter `json:"current,case:ignore"`
		Confirmed []session.MoveWriter `json:"confirmed,case:ignore"`
		Stopped   []session.MoveWriter `json:"stopped,case:ignore"`
	}
	if move.WritersJSON != "" && (move.PendingReason == "writers_changed" || move.ErrorCode != "") {
		if err := json.Unmarshal([]byte(move.WritersJSON), &writers); err != nil {
			writers.Current, writers.Confirmed, writers.Stopped = nil, nil, nil
		}
	}
	if move.PendingReason == "writers_changed" {
		payload.Writers = &contract.ComputerMoveWritersPayload{
			Revision:  move.WritersRevision,
			Current:   sessionmove.PublicWriters(writers.Current),
			Confirmed: sessionmove.PublicWriters(writers.Confirmed),
		}
	}
	if move.ErrorCode != "" {
		payload.Error = &contract.ComputerMoveErrorPayload{
			Code: move.ErrorCode, Message: move.ErrorMessage,
			StoppedWriters: sessionmove.PublicWriters(writers.Stopped),
		}
	}
	return payload
}

func moveTimePayload(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

func computerMoveRequestPayload(req *store.SessionMoveRequest) *contract.ComputerMoveRequestPayload {
	if req == nil {
		return nil
	}
	payload := &contract.ComputerMoveRequestPayload{
		RequestID: req.RequestID, Reason: req.Reason, ContinuationPrompt: req.ContinuationPrompt,
		Status: req.Status, MoveID: req.MoveID, CreatedAt: req.CreatedAt,
	}
	if req.ComputerID != "" {
		payload.Computer = &contract.ComputerMoveRequestComputerPayload{
			ID:     req.ComputerID,
			Name:   req.ComputerName,
			Status: req.ComputerStatus,
		}
	}
	return payload
}
