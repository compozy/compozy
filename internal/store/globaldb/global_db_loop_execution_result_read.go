package globaldb

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type executionResultSliceMeta struct {
	hasPayload  int
	totalBytes  int64
	jsonValid   int
	maybeSecret int
	chunk       []byte
}

// ReadLoopExecutionResult returns one bounded exact-byte base64 page from an execution result,
// slicing byte ranges directly in SQLite and redacting legacy raw claim tokens on public reads.
func (g *LoopExecutionRepo) ReadLoopExecutionResult(
	ctx context.Context,
	key execution.Key,
	offset int64,
	limit int64,
) (execution.ResultPage, error) {
	if err := g.checkReady(ctx, "read loop execution result"); err != nil {
		return execution.ResultPage{}, err
	}
	normalized, err := key.Normalize()
	if err != nil {
		return execution.ResultPage{}, err
	}
	if offset < 0 || offset == math.MaxInt64 || limit < 0 || limit > execution.MaxResultPageBytes {
		return execution.ResultPage{}, execution.ErrInvalidRange
	}
	effectiveLimit := limit
	if effectiveLimit == 0 {
		effectiveLimit = execution.DefaultResultPageBytes
	}
	wsID := normalizeExecutionWorkspaceSelector(normalized.WorkspaceID)
	inline, err := g.queryInlineExecutionResultSlice(ctx, normalized, wsID, offset, effectiveLimit)
	if err != nil {
		return execution.ResultPage{}, err
	}
	if inline.hasPayload != 0 {
		return g.finalizeExecutionResultSlice(inline, offset, limit, func() ([]byte, error) {
			return g.loadInlineExecutionResultRaw(ctx, normalized, wsID)
		})
	}
	blob, err := g.queryBlobExecutionResultSlice(ctx, normalized.RunID, normalized.ExecutionID, offset, effectiveLimit)
	if err != nil {
		return execution.ResultPage{}, err
	}
	return g.finalizeExecutionResultSlice(blob, offset, limit, func() ([]byte, error) {
		raw, blobErr := g.readQueries.GetLoopExecutionOutputBlob(ctx, sqlcgen.GetLoopExecutionOutputBlobParams{
			LoopRunID:   normalized.RunID,
			ExecutionID: sql.NullString{String: normalized.ExecutionID, Valid: true},
		})
		if errors.Is(blobErr, sql.ErrNoRows) {
			return nil, execution.ErrResultNotFound
		}
		if blobErr != nil {
			return nil, fmt.Errorf("store: read output blob for execution %q: %w", normalized.ExecutionID, blobErr)
		}
		return []byte(raw), nil
	})
}

