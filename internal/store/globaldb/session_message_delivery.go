package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const answerReceiptKind = "answer"

func (g *SessionRepo) recordPromptReceipt(
	ctx context.Context,
	tx globalSQLExecutor,
	row *sqlcgen.SessionPromptAdmission,
	now time.Time,
) error {
	if !row.OriginJson.Valid {
		return nil
	}
	attachments, err := decodeSessionInputAttachments(row.AttachmentsJson)
	if err != nil {
		return err
	}
	return g.recordMessageReceipt(
		ctx,
		tx,
		row.SessionID,
		row.MessageID,
		row.OriginSenderKey,
		[]byte(row.OriginJson.String),
		len(attachments) > 0,
		now,
	)
}

func (g *SessionRepo) recordQueueReceipt(
	ctx context.Context,
	tx globalSQLExecutor,
	entry *store.SessionInputQueueEntry,
	now time.Time,
) error {
	if entry.QuotaWait != nil {
		// The turn that the provider refused already recorded the delivery of this message.
		return nil
	}
	// A promoted message has human dispatch priority. Its origin still identifies the author.
	return g.recordMessageReceipt(
		ctx,
		tx,
		entry.SessionID,
		entry.OriginalMessageID(),
		entry.OriginSenderKey,
		entry.Origin,
		len(entry.Attachments) > 0,
		now,
	)
}

func (g *SessionRepo) recordMessageReceipt(
	ctx context.Context,
	tx globalSQLExecutor,
	receiver, message, key string,
	raw []byte,
	files bool,
	now time.Time,
) error {
	if len(raw) == 0 || message == "" {
		return nil
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(raw, &origin); err != nil {
		return fmt.Errorf("store: decode message origin: %w", err)
	}
	if !origin.IsSessionMessage() || origin.SessionID == "" {
		return nil
	}
	receipt := messageSender(&origin, key)
	receipt.ItemID = store.SessionMessageReceiptID("msg:" + receiver + ":" + message)
	receipt.CreatedAt = now
	receipt.ReceiverSessionID = receiver
	switch {
	case origin.InReplyTo != "":
		receipt.Kind = answerReceiptKind
	case files:
		receipt.Kind = "file"
	default:
		receipt.Kind = "message"
	}
	_, err := g.InsertSessionMessageReceiptTx(ctx, tx, receipt)
	return err
}

// computerOrigin is the stored kind of a sender or creator on another computer.
const computerOrigin = "computer"

func messageSender(origin *acp.PromptOriginMeta, key string) store.SessionMessageReceipt {
	kind := acp.PromptOriginKindSession
	switch {
	case origin.ComputerID != "":
		kind = computerOrigin
	case origin.ComputerName != "" || (key != "" && key != origin.SessionID):
		kind = "device"
	default:
		key = origin.SessionID
	}
	return store.SessionMessageReceipt{
		SenderKind:         kind,
		SenderKey:          key,
		SenderComputerID:   origin.ComputerID,
		SenderComputerName: origin.ComputerName,
		SenderSessionID:    origin.SessionID,
		SenderWorkspaceID:  origin.WorkspaceID,
		SenderProfileID:    origin.ProfileID,
		SenderTitle:        origin.TitleAtSend,
		SenderAgentName:    origin.AgentName,
	}
}

func (g *SessionRepo) recordReplyReceipt(ctx context.Context, tx globalSQLExecutor, w *store.ReplyWatch) error {
	// A local watch can wake once for an interim answer and once for the final answer.
	revision := int64(1)
	if w.DeliveredInputID != "" {
		revision++
	}
	var profile string
	title, agent := w.FromTitle, w.FromAgentName
	if target, err := readWorkspaceSessionInfo(ctx, tx, w.TargetWorkspaceID, w.TargetSessionID); err == nil {
		title, agent, profile = target.Name, target.AgentName, target.ProfileID
	} else if !errors.Is(err, store.ErrSessionNotFound) {
		return err
	}
	_, err := g.InsertSessionMessageReceiptTx(ctx, tx, store.SessionMessageReceipt{
		ItemID: store.SessionAnswerReceiptID(w.ID, revision), Kind: answerReceiptKind, CreatedAt: g.now(),
		ReceiverSessionID: w.SenderSessionID, ReceiverWorkspaceID: w.WorkspaceID,
		SenderKind: acp.PromptOriginKindSession, SenderKey: w.TargetSessionID, SenderSessionID: w.TargetSessionID,
		SenderWorkspaceID: w.TargetWorkspaceID, SenderProfileID: profile, SenderAgentName: agent, SenderTitle: title,
	})
	return err
}

type messageCommit struct {
	profile string
	receipt store.SessionMessageReceipt
}

func (g *SessionRepo) SetSessionMessageCommitSignal(signal func(string, store.SessionMessageReceipt)) {
	hub := g.outboxSignals
	hub.mu.Lock()
	defer hub.mu.Unlock()
	hub.message = signal
}

func (h *outboxSignalHub) publishMessages(commits []messageCommit) {
	if len(commits) == 0 {
		return
	}
	h.mu.RLock()
	signal := h.message
	h.mu.RUnlock()
	if signal != nil {
		for _, c := range commits {
			signal(c.profile, c.receipt)
		}
	}
}
