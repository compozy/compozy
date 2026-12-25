package globaldb

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// casePreview keeps in memory the aliases that earlier items of a poll would write.
type casePreview struct {
	stored caseAliasLookup
	added  map[sqlcgen.GetCaseAliasParams]string
}

func (p *casePreview) lookup(ctx context.Context, alias sqlcgen.GetCaseAliasParams) (string, error) {
	if id, ok := p.added[alias]; ok {
		return id, nil
	}
	return p.stored(ctx, alias)
}

// add records the aliases of one item.
func (p *casePreview) add(s *caseSighting) {
	p.added[s.alias] = s.caseID
	if s.attachesExplicit() {
		explicit := s.alias
		explicit.KeyKind, explicit.Key = caseExplicitKeyKind, s.item.CaseKey
		p.added[explicit] = s.caseID
	}
}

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
	// A case that does not exist yet has a stand-in id, so the later items of the same case find it.
	opened := map[string]int{}
	for index := range sources {
		poll := &sources[index]
		if !poll.Polled || poll.Err != nil {
			continue
		}
		origin := caseSourceOrigin(&instance, poll)
		preview := casePreview{stored: r.readQueries.GetCaseAlias, added: map[sqlcgen.GetCaseAliasParams]string{}}
		for i := range poll.Result.Items {
			item := &poll.Result.Items[i]
			resolved := item.Status == caseStatusResolved
			s := caseSighting{origin: origin, item: cases.SignalSighting{
				Key: item.Key, CaseKey: item.CaseKey, Resolved: resolved,
			}}
			known, err := s.resolve(ctx, preview.lookup)
			if err != nil {
				return nil, fmt.Errorf("resolve case of source item: %w", err)
			}
			if known {
				if s.caseID == "" {
					s.caseID = fmt.Sprintf("new:%d", len(opened)+1)
					opened[s.caseID] = len(opened) + 1
				}
				preview.add(&s)
			}
			if resolved {
				continue
			}
			row := heartbeat.SourceCase{
				SourceID: poll.Ref.ID,
				ItemKey:  item.Key,
				CaseKey:  item.CaseKey,
				CaseID:   s.caseID,
			}
			if number := opened[s.caseID]; number > 0 {
				row.CaseID, row.NewCase = "", number
			}
			result = append(result, row)
		}
	}
	return result, nil
}