func (g *LoopExecutionRepo) queryInlineExecutionResultSlice(
	ctx context.Context,
	key execution.Key,
	workspaceID string,
	offset int64,
	effectiveLimit int64,
) (executionResultSliceMeta, error) {
	var meta executionResultSliceMeta
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT
			CAST(e.result_json IS NOT NULL AND LENGTH(TRIM(e.result_json, char(9, 10, 13, 32))) > 0 AS INTEGER),
			COALESCE(LENGTH(CAST(e.result_json AS BLOB)), 0),
			COALESCE(json_valid(e.result_json), 0),
			CAST(
				e.result_json IS NOT NULL AND (
					instr(lower(e.result_json), 'compozy_claim_') > 0
					OR instr(lower(e.result_json), 'claim_token') > 0
					OR instr(lower(e.result_json), '\u00') > 0
				) AS INTEGER
			),
			COALESCE(SUBSTR(CAST(e.result_json AS BLOB), ?, ?), X'')
		FROM loop_executions AS e
		WHERE e.id = ?
		  AND e.loop_run_id = ?
		  AND e.workspace_id = ?
		  AND (? OR e.profile_id = ?)`,
		offset+1,
		effectiveLimit,
		key.ExecutionID,
		key.RunID,
		workspaceID,
		key.ReadScope.AllProfiles,
		key.ReadScope.ProfileID,
	).Scan(&meta.hasPayload, &meta.totalBytes, &meta.jsonValid, &meta.maybeSecret, &meta.chunk)
	if errors.Is(err, sql.ErrNoRows) {
		return executionResultSliceMeta{}, execution.ErrNotFound
	}
	if err != nil {
		return executionResultSliceMeta{}, fmt.Errorf(
			"store: read scoped execution %q result slice: %w", key.ExecutionID, err,
		)
	}
	return meta, nil
}

func (g *LoopExecutionRepo) queryBlobExecutionResultSlice(
	ctx context.Context,
	loopRunID string,
	executionID string,
	offset int64,
	effectiveLimit int64,
) (executionResultSliceMeta, error) {
	var meta executionResultSliceMeta
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT
			CAST(LENGTH(TRIM(b.payload_json, char(9, 10, 13, 32))) > 0 AS INTEGER),
			COALESCE(LENGTH(CAST(b.payload_json AS BLOB)), 0),
			COALESCE(json_valid(b.payload_json), 0),
			CAST(
				instr(lower(b.payload_json), 'compozy_claim_') > 0
				OR instr(lower(b.payload_json), 'claim_token') > 0
				OR instr(lower(b.payload_json), '\u00') > 0
				AS INTEGER
			),
			COALESCE(SUBSTR(CAST(b.payload_json AS BLOB), ?, ?), X'')
		FROM loop_generation_outputs AS o
		JOIN loop_output_blobs AS b ON b.output_ref = o.output_ref
		WHERE o.loop_run_id = ?
		  AND o.execution_id = ?
		LIMIT 1`,
		offset+1,
		effectiveLimit,
		loopRunID,
		executionID,
	).Scan(&meta.hasPayload, &meta.totalBytes, &meta.jsonValid, &meta.maybeSecret, &meta.chunk)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && meta.hasPayload == 0) {
		return executionResultSliceMeta{}, execution.ErrResultNotFound
	}
	if err != nil {
		return executionResultSliceMeta{}, fmt.Errorf(
			"store: read output blob slice for execution %q: %w", executionID, err,
		)
	}
	return meta, nil
}

func (g *LoopExecutionRepo) loadInlineExecutionResultRaw(
	ctx context.Context,
	key execution.Key,
	workspaceID string,
) ([]byte, error) {
	var raw sql.NullString
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT e.result_json
		FROM loop_executions AS e
		WHERE e.id = ?
		  AND e.loop_run_id = ?
		  AND e.workspace_id = ?
		  AND (? OR e.profile_id = ?)`,
		key.ExecutionID,
		key.RunID,
		workspaceID,
		key.ReadScope.AllProfiles,
		key.ReadScope.ProfileID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, execution.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: load inline execution %q result: %w", key.ExecutionID, err)
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil, execution.ErrResultNotFound
	}
	return []byte(raw.String), nil
}

func (g *LoopExecutionRepo) finalizeExecutionResultSlice(
	meta executionResultSliceMeta,
	offset int64,
	limit int64,
	loadFull func() ([]byte, error),
) (execution.ResultPage, error) {
	if meta.hasPayload == 0 {
		return execution.ResultPage{}, execution.ErrResultNotFound
	}
	if meta.jsonValid == 0 {
		return execution.ResultPage{}, execution.ErrResultCorrupt
	}
	if meta.maybeSecret != 0 {
		raw, err := loadFull()
		if err != nil {
			return execution.ResultPage{}, err
		}
		if !json.Valid(raw) {
			return execution.ResultPage{}, execution.ErrResultCorrupt
		}
		if actor.HasRawClaimTokenField(raw) || actor.ContainsRawClaimToken(string(raw)) {
			raw = actor.RedactClaimTokenJSON(raw)
		}
		return execution.PageResult(raw, offset, limit)
	}
	if offset > meta.totalBytes {
		return execution.ResultPage{}, fmt.Errorf(
			"%w: offset %d exceeds total bytes %d", execution.ErrInvalidRange, offset, meta.totalBytes,
		)
	}
	end := offset + int64(len(meta.chunk))
	return execution.ResultPage{
		DataBase64: base64.StdEncoding.EncodeToString(meta.chunk),
		Offset:     offset,
		NextOffset: end,
		EOF:        end == meta.totalBytes,
		TotalBytes: meta.totalBytes,
	}, nil
}
