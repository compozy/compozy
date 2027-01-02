package globaldb

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func enqueueNoticePush(ctx context.Context, q *sqlcgen.Queries, n *noticeRequest) error {
	instance, err := q.GetAgentInstance(ctx, n.instance)
	if err != nil {
		return err
	}
	if instance.ProfileID != store.DefaultProfileID {
		return nil
	}
	sessionID := cmp.Or(n.session, instance.MainSessionID.String)
	workspaceID := instance.WorkspaceID
	if n.session != "" {
		workspaceID, err = q.GetSessionWorkspaceID(ctx, n.session)
		if err != nil {
			return err
		}
	}
	row := store.NoticePush{
		ID: n.id, Kind: n.producer, InstanceID: n.instance, ProfileID: instance.ProfileID,
		WorkspaceID: workspaceID, SessionID: sessionID, CollapseID: sessionID,
		Title: cmp.Or(n.title, instance.AgentName), Body: n.body, Urgent: n.urgent, CreatedAt: n.at,
	}
	if n.card {
		card, err := q.GetDayCard(ctx, sqlcgen.GetDayCardParams{InstanceID: n.instance, Day: n.day})
		if err != nil {
			return err
		}
		row.Kind = "card"
		row.CollapseID = "card:" + card.AnchorReportID
		row.ID = row.CollapseID + ":" + strconv.FormatInt(card.Revision, 10)
		if err := q.SupersedeCardPush(ctx, sqlcgen.SupersedeCardPushParams{
			InstanceID: n.instance, CollapseID: row.CollapseID, NoticeID: row.ID, UpdatedAt: n.at.UnixMicro(),
		}); err != nil {
			return err
		}
	}
	return insertNoticePush(ctx, q, &row)
}

func insertNoticePush(ctx context.Context, q *sqlcgen.Queries, row *store.NoticePush) error {
	recipients, err := json.Marshal(row.Recipients)
	if err != nil {
		return err
	}
	return q.InsertNoticePush(ctx, sqlcgen.InsertNoticePushParams{
		NoticeID: row.ID, CollapseID: row.CollapseID, InstanceID: row.InstanceID, ProfileID: row.ProfileID,
		WorkspaceID: row.WorkspaceID, SessionID: row.SessionID, Kind: row.Kind, Title: row.Title, Body: row.Body,
		Urgent: int64(boolToInt(row.Urgent)), RecipientsJson: string(recipients), CreatedAt: row.CreatedAt.UnixMicro(),
		UpdatedAt: row.CreatedAt.UnixMicro(),
	})
}

func (g *SessionRepo) MarkNoticeSeen(ctx context.Context, sessionID, noticeID string) error {
	return g.executeWriteQuery(ctx, "mark notice seen", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := markDayCardSeen(ctx, q, sessionID, noticeID); err != nil {
			return err
		}
		return q.MarkNoticeSeen(
			ctx,
			sqlcgen.MarkNoticeSeenParams{SessionID: sessionID, NoticeID: noticeID, UpdatedAt: g.now().UnixMicro()},
		)
	})
}

func (g *SessionRepo) NoticeCandidates(ctx context.Context) ([]store.NoticePush, error) {
	rows, err := g.readQueries.ListNoticePushes(ctx, store.DefaultProfileID)
	if err != nil {
		return nil, err
	}
	result := make([]store.NoticePush, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		sessionID := cmp.Or(r.SessionID, r.CurrentSession)
		row := store.NoticePush{
			ID:          r.NoticeID,
			CollapseID:  cmp.Or(r.CollapseID, sessionID),
			InstanceID:  r.InstanceID,
			ProfileID:   r.ProfileID,
			WorkspaceID: r.WorkspaceID,
			SessionID:   sessionID,
			Kind:        r.Kind,
			Title:       r.Title,
			Body:        r.Body,
			Urgent:      r.Urgent != 0,
			Muted:       r.Muted != 0,
			EventID:     r.EventID,
			CreatedAt:   time.UnixMicro(r.CreatedAt),
		}
		if r.ClaimedAt != 0 {
			row.ClaimedAt = time.UnixMicro(r.ClaimedAt)
		}
		if r.Kind == store.NoticePushSummary {
			if err := json.Unmarshal([]byte(r.RecipientsJson), &row.Recipients); err != nil {
				return nil, err
			}
		}
		result = append(result, row)
	}
	return result, nil
}

var errNoticeChanged = errors.New("store: a notice changed before delivery")

// ClaimNotices rechecks each member. A receipt that arrived during a relay read invalidates the batch.
func (g *SessionRepo) ClaimNotices(
	ctx context.Context,
	rows []store.NoticePush,
	eventID string,
	at time.Time,
) (bool, error) {
	err := g.executeWriteQuery(ctx, "claim notice pushes", func(ctx context.Context, q *sqlcgen.Queries) error {
		for i := range rows {
			r := &rows[i]
			claimed := r.ClaimedAt
			if claimed.IsZero() {
				claimed = at
			}
			changed, err := q.ClaimNoticePush(ctx, sqlcgen.ClaimNoticePushParams{
				NoticeID: r.ID, SessionID: r.SessionID, EventID: eventID, PreviousID: r.EventID,
				ClaimedAt: claimed.UnixMicro(), UpdatedAt: at.UnixMicro(),
			})
			if err != nil {
				return err
			}
			if changed == 0 {
				return errNoticeChanged
			}
		}
		return nil
	})
	if errors.Is(err, errNoticeChanged) {
		return false, nil
	}
	return err == nil, err
}

// FinishNotices replaces all source rows and saves the summary in one transaction.
func (g *SessionRepo) FinishNotices(ctx context.Context, rows []store.NoticePush, reason string,
	summary *store.NoticePush, at time.Time) error {
	state := "canceled"
	if reason == "" {
		state = "sent"
	}
	return g.executeWriteQuery(ctx, "finish notice pushes", func(ctx context.Context, q *sqlcgen.Queries) error {
		for i := range rows {
			r := &rows[i]
			changed, err := q.FinishNoticePush(ctx, sqlcgen.FinishNoticePushParams{
				State: state, Reason: reason, UpdatedAt: at.UnixMicro(), NoticeID: r.ID, EventID: r.EventID,
			})
			if err != nil {
				return err
			}
			if changed == 0 && summary != nil {
				return errNoticeChanged
			}
		}
		if summary != nil {
			return insertNoticePush(ctx, q, summary)
		}
		return nil
	})
}
