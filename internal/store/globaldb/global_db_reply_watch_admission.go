package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionPromptOriginFingerprintVersion = "session-prompt/v5"

// Register only new attributed admissions, inside the admission/queue transaction.
// Replays return before this boundary; historical v4 rows never acquire a watch.
func registerAdmissionReplyWatch(
	ctx context.Context,
	exec globalSQLExecutor,
	admission store.SessionPromptAdmission,
) error {
	if admission.FingerprintVersion != sessionPromptOriginFingerprintVersion || len(admission.Origin) == 0 {
		return nil
	}
	var origin struct {
		SessionID        string `json:"session_id"`
		WorkspaceID      string `json:"workspace_id"`
		Hop              int    `json:"hop"`
		NotifyOnComplete bool   `json:"notify_on_complete"`
	}
	if err := json.Unmarshal(admission.Origin, &origin); err != nil {
		return err
	}
	if !origin.NotifyOnComplete {
		return nil
	}
	_, err := insertReplyWatchTx(ctx, exec, store.ReplyWatchRegistration{
		WorkspaceID: origin.WorkspaceID, SenderSessionID: origin.SessionID,
		TargetWorkspaceID: admission.WorkspaceID, TargetSessionID: admission.SessionID,
		MessageID: admission.MessageID, AdmissionID: admission.ID, Hop: origin.Hop, CreatedAt: admission.CreatedAt,
	})
	return err
}

func replayPromptAdmissionClaim(
	ctx context.Context,
	exec globalSQLExecutor,
	row *sqlcgen.SessionPromptAdmission,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, error) {
	admission, err := sessionPromptAdmissionFromGenerated(row)
	if err != nil {
		return store.SessionPromptAdmission{}, err
	}
	admission, err = classifyPromptAdmissionReplay(admission, req)
	if err == nil && admission.State == store.SessionPromptAdmissionReserved &&
		admission.FingerprintVersion == sessionPromptOriginFingerprintVersion {
		err = sqlcgen.New(exec).RearmFailedReplyWatch(ctx, admission.ID)
	}
	return admission, err
}

func reserveReplayPromptReports(
	ctx context.Context,
	queries *sqlcgen.Queries,
	admission *store.SessionPromptAdmission,
	req *store.SessionPromptAdmissionRequest,
) error {
	if admission.State != store.SessionPromptAdmissionReserved || !req.HumanIngress ||
		req.Operation != store.SessionPromptOperationPrompt || store.PromptControlOnly(ctx) {
		return nil
	}
	reports, err := queries.ListPromptReports(ctx, admission.ID)
	if err != nil {
		return err
	}
	if len(reports) == 0 {
		return queries.ReservePromptReports(ctx, sqlcgen.ReservePromptReportsParams{
			AdmissionID: admission.ID,
			SessionID:   sql.NullString{String: req.SessionID, Valid: true},
		})
	}
	return nil
}

func replyWatchFromSQL(row sqlcgen.SessionPromptReplyWatch) (store.ReplyWatch, error) {
	w := store.ReplyWatch{
		LastRevision:      row.LastRevision,
		RequestID:         row.RequestID,
		FromWorkspaceID:   row.FromWorkspaceID,
		FromProfileID:     row.FromProfileID,
		FromAgentName:     row.FromAgentName,
		FromTitle:         row.FromTitle,
		ID:                row.ID,
		Role:              row.Role,
		SenderKey:         row.SenderKey,
		WorkspaceID:       row.WorkspaceID,
		SenderSessionID:   row.SenderSessionID,
		TargetWorkspaceID: row.TargetWorkspaceID,
		TargetSessionID:   row.TargetSessionID,
		MessageID:         row.MessageID,
		AdmissionID:       row.AdmissionID,
		TurnID:            row.TurnID.String,
		QueueEntryID:      row.QueueEntryID.String,
		DeliveredInputID:  row.DeliveredInputID.String,
		AbandonReason:     row.AbandonReason.String,
		Hop:               int(row.Hop),
		State:             row.State,
		Outcome:           row.Outcome.String,
		ReplyText:         row.ReplyText.String,
		ReplyTruncated:    row.ReplyTruncated != 0,
		FollowUpAfter:     row.FollowUpAfter,
		InterimWait:       row.InterimWait.String,
	}
	var err error
	w.CreatedAt, err = store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return w, err
	}
	w.FiredAt, err = parseOptionalSessionInputTimestamp(row.FiredAt)
	if err != nil {
		return w, err
	}
	w.DeliveredAt, err = parseOptionalSessionInputTimestamp(row.DeliveredAt)
	return w, err
}
