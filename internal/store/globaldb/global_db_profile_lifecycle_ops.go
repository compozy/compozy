package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type ProfileLifecycleStep struct {
	Seq     int64
	Action  string
	PathOld string
	PathNew string
	Status  string
}

// PendingProfileLifecycleOp returns the id of the unfinished lifecycle operation that reserves
// one profile. The oldest reservation wins, matching the availability check that guards the
// profile. It answers an empty id when the profile has no unfinished operation.
//
// The query lives in this package because it owns the profile_lifecycle_ops table; the profile
// domain reads it through this mapping instead of carrying its own SQL.
func (g *GlobalDB) PendingProfileLifecycleOp(ctx context.Context, profileID string) (string, error) {
	if g == nil {
		return "", errors.New("store: global database is required")
	}
	trimmed := strings.TrimSpace(profileID)
	if trimmed == "" {
		return "", errors.New("store: profile id is required")
	}
	opID, err := sqlcgen.New(g.readDB).GetPendingProfileLifecycleOp(ctx, trimmed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read pending lifecycle operation for profile %q: %w", trimmed, err)
	}
	return opID, nil
}

// ProfileLifecycleOperationSteps reads the journal through the owning store mapping.
func (g *GlobalDB) ProfileLifecycleOperationSteps(
	ctx context.Context,
	opID string,
) ([]ProfileLifecycleStep, error) {
	if g == nil {
		return nil, errors.New("store: global database is required")
	}
	trimmed := strings.TrimSpace(opID)
	if trimmed == "" {
		return nil, errors.New("store: profile lifecycle operation id is required")
	}
	rows, err := sqlcgen.New(g.readDB).ListProfileLifecycleOperationSteps(ctx, trimmed)
	if err != nil {
		return nil, fmt.Errorf("store: list profile lifecycle operation steps %q: %w", trimmed, err)
	}
	steps := make([]ProfileLifecycleStep, 0, len(rows))
	for _, row := range rows {
		step := ProfileLifecycleStep{
			Seq:    row.Seq,
			Action: row.Action,
			Status: row.Status,
		}
		if row.PathOld.Valid {
			step.PathOld = row.PathOld.String
		}
		if row.PathNew.Valid {
			step.PathNew = row.PathNew.String
		}
		steps = append(steps, step)
	}
	return steps, nil
}
