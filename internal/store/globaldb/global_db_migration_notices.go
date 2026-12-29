package globaldb

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *MigrationNoticeRepo) ListMigrationNotices(ctx context.Context) ([]store.MigrationNotice, error) {
	if err := g.checkReady(ctx, "list migration notices"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListMigrationNotices(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list migration notices: %w", err)
	}
	notices := make([]store.MigrationNotice, 0, len(rows))
	for _, row := range rows {
		createdAt, err := store.ParseTimestamp(row.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse migration notice timestamp: %w", err)
		}
		notice := store.MigrationNotice{Key: row.Key, CreatedAt: createdAt}
		if row.Key == store.RetiredPreClaimHookNoticeKey {
			var retiredNotice store.RetiredPreClaimHookNotice
			if err := json.Unmarshal([]byte(row.Payload), &retiredNotice); err != nil {
				return nil, fmt.Errorf("store: decode retired pre_claim migration notice: %w", err)
			}
			notice.RetiredPreClaim = &retiredNotice
		} else if err := json.Unmarshal([]byte(row.Payload), &notice.Payload); err != nil {
			return nil, fmt.Errorf("store: decode migration notice: %w", err)
		}
		notices = append(notices, notice)
	}
	return notices, nil
}

func (g *MigrationNoticeRepo) DismissMigrationNotice(ctx context.Context, key string, now time.Time) error {
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		return sqlcgen.New(tx).DismissMigrationNotice(ctx, sqlcgen.DismissMigrationNoticeParams{
			Key: key, DismissedAt: nullableTime(new(now)),
		})
	})
}

// RecordAgentReachNotice records the first decision. Later boots cannot reopen a dismissed notice.
func (g *MigrationNoticeRepo) RecordAgentReachNotice(ctx context.Context, eligible bool, now time.Time) error {
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		return recordAgentReachNotice(ctx, sqlcgen.New(tx), eligible, now)
	})
}

func recordAgentReachNotice(ctx context.Context, queries *sqlcgen.Queries, eligible bool, now time.Time) error {
	params := sqlcgen.RecordAgentReachNoticeParams{
		Key:       store.AgentReachNoticeKey,
		CreatedAt: store.FormatTimestamp(now),
	}
	if !eligible {
		params.DismissedAt = nullableTime(new(now))
	}
	if err := queries.RecordAgentReachNotice(ctx, params); err != nil {
		return fmt.Errorf("store: record agent reach notice: %w", err)
	}
	return nil
}

func (g *MigrationNoticeRepo) RecordGatewayRemovalProfiles(ctx context.Context, count int, now time.Time) error {
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		return sqlcgen.New(tx).RecordGatewayRemovalProfiles(ctx, sqlcgen.RecordGatewayRemovalProfilesParams{
			Profiles: count, CreatedAt: store.FormatTimestamp(now),
		})
	})
}
