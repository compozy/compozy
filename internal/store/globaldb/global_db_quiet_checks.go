package globaldb

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ agentinstance.QuietCheckInReader = (*InstanceRepo)(nil)

// enrichCheckInSources adds the classification and the source outcomes of a page, with one query for each.
func (r *InstanceRepo) enrichCheckInSources(ctx context.Context, id string, checks []agentinstance.CheckIn) error {
	if len(checks) == 0 {
		return nil
	}
	ids, outcomeIDs := make([]string, len(checks)), make([]string, len(checks))
	for index := range checks {
		ids[index] = checks[index].ID
		outcomeIDs[index] = cmp.Or(checks[index].OccurrenceID, checks[index].ID)
	}
	classified, err := r.checkInClassifications(ctx, id, ids)
	if err != nil {
		return err
	}
	outcomes, err := r.checkInOutcomes(ctx, id, outcomeIDs)
	if err != nil {
		return err
	}
	for index := range checks {
		check := &checks[index]
		classification, ok := classified[check.ID]
		if !ok {
			return sql.ErrNoRows
		}
		check.CalledModel = classification.CalledModel != 0
		check.QuietReason, check.Evidence = classification.QuietReason, classification.Evidence
		// Two rows can name one occurrence, so each gets its own list.
		check.Sources = append([]agentinstance.CheckInSource{}, outcomes[outcomeIDs[index]]...)
	}
	return nil
}

func (r *InstanceRepo) checkInClassifications(
	ctx context.Context,
	id string,
	ids []string,
) (map[string]sqlcgen.ListCheckInClassificationsRow, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := r.readQueries.ListCheckInClassifications(
		ctx,
		sqlcgen.ListCheckInClassificationsParams{InstanceID: id, Ids: string(encoded)},
	)
	if err != nil {
		return nil, err
	}
	classified := make(map[string]sqlcgen.ListCheckInClassificationsRow, len(rows))
	for _, row := range rows {
		classified[row.ID] = row
	}
	return classified, nil
}

func (r *InstanceRepo) checkInOutcomes(
	ctx context.Context,
	id string,
	checkIDs []string,
) (map[string][]agentinstance.CheckInSource, error) {
	encoded, err := json.Marshal(checkIDs)
	if err != nil {
		return nil, err
	}
	rows, err := r.readQueries.ListHeartbeatSourceOutcomesOfChecks(
		ctx,
		sqlcgen.ListHeartbeatSourceOutcomesOfChecksParams{InstanceID: id, CheckIds: string(encoded)},
	)
	if err != nil {
		return nil, err
	}
	outcomes := map[string][]agentinstance.CheckInSource{}
	for index := range rows {
		row := &rows[index]
		item := agentinstance.CheckInSource{SourceID: row.SourceID, Polled: row.Polled != 0, Result: row.Result,
			Items: row.Items, ItemsMissing: row.ItemsMissing, LastSuccessAt: row.LastSuccessAt}
		if row.ErrorCode != "" {
			item.Error = source.Failure(row.ErrorCode, row.ErrorDetail)
		}
		outcomes[row.CheckID] = append(outcomes[row.CheckID], item)
	}
	return outcomes, nil
}

