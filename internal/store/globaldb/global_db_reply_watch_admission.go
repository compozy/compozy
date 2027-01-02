package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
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
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(admission.Origin, &origin); err != nil {
		return err
	}
	if !origin.NotifyOnComplete {
		return nil
	}
	w := store.ReplyWatchRegistration{
		WorkspaceID: origin.WorkspaceID, SenderSessionID: origin.SessionID,
		TargetWorkspaceID: admission.WorkspaceID, TargetSessionID: admission.SessionID,
		MessageID: admission.MessageID, AdmissionID: admission.ID, Hop: origin.Hop, CreatedAt: admission.CreatedAt,
	}
	if isRemoteSenderKey(admission.OriginSenderKey) {
		w.SenderKey, w.RequestID = admission.OriginSenderKey, admission.ReplyRequestID
		return RegisterRemoteReplyWatchTx(ctx, exec, w)
	}
	_, err := insertReplyWatchTx(ctx, exec, w)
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

func replyWatchFromSQL(row *sqlcgen.SessionPromptReplyWatch) (store.ReplyWatch, error) {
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

func isRemoteSenderKey(key string) bool {
	return strings.HasPrefix(key, "cmp:") || strings.HasPrefix(key, "dev:")
}

func prepareReplyWatchRegistration(w *store.ReplyWatchRegistration) error {
	if w.Role == "" {
		w.Role = store.ReplyWatchRoleLocal
	}
	if w.Role == store.ReplyWatchRoleLocal {
		w.SenderKey = w.SenderSessionID
	} else if w.Role != store.ReplyWatchRoleRemote || w.SenderKey == "" || w.RequestID == "" {
		return errors.New("store: a remote reply watch requires a sender key and a request ID")
	}
	// An empty sender or target workspace is the User scope (USW BR-1); the sessions identify it.
	if w.SenderSessionID == "" || w.TargetSessionID == "" ||
		w.MessageID == "" ||
		w.AdmissionID == "" ||
		w.Hop < 1 ||
		w.Hop > acp.MaxSessionMessageHops {
		return errors.New(
			"store: reply watch requires sender, target, admission, message, and a valid hop",
		)
	}
	return nil
}

// RegisterRemoteReplyWatchTx copies the target identity before the admission commits.
func RegisterRemoteReplyWatchTx(ctx context.Context, tx store.DBTX, w store.ReplyWatchRegistration) error {
	target, err := sqlcgen.New(tx).RemoteReplySource(ctx, w.TargetSessionID)
	if err != nil {
		return err
	}
	w.Role = store.ReplyWatchRoleRemote
	w.FromWorkspaceID, w.FromProfileID = target.WorkspaceID, target.ProfileID
	w.FromTitle, w.FromAgentName = target.Name.String, target.AgentName
	_, err = insertReplyWatchTx(ctx, tx, w)
	return err
}

func localReplyWatches(rows []sqlcgen.SessionPromptReplyWatch) []sqlcgen.SessionPromptReplyWatch {
	return slices.DeleteFunc(rows, func(w sqlcgen.SessionPromptReplyWatch) bool {
		return w.Role == store.ReplyWatchRoleRemote
	})
}

// The original admission is the display snapshot. Never publish the internal sender key.
func remoteReplyMarker(ctx context.Context, q *sqlcgen.Queries, id string, marker *store.SessionReplySent) error {
	w, err := q.GetReplyWatch(ctx, id)
	if err != nil || w.Role != store.ReplyWatchRoleRemote {
		return err
	}
	admission, err := q.ReplyWatchAdmission(ctx, w.AdmissionID)
	if err != nil {
		return err
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal([]byte(admission.OriginJson.String), &origin); err != nil {
		return err
	}
	marker.SenderComputerID = origin.ComputerID
	marker.SenderComputerName = diagnostics.Redact(origin.ComputerName)
	marker.SenderAgentName = diagnostics.Redact(origin.AgentName)
	return nil
}

func mapReplyWatches(rows []sqlcgen.SessionPromptReplyWatch, err error) ([]store.ReplyWatch, error) {
	if err != nil {
		return nil, err
	}
	out := make([]store.ReplyWatch, 0, len(rows))
	for i := range rows {
		watch, err := replyWatchFromSQL(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, watch)
	}
	return out, nil
}
