package session

import (
	"errors"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/transcript"
)

func TestSessionMoveRequests(t *testing.T) {
	t.Parallel()
	// UT-050, UT-052 and UT-129. Proposals project separately from ACP interactions.
	t.Run("Should supersede a proposal, keep its receipt and refuse closed or foreign cards", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		ctx := t.Context()
		prompt := strings.Repeat("x", 12<<10)
		first, err := moves.Propose(ctx, source.ID, "target", prompt, "Continue on the devbox.")
		requireMoveOK(t, err)
		db := moves.journal.(*globaldb.GlobalDB)
		interactions, err := db.ListPendingInteractions(ctx, source.ID, nil)
		requireMoveOK(t, err)
		requireMoveEqual(t, 0, len(interactions))
		info, err := h.manager.Status(ctx, source.ID)
		requireMoveOK(t, err)
		requireMoveEqual(t, first.RequestID, info.ComputerMoveRequest.RequestID)
		requireMoveEqual(t, prompt, info.ComputerMoveRequest.ContinuationPrompt)
		requireMoveEqual(t, 0, info.PendingClarifyCount)
		requireMoveEqual(t, 0, info.PendingPermissionCount)
		second, err := moves.Propose(ctx, source.ID, "", "Next.", "")
		requireMoveOK(t, err)
		input.Admission.RequestID = first.RequestID
		_, err = moves.Admit(ctx, input)
		closed, ok := errors.AsType[*ErrMoveRequestClosed](err)
		requireMoveEqual(t, true, ok)
		requireMoveEqual(t, "superseded", closed.Status)
		requireMoveEqual(t, second.RequestID, closed.SupersededBy)
		other := createSession(t, h)
		input.Source.SessionID, input.Admission.RequestID = other.ID, second.RequestID
		_, err = moves.Admit(ctx, input)
		requireMoveEqual(t, "move_request_not_found", MoveErrorCode(err))
		requireMoveOK(t, moves.Dismiss(ctx, source.ID, second.RequestID))
		input.Source.SessionID = source.ID
		_, err = moves.Admit(ctx, input)
		closed, ok = errors.AsType[*ErrMoveRequestClosed](err)
		requireMoveEqual(t, true, ok)
		requireMoveEqual(t, "dismissed", closed.Status)
		_, exists, err := db.SessionMove(ctx, input.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, false, exists)
		receipts := transcriptMarkersOfKind(t, h.manager, source.ID, transcript.MarkerSessionMoveRequest)
		requireMoveEqual(t, 2, len(receipts))
	})

	// UT-053. Direct human ingress dismisses a pending card even without a move.
	t.Run("Should dismiss an open proposal when the operator sends a message", func(t *testing.T) {
		t.Parallel()
		h, source, moves, _ := newMoveTestSource(t)
		request, err := moves.Propose(t.Context(), source.ID, "", "", "")
		requireMoveOK(t, err)
		events, err := h.manager.Prompt(t.Context(), source.ID, "Stay here.")
		requireMoveOK(t, err)
		for range events {
		}
		assertMoveRequestStatus(t, moves, request.RequestID, "dismissed_by_input", "")
	})

	// UT-129. The real global database expires cards on archive and cascades on delete.
	t.Run("Should expire a request on ordinary archive and remove it on delete", func(t *testing.T) {
		t.Parallel()
		h, source, moves, _ := newMoveTestSource(t)
		ctx := t.Context()
		request, err := moves.Propose(ctx, source.ID, "", "", "")
		requireMoveOK(t, err)
		_, err = h.manager.ArchiveWithStop(ctx, h.workspaceID, source.ID)
		requireMoveOK(t, err)
		assertMoveRequestStatus(t, moves, request.RequestID, "expired", "")
		requireMoveOK(t, h.manager.Delete(ctx, source.ID))
		_, found, err := moves.journal.(*globaldb.GlobalDB).SessionMoveRequest(ctx, request.RequestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, false, found)
	})
}

// UT-051 and UT-137. The move journal and the request change state in the same store transaction.
func TestConfirmedSessionMoveRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, decision, code, status, requestError string
	}{
		{"Should mark the card moved when commit archives the source", "commit", "", "moved", ""},
		{"Should mark an ordinary abort failed with its error code", "abort", "move_bundle_too_large", "failed", "move_bundle_too_large"},
		{"Should dismiss the card after an operator cancels", "abort", "", "dismissed", ""},
		{"Should dismiss by input when human ingress cancels the move", "abort", remoteproto.MoveCanceledByInputCode, "dismissed_by_input", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, moves, input := newMoveTestSource(t)
			ctx := t.Context()
			release := holdMoveTurn(t, source)
			request, err := moves.Propose(ctx, source.ID, "target", "Card continuation.", "")
			requireMoveOK(t, err)
			input.Admission.RequestID, input.Admission.ContinuationPrompt = request.RequestID, request.ContinuationPrompt
			moves.worktrees = moveTestWorktrees{capture: fixtureMoveCapture}
			admitted, err := moves.Admit(ctx, input)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MovePending, admitted.Phase)
			assertMoveRequestStatus(t, moves, request.RequestID, "confirmed", "")
			info, err := h.manager.Status(ctx, source.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, admitted.MoveID, info.ComputerMoveRequest.MoveID)
			closed, ok := errors.AsType[*ErrMoveRequestClosed](moves.Dismiss(ctx, source.ID, request.RequestID))
			requireMoveEqual(t, true, ok)
			requireMoveEqual(t, "confirmed", closed.Status)
			release()
			decision := MoveDecisionInput{Decision: tc.decision, ErrorCode: tc.code}
			if tc.decision == "commit" {
				requireMoveOK(t, moves.Recover(ctx))
				export := completedMoveSource(t, moves, store.MoveExporting)
				manifest, err := moves.Export(ctx, export.MoveID, "", 1, false)
				requireMoveOK(t, err)
				requireMoveEqual(t, request.ContinuationPrompt, manifest.ContinuationPrompt)
				decision.PreparedReceipt = MovePreparedReceipt{
					MoveID:           export.MoveID,
					ComputerID:       export.TargetComputerID,
					SessionID:        "sess-target",
					Attempt:          export.Attempt,
					ManifestDigest:   export.PayloadDigest,
					SourceSigningKID: export.SourceSigningKID,
					ProfileID:        manifest.Target.ProfileID,
					PolicyDigest:     manifest.PolicyDigest,
				}
			}
			_, err = moves.Decide(ctx, input.MoveID, decision)
			requireMoveOK(t, err)
			assertMoveRequestStatus(t, moves, request.RequestID, tc.status, tc.requestError)
			info, err = h.manager.Status(ctx, source.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, (*store.SessionMoveRequest)(nil), info.ComputerMoveRequest)
			requireMoveEqual(t, tc.decision == "commit", info.ArchivedAt != nil)
		})
	}
}

func assertMoveRequestStatus(t *testing.T, moves *MoveService, id, wantStatus, wantError string) {
	t.Helper()
	row, found, err := moves.journal.(*globaldb.GlobalDB).SessionMoveRequest(t.Context(), id)
	requireMoveOK(t, err)
	requireMoveEqual(t, true, found)
	requireMoveEqual(t, wantStatus, row.Status)
	requireMoveEqual(t, wantError, row.ErrorCode)
	requireMoveEqual(t, wantStatus == "confirmed", row.ResolvedAt.IsZero())
}
