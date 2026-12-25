package globaldb

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
)

// SourceCases resolves each open item of a poll as a heartbeat would, without writing.
func (r *InstanceRepo) SourceCases(
	ctx context.Context,
	instanceID string,
	sources []heartbeat.PolledSource,
) ([]heartbeat.SourceCase, error) {
	instance, err := r.readQueries.GetAgentInstance(ctx, instanceID)
	if err != nil {
		return nil, fmt.Errorf("read instance of source cases: %w", err)
	}
	result := []heartbeat.SourceCase{}
	for index := range sources {
		poll := &sources[index]
		if !poll.Polled || poll.Err != nil {
			continue
		}
		origin := caseSourceOrigin(&instance, poll)
		for i := range poll.Result.Items {
			item := &poll.Result.Items[i]
			if item.Status == caseStatusResolved {
				continue
			}
			s := caseSighting{origin: origin, item: cases.SignalSighting{Key: item.Key, CaseKey: item.CaseKey}}
			if _, err := s.resolve(ctx, r.readQueries); err != nil {
				return nil, fmt.Errorf("resolve case of source item: %w", err)
			}
			result = append(result, heartbeat.SourceCase{
				SourceID: poll.Ref.ID, ItemKey: item.Key, CaseKey: item.CaseKey, CaseID: s.caseID,
			})
		}
	}
	return result, nil
}
