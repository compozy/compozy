package globaldb

import (
	"context"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// The occurrence, generation claim and nudge share one transaction.
func settleFollowUps(ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest) ([]followups.Item, error) {
	cutoff := req.Now.AddDate(0, 0, -90)
	if err := q.ExpireFollowUps(
		ctx,
		sqlcgen.ExpireFollowUpsParams{InstanceID: req.InstanceID, ClosedAt: followTime(&cutoff)},
	); err != nil {
		return nil, err
	}
	if len(req.FollowUps) == 0 {
		return nil, nil
	}
	rows, err := q.ListFollowUps(ctx, sqlcgen.ListFollowUpsParams{InstanceID: req.InstanceID})
	if err != nil {
		return nil, err
	}
	open := make([]followups.Item, 0, len(rows))
	current := make(map[string]int, len(rows))
	for index := range rows {
		row := &rows[index]
		current[row.ID] = index
		open = append(open, followItem(row))
	}
	var changed []followups.Item
	for index := range req.FollowUps {
		check := req.FollowUps[index]
		before := check.Item
		if before.InstanceID != req.InstanceID || !before.Due(req.Now) {
			continue
		}
		index, ok := current[before.ID]
		if !ok {
			continue
		}
		if before.AnswerChanged(open[index]) {
			continue
		}
		// Read the ambiguity cutoff from the write transaction.
		// Keep the original group intact until all messages of this check have been considered.
		check.Item.NameRequiredUntil = open[index].NameRequiredUntil
		saved, notify, err := settleFollowUp(ctx, q, req, &check, open)
		if err != nil {
			return nil, err
		}
		if notify {
			changed = append(changed, saved)
		}
	}
	return changed, nil
}

func settleFollowUp(
	ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest,
	check *followups.Check, open []followups.Item,
) (followups.Item, bool, error) {
	before := check.Item
	after, nudge := check.Settle(req.Now, open)
	saved, err := changeFollowUp(ctx, q, before, after, req.Now)
	if errors.Is(err, followups.ErrConflict) {
		return followups.Item{}, false, nil
	}
	if err != nil {
		return followups.Item{}, false, err
	}
	if nudge {
		if err := recordFollowUpNudge(ctx, q, req, saved); err != nil {
			return followups.Item{}, false, err
		}
	}
	notify := nudge || before.State != saved.State || before.LastCheckError != saved.LastCheckError ||
		before.AnswerChanged(saved)
	return saved, notify, nil
}

func recordFollowUpNudge(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	item followups.Item,
) error {
	fact := "This follow-up is due. The source has no matching message."
	if !item.Bound() || item.LastCheckError != "" {
		fact = "This follow-up is due. No connected source can verify completion."
	}
	if item.Expects == followups.Approval && item.AnswerMessageID != "" {
		fact = "A message arrived, but it does not confirm the approval."
	}
	proposal := heartbeat.TriageProposal{
		Kind:  "source/follow_ups",
		Title: item.Title,
		Fact:  fact,
		Body:  fact + " Mark it done or snooze it.",
		ItemKeys: []string{
			item.Key(),
		},
		NextStep:   "act",
		ActionText: "Prepare a draft for review. Do not send it.",
		Confidence: "high",
	}
	payload, err := json.Marshal(instanceProposalPayload{Proposals: []heartbeat.TriageProposal{proposal}})
	if err != nil {
		return err
	}
	report := &agentinstance.ReportInput{Kind: agentinstance.ReportKindProposal, Payload: payload}
	if req.Result == instanceWakeQuietResult && req.Report == nil {
		req.Result, req.Reason, req.Report = instanceWakeReportedResult, instanceWakeReportedResult, report
		return nil
	}
	extra := *req
	extra.OccurrenceID += ":" + item.Key()
	extra.Report = report
	return insertInstanceWakeReport(ctx, q, &extra)
}