func (r *InstanceRepo) QuietCheckIns(
	ctx context.Context,
	id string,
	filter agentinstance.CheckInFilter,
) (agentinstance.QuietCheckSummary, error) {
	result := agentinstance.QuietCheckSummary{
		Groups:         []agentinstance.QuietCheckGroup{},
		SourceFailures: []agentinstance.QuietSourceFailure{},
	}
	if err := filter.Normalize(); err != nil {
		return result, err
	}
	var err error
	result.HistoryFrom, err = r.readQueries.ReadQuietHistoryFrom(ctx, id)
	if err != nil {
		return result, err
	}
	groups, err := r.readQueries.ListQuietCheckInGroups(
		ctx,
		sqlcgen.ListQuietCheckInGroupsParams{
			InstanceID: id,
			Since:      filter.Since,
			Until:      filter.Until,
		},
	)
	if err != nil {
		return result, err
	}
	for _, row := range groups {
		result.RecordedTotal += row.Count
		if row.Evidence == goalContextStateUnknown {
			result.UnknownTotal += row.Count
		}
		if row.CalledModel != 0 {
			result.CalledModelTotal += row.Count
			continue
		}
		if filter.QuietReason != "" && row.Reason != filter.QuietReason {
			continue
		}
		group := agentinstance.QuietCheckGroup{
			ID:              quietGroupID(id, row.Reason, row.RawReason, row.Evidence),
			AgentInstanceID: id,
			Reason:          row.Reason,
			RawReason:       row.RawReason,
			Evidence:        row.Evidence,
			Count:           row.Count,
			FirstAt:         row.FirstAt,
			LastAt:          row.LastAt,
		}
		group.Sources, err = r.quietGroupSources(ctx, id, filter, group)
		if err != nil {
			return result, err
		}
		result.Groups = append(result.Groups, group)
	}
	result.SourceFailures, err = r.quietSourceFailures(ctx, id, filter)
	return result, err
}

// quietGroupID is hexadecimal because the redactor hides long mixed-case tokens from tool output.
func quietGroupID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "grp_" + hex.EncodeToString(sum[:12])
}

func (r *InstanceRepo) quietSourceFailures(
	ctx context.Context,
	id string,
	filter agentinstance.CheckInFilter,
) ([]agentinstance.QuietSourceFailure, error) {
	result := []agentinstance.QuietSourceFailure{}
	failures, err := r.readQueries.ListQuietCheckInSources(
		ctx,
		sqlcgen.ListQuietCheckInSourcesParams{InstanceID: id, Since: filter.Since, Until: filter.Until, FailedOnly: 1},
	)
	if err != nil {
		return result, err
	}
	period := agentinstance.CheckInFilter{Since: filter.Since, Until: filter.Until}
	for _, row := range failures {
		failure := agentinstance.QuietSourceFailure{
			AgentInstanceID:  id,
			SourceID:         row.SourceID,
			Count:            row.Count,
			CalledModelCount: row.CalledModelCount,
			FirstAt:          row.FirstAt,
			LastAt:           row.LastAt,
			LastSuccessAt:    row.LastSuccessAt,
		}
		failure.Error, err = r.quietSourceError(ctx, id, row.SourceID, period)
		if err != nil {
			return result, err
		}
		result = append(result, failure)
	}
	return result, nil
}

func (r *InstanceRepo) quietGroupSources(
	ctx context.Context,
	id string,
	filter agentinstance.CheckInFilter,
	group agentinstance.QuietCheckGroup,
) ([]agentinstance.QuietCheckSource, error) {
	rows, err := r.readQueries.ListQuietCheckInSources(ctx, sqlcgen.ListQuietCheckInSourcesParams{
		InstanceID: id,
		Since:      filter.Since,
		Until:      filter.Until,
		Reason:     group.Reason,
		RawReason:  group.RawReason,
		Evidence:   group.Evidence,
	})
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.QuietCheckSource, 0, len(rows))
	filter.QuietReason, filter.RawReason, filter.Evidence = group.Reason, group.RawReason, group.Evidence
	for _, row := range rows {
		item := agentinstance.QuietCheckSource{
			SourceID:      row.SourceID,
			Items:         row.Items,
			LastSuccessAt: row.LastSuccessAt,
		}
		item.Error, err = r.quietSourceError(ctx, id, row.SourceID, filter)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, nil
}

func (r *InstanceRepo) quietSourceError(
	ctx context.Context,
	id, sourceID string,
	filter agentinstance.CheckInFilter,
) (*source.Error, error) {
	row, err := r.readQueries.ReadLatestQuietSourceError(ctx, sqlcgen.ReadLatestQuietSourceErrorParams{
		InstanceID: id, SourceID: sourceID, Since: filter.Since, Until: filter.Until,
		Reason: filter.QuietReason, RawReason: filter.RawReason, Evidence: filter.Evidence,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return source.Failure(row.ErrorCode, row.ErrorDetail), nil
}
