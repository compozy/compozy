package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type noticePolicy struct {
	limit    func() int
	location func(context.Context, string) (*time.Location, error)
}

func (g *SessionRepo) SetNoticePolicy(
	limit func() int,
	location func(context.Context, string) (*time.Location, error),
) {
	g.noticePolicy.Store(&noticePolicy{limit: limit, location: location})
}

func (g *SessionRepo) noticeLimit() int {
	if policy := g.noticePolicy.Load(); policy != nil && policy.limit != nil {
		return policy.limit()
	}
	return config.DefaultAlwaysOnConfig().NoticesPerDay
}

func (g *SessionRepo) noticeLocation(ctx context.Context, id string) (*time.Location, error) {
	if policy := g.noticePolicy.Load(); policy != nil && policy.location != nil {
		return policy.location(ctx, id)
	}
	return time.Local, nil
}

// CurrentDay uses the same agent preferences as the scheduled check and notice limit.
func (r *InstanceRepo) CurrentDay(ctx context.Context, id string) (string, error) {
	zone, err := r.sessions.noticeLocation(ctx, id)
	if err != nil {
		return "", err
	}
	return r.now().In(zone).Format(time.DateOnly), nil
}

func (r *InstanceRepo) NoticeUsage(ctx context.Context, id string) (int, int, error) {
	day, err := r.CurrentDay(ctx, id)
	if err != nil {
		return 0, 0, err
	}
	n, err := r.readQueries.CountAgentNotices(ctx, sqlcgen.CountAgentNoticesParams{
		InstanceID: id, Day: day,
	})
	return int(n), r.sessions.noticeLimit(), err
}

func (r *InstanceRepo) IgnoreAfter(ctx context.Context, id string) (time.Time, error) {
	at, err := r.readQueries.GetInstanceIgnoreAfter(ctx, id)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMicro(at).UTC(), nil
}

func (r *InstanceRepo) Notice(ctx context.Context, id, noticeID string) (agentinstance.Notice, error) {
	row, err := r.readQueries.GetAgentNotice(ctx, sqlcgen.GetAgentNoticeParams{InstanceID: id, NoticeID: noticeID})
	if err != nil {
		return agentinstance.Notice{}, err
	}
	return agentinstance.Notice{ID: row.NoticeID, InstanceID: row.InstanceID, Producer: row.Producer, Day: row.Day,
		Decision: row.Decision, Counted: row.Counted != 0, At: time.UnixMicro(row.At).UTC()}, nil
}

const noticeProducerReport = "report"

type noticeRequest struct {
	id, instance, day, zone, producer string
	at                                time.Time
	limit                             int
	requested, exempt, held, card     bool
	title, body, session              string
	urgent, requestOnly               bool
}

