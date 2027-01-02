package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func dayCardFromRow(row sqlcgen.AgentInstanceDayCard) (agentinstance.DayCard, error) {
	card := agentinstance.DayCard{InstanceID: row.InstanceID, Day: row.Day, TimeZone: row.TimeZone,
		AnchorReportID: row.AnchorReportID, Revision: row.Revision}
	var err error
	if card.CheckedAt, err = store.ParseTimestamp(row.CheckedAt); err != nil {
		return card, err
	}
	if card.UpdatedAt, err = store.ParseTimestamp(row.UpdatedAt); err != nil {
		return card, err
	}
	if err := json.Unmarshal([]byte(row.SectionsJson), &card.Sections); err != nil {
		return card, err
	}
	// Pin older items to the first known revision before the next check advances the card.
	for _, section := range card.Sections {
		for i := range section.Items {
			item := &section.Items[i]
			if item.NewRevision == 0 && !item.NewAt.IsZero() {
				item.NewRevision = card.Revision
			}
		}
	}
	return card, nil
}

func (r *InstanceRepo) ListDayCards(ctx context.Context, id string, limit int) ([]agentinstance.DayCard, error) {
	if err := r.checkReady(ctx, "list instance day cards"); err != nil {
		return nil, err
	}
	if limit < 1 || limit > agentinstance.MaxDayCardLimit {
		return nil, errors.New("the day card limit must be from 1 to 90")
	}
	rows, err := r.readQueries.ListDayCards(ctx, sqlcgen.ListDayCardsParams{InstanceID: id, PageLimit: int64(limit)})
	if err != nil {
		return nil, err
	}
	cards := make([]agentinstance.DayCard, 0, len(rows))
	for _, row := range rows {
		card, err := dayCardFromRow(row)
		if err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, nil
}

// A report receipt cancels a phone alert. Only a visible card identifies the items the operator saw.
func markDayCardSeen(ctx context.Context, q *sqlcgen.Queries, sessionID, noticeID string) error {
	key, ok := strings.CutPrefix(noticeID, "card:")
	if !ok {
		return nil
	}
	anchor, number, ok := strings.CutLast(key, ":")
	revision, err := strconv.ParseInt(number, 10, 64)
	if !ok || anchor == "" || err != nil || revision < 1 || strconv.FormatInt(revision, 10) != number {
		return nil
	}
	row, err := q.GetDayCardForReceipt(ctx, sqlcgen.GetDayCardForReceiptParams{
		SessionID: sessionID, AnchorReportID: anchor,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if revision > row.Revision {
		return nil
	}
	card, err := dayCardFromRow(row)
	if err != nil {
		return err
	}
	changed := false
	for _, section := range card.Sections {
		for i := range section.Items {
			item := &section.Items[i]
			if item.NewAt.IsZero() || item.NewRevision > revision {
				continue
			}
			item.NewAt, item.NewRevision = time.Time{}, 0
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return saveDayCard(ctx, q, &card, nil)
}

func (r *InstanceRepo) DayCardItems(ctx context.Context, id, day, job string) ([]agentinstance.DayCardItem, error) {
	row, err := r.readQueries.GetDayCard(ctx, sqlcgen.GetDayCardParams{InstanceID: id, Day: day})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	card, err := dayCardFromRow(row)
	if err != nil {
		return nil, err
	}
	for _, section := range card.Sections {
		if section.JobID == job {
			return section.Items, nil
		}
	}
	return nil, nil
}

func confirmedDayResources(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
) (map[string]bool, error) {
	if len(req.ReadEvidence) == 0 {
		return nil, nil
	}
	calls, err := checkInToolCalls(ctx, q, req.InstanceID, req.OccurrenceID)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]bool)
	for _, e := range req.ReadEvidence {
		if e.Complete && slices.ContainsFunc(calls, func(call agentinstance.CheckInToolCall) bool {
			return call.Access == "read" && call.Decision == "allowed" && call.Outcome == "ok" &&
				call.Seq == e.CallSeq && call.ToolID == e.ToolID &&
				(len(call.MatchedReadIDs) == 0 || slices.Contains(call.MatchedReadIDs, e.ReadID))
		}) {
			refs[e.ResourceRef] = true
		}
	}
	return refs, nil
}

func announcedDayKeys(ctx context.Context, q *sqlcgen.Queries, card *agentinstance.DayCard,
	section agentinstance.DayCardSection) (map[string]bool, error) {
	var keys []string
	for _, item := range section.Items {
		if item.State == "pending" {
			keys = append(keys, item.Key)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := q.AnnouncedDayCardKeys(
		ctx,
		sqlcgen.AnnouncedDayCardKeysParams{InstanceID: card.InstanceID, Day: card.Day, Digests: string(raw)},
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(rows))
	for _, key := range rows {
		seen[key] = true
	}
	return seen, nil
}

func saveDayCard(ctx context.Context, q *sqlcgen.Queries, card *agentinstance.DayCard, keys []string) error {
	sections, err := json.Marshal(card.Sections)
	if err != nil {
		return err
	}
	if err := q.SaveDayCard(
		ctx,
		sqlcgen.SaveDayCardParams{
			InstanceID:     card.InstanceID,
			Day:            card.Day,
			TimeZone:       card.TimeZone,
			AnchorReportID: card.AnchorReportID,
			Revision:       card.Revision,
			SectionsJson:   string(sections),
			CheckedAt:      store.FormatTimestamp(card.CheckedAt),
			UpdatedAt:      store.FormatTimestamp(card.UpdatedAt),
		},
	); err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return q.RememberDayCardKeys(
		ctx,
		sqlcgen.RememberDayCardKeysParams{InstanceID: card.InstanceID, Day: card.Day, Digests: string(raw)},
	)
}

func mergeBriefingReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	id string,
	payload []byte,
) (bool, bool, error) {
	if req.Schedule == nil || req.DeliveryMode != heartbeat.CheckModeReportAlways ||
		req.Result == instanceWakeCanceledResult {
		return false, false, nil
	}
	incomplete := req.ReadStatus == heartbeat.ReasonIncompleteRead || req.Reason == heartbeat.ReasonIncompleteRead
	var b heartbeat.Briefing
	if err := json.Unmarshal(payload, &b); err != nil {
		return false, false, err
	}
	if b.Summary == nil && !incomplete {
		return false, false, nil
	}
	row, err := q.GetDayCard(ctx, sqlcgen.GetDayCardParams{InstanceID: req.InstanceID, Day: req.Day})
	var card agentinstance.DayCard
	switch {
	case errors.Is(err, sql.ErrNoRows):
		card = agentinstance.DayCard{
			InstanceID:     req.InstanceID,
			Day:            req.Day,
			TimeZone:       req.TimeZone,
			AnchorReportID: id,
		}
	case err != nil:
		return false, false, err
	default:
		card, err = dayCardFromRow(row)
		if err != nil {
			return false, false, err
		}
	}
	if card.AnchorReportID == "" {
		card.AnchorReportID = id
	}
	refs, err := confirmedDayResources(ctx, q, req)
	if err != nil {
		return false, false, err
	}
	next := b.Section(&card, req.Schedule.JobID, refs, incomplete)
	announced, err := announcedDayKeys(ctx, q, &card, next)
	if err != nil {
		return false, false, err
	}
	merged, keys, err := heartbeat.MergeDayCard(card, next, announced, req.Now.UTC())
	if err != nil {
		return false, false, err
	}
	if err := saveDayCard(ctx, q, &merged, keys); err != nil {
		return false, false, err
	}
	return true, merged.Revision > card.Revision, attachDayCard(ctx, q, id, payload, &merged)
}

func attachDayCard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
	payload []byte,
	card *agentinstance.DayCard,
) error {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(payload, &fields); err != nil {
		return err
	}
	var err error
	if card.AnchorReportID == id {
		fields["day_card"], err = json.Marshal(card)
	} else {
		fields["day_card_ref"], err = json.Marshal(
			agentinstance.DayCardRef{Day: card.Day, AnchorReportID: card.AnchorReportID, Revision: card.Revision},
		)
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if len(raw) > 64<<10 && card.AnchorReportID == id {
		// The anchor already has the canonical items in its section.
		delete(fields, "items")
		raw, err = json.Marshal(fields)
		if err != nil {
			return err
		}
	}
	if len(raw) > 64<<10 {
		return heartbeat.ErrTriageOutputInvalid
	}
	return q.AttachDayCard(ctx, sqlcgen.AttachDayCardParams{ID: id, InstanceID: card.InstanceID, Payload: string(raw)})
}
