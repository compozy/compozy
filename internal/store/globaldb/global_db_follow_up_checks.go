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
	for _, row := range rows {
		open = append(open, followItem(row))
	}
	var changed []followups.Item
	for _, check := range req.FollowUps {
		before := check.Item
		if before.InstanceID != req.InstanceID || !before.Due(req.Now) {
			continue
		}
		after, nudge := check.Settle(req.Now, open)
		saved, err := changeFollowUp(ctx, q, before, after)
		if errors.Is(err, followups.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if nudge {
			if err := recordFollowUpNudge(ctx, q, req, saved); err != nil {
				return nil, err
			}
		}
		if nudge || before.State != saved.State || before.LastCheckError != saved.LastCheckError {
			changed = append(changed, saved)
		}
	}
	return changed, nil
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