// ReserveNotice runs inside the producer's immediate transaction. The same writer owns the daily count and insert.
func ReserveNotice(ctx context.Context, q *sqlcgen.Queries, n *noticeRequest) (string, error) {
	prior, err := q.GetNoticeReservation(ctx, n.id)
	if err == nil {
		if prior.InstanceID != n.instance || prior.Producer != n.producer {
			return "", agentinstance.ErrScopeMismatch
		}
		return prior.Decision, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if n.day == "" {
		n.day, n.zone = n.at.In(time.Local).Format(time.DateOnly), time.Local.String()
	}
	decision := agentinstance.NoticeNone
	counted := false
	switch {
	case n.exempt:
		decision = agentinstance.NoticeSent
	case n.held:
		decision = agentinstance.NoticeHeldKind
	case n.requested:
		count, err := q.CountAgentNotices(ctx, sqlcgen.CountAgentNoticesParams{InstanceID: n.instance, Day: n.day})
		if err != nil {
			return "", err
		}
		if n.limit > 0 && count >= int64(n.limit) {
			decision = agentinstance.NoticeHeldDaily
			if !n.card {
				if err := addQuietNotice(ctx, q, n); err != nil {
					return "", err
				}
			}
		} else {
			decision, counted = agentinstance.NoticeSent, true
		}
	}
	err = q.InsertAgentNotice(ctx, sqlcgen.InsertAgentNoticeParams{
		NoticeID: n.id, InstanceID: n.instance, Producer: n.producer, Day: n.day,
		Decision: decision, Counted: int64(boolToInt(counted)), At: n.at.UnixMicro(),
	})
	if err == nil && decision == agentinstance.NoticeSent && !n.requestOnly {
		err = enqueueNoticePush(ctx, q, n)
	}
	return decision, err
}

// ReserveDirectNotice resolves the owning lineage before access to the daily counter.
// The session manager supplies only sanitized text and the daemon's notification ID.
func (g *SessionRepo) ReserveDirectNotice(
	ctx context.Context,
	notice notifications.OperatorNotice,
) (string, string, error) {
	target, err := g.readQueries.GetTokenUsageReceiptSessionOwner(ctx, notice.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	id := target.InstanceID
	if err != nil || id == "" {
		return "", "", err
	}
	loc, err := g.noticeLocation(ctx, id)
	if err != nil {
		return "", "", err
	}
	decision, err := executeWriteQueryResult(ctx, g.repoBase, "reserve direct notice",
		func(ctx context.Context, q *sqlcgen.Queries) (string, error) {
			owner, err := q.GetTokenUsageReceiptSessionOwner(ctx, notice.SessionID)
			if err != nil {
				return "", err
			}
			if owner.InstanceID != id || owner.ProfileID != target.ProfileID {
				return "", agentinstance.ErrNotFound
			}
			return ReserveNotice(ctx, q, &noticeRequest{id: notice.NotificationID, instance: id, producer: "direct",
				session: notice.SessionID,
				at:      notice.At, day: notice.At.In(loc).Format(time.DateOnly), zone: loc.String(),
				requested: true, limit: g.noticeLimit(), title: notice.Title, body: notice.Body})
		})
	return id, decision, err
}

func reserveInteractionNotice(ctx context.Context, q *sqlcgen.Queries, sessionID, key string, at time.Time) error {
	owner, err := q.GetTokenUsageReceiptSessionOwner(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	id := owner.InstanceID
	if err != nil || id == "" {
		return err
	}
	_, err = ReserveNotice(ctx, q, &noticeRequest{id: key, instance: id, producer: "direct",
		at: at, exempt: true, requestOnly: true})
	return err
}

func insertReportWithNotice(ctx context.Context, q *sqlcgen.Queries, row sqlcgen.InsertAgentInstanceReportParams,
	n *noticeRequest) error {
	inserted, err := q.InsertAgentInstanceReport(ctx, row)
	if err != nil || inserted == 0 {
		return err
	}
	at, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return err
	}
	n.id, n.instance, n.producer, n.at = "report:"+row.ID, row.InstanceID, noticeProducerReport, at
	return reserveReport(ctx, q, n, row.Kind, row.SourceKey, []byte(row.Payload))
}

func reserveReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	n *noticeRequest,
	kind, source string,
	payload []byte,
) error {
	switch kind {
	case instanceReportKindFailure, "rotation_failed":
		n.exempt = true
		var failure struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(payload, &failure); err != nil {
			return err
		}
		n.urgent = heartbeat.UrgentNotice(failure.Reason, nil)
	case agentinstance.ReportKindProposal:
		n.requested = false
		if strings.HasPrefix(source, "skill_review:") {
			n.exempt = true
		} else if err := proposalNotice(ctx, q, n, payload); err != nil {
			return err
		}
	case instanceReportKindActivity:
		if n.requested {
			var data struct {
				Title   string                      `json:"title"`
				Detail  string                      `json:"detail"`
				Summary *agentinstance.CheckSummary `json:"summary"`
			}
			if err := json.Unmarshal(payload, &data); err != nil {
				return err
			}
			n.title, n.body = data.Title, data.Detail
			if n.title == "" {
				n.title, n.body = data.Detail, ""
			}
			if data.Summary != nil {
				n.title, n.body = data.Summary.Title, data.Summary.Body
				n.urgent = heartbeat.UrgentNotice("", data.Summary.ItemKeys)
				n.exempt = n.urgent
			}
		}
	}
	_, err := ReserveNotice(ctx, q, n)
	return err
}

func proposalNotice(ctx context.Context, q *sqlcgen.Queries, n *noticeRequest, payload []byte) error {
	var data struct {
		Proposals []struct {
			Kind     string   `json:"kind"`
			Title    string   `json:"title"`
			Body     string   `json:"body"`
			ItemKeys []string `json:"item_keys"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(payload, &data); err != nil {
		return err
	}
	kinds, err := proposalKinds(ctx, q, n.instance, n.at)
	if err != nil {
		return err
	}
	waits := make(map[string]agentinstance.ProposalKind)
	for _, k := range kinds {
		if k.Holds(n.at) {
			waits[k.Kind] = k
		}
	}
	for _, p := range data.Proposals {
		if agentinstance.ExemptProposal(p.ItemKeys) {
			n.exempt = true
			if !n.urgent {
				n.title, n.body = p.Title, p.Body
			}
			n.urgent = n.urgent || heartbeat.UrgentNotice("", p.ItemKeys)
			continue
		}
		if p.Kind == "" {
			p.Kind = agentinstance.ProposalSourceKind(p.ItemKeys)
		}
		if k, held := waits[p.Kind]; held {
			// Keep the catalog projection current on writes. A proposal read never writes a hold.
			if err := savePace(ctx, q, n.instance, k, n.at); err != nil {
				return err
			}
			continue
		}
		if !n.requested && !n.exempt {
			n.title, n.body = p.Title, p.Body
		}
		n.requested = true
	}
	n.held = !n.requested && len(data.Proposals) > 0
	return nil
}

func addQuietNotice(ctx context.Context, q *sqlcgen.Queries, n *noticeRequest) error {
	row, err := q.GetDayCard(ctx, sqlcgen.GetDayCardParams{InstanceID: n.instance, Day: n.day})
	card := agentinstance.DayCard{InstanceID: n.instance, Day: n.day, TimeZone: n.zone}
	if err == nil {
		card, err = dayCardFromRow(row)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	section := agentinstance.DayCardSection{JobID: "_notices"}
	for _, s := range card.Sections {
		if s.JobID == section.JobID {
			section = s
			break
		}
	}
	title := []rune(n.title)
	section.Title = string(title[:min(len(title), 200)])
	body := []rune(n.body)
	section.Body = string(body[:min(len(body), 240)])
	item := agentinstance.DayCardItem{Key: n.id, Title: section.Title, State: "info"}
	section.Items = append([]agentinstance.DayCardItem{item}, section.Items[:min(19, len(section.Items))]...)
	merged, _, err := heartbeat.MergeDayCard(card, section, nil, n.at.UTC())
	if err != nil {
		return err
	}
	merged.Revision = card.Revision
	return saveDayCard(ctx, q, &merged, nil)
}
