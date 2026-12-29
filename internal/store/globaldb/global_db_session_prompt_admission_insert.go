package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func insertPromptAdmissionClaim(
	ctx context.Context,
	queries *sqlcgen.Queries,
	req *store.SessionPromptAdmissionRequest,
) error {
	// Check inside the write transaction, after any wait for the writer lock.
	if !req.RemoteVerifiedAt.IsZero() && time.Since(req.RemoteVerifiedAt) > 2*time.Minute {
		return fmt.Errorf("%w: remote prompt verification expired", context.DeadlineExceeded)
	}
	nowRaw := store.FormatTimestamp(req.Now)
	skillInvocations := append([]commandpkg.Invocation{}, req.SkillInvocations...)
	skillInvocationsJSON, err := json.Marshal(skillInvocations)
	if err != nil {
		return fmt.Errorf(
			"store: encode session prompt admission skill invocations: %w",
			err,
		)
	}
	attachmentsJSON, runtimeOptionsJSON, err := encodeSessionPromptAdmissionPayload(*req)
	if err != nil {
		return err
	}
	runtime := req.Runtime.Value()
	if err := queries.InsertSessionPromptAdmission(ctx, sqlcgen.InsertSessionPromptAdmissionParams{
		ID:                   req.ID,
		WorkspaceID:          req.WorkspaceID,
		SessionID:            req.SessionID,
		MessageID:            req.MessageID,
		IdempotencyKey:       req.IdempotencyKey,
		Operation:            req.Operation,
		FingerprintVersion:   req.FingerprintVersion,
		RequestFingerprint:   req.RequestFingerprint,
		State:                store.SessionPromptAdmissionReserved,
		Mode:                 req.Mode,
		AuthoredText:         req.AuthoredText,
		SkillInvocationsJson: string(skillInvocationsJSON),
		MentionsJson:         store.NormalizeMentionsJSON(req.MentionsJSON),
		BrowserAnnotationsJson: sql.NullString{
			String: req.BrowserAnnotationsJSON,
			Valid:  req.BrowserAnnotationsJSON != "",
		},
		HumanIngress:           boolToInt64(req.HumanIngress),
		AppIngress:             boolToInt64(req.AppIngress),
		OriginSenderKey:        req.OriginSenderKey,
		OriginJson:             sql.NullString{String: string(req.Origin), Valid: len(req.Origin) > 0},
		AttachmentsJson:        attachmentsJSON,
		RuntimeProvider:        runtime.Provider,
		RuntimeModel:           runtime.Model,
		RuntimeReasoningEffort: runtime.ReasoningEffort,
		RuntimeSpeed:           runtime.Speed,
		RuntimeAcpOptionsJson:  runtimeOptionsJSON,
		TurnID:                 req.TurnID,
		EventID:                req.EventID,
		CreatedAt:              nowRaw,
		UpdatedAt:              nowRaw,
	}); err != nil {
		return fmt.Errorf("store: insert session prompt admission: %w", err)
	}
	return nil
}
