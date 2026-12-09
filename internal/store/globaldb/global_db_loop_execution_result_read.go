package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	executionResultSourceInline = "inline"
	executionResultSourceBlob   = "blob"
)

type executionResultDescriptor struct {
	status      string
	endedAt     string
	inlineBytes int64
}

type blobResultDescriptor struct {
	outputRef      string
	blobBytes      int64
	storedByteSize int64
}

// ReadLoopExecutionResult returns one bounded exact-byte base64 page from an execution result.
// Each immutable payload is validated and structurally redacted (including Unicode-escaped claim
// tokens) once on first read, then sliced in O(page size) on subsequent pages.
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
	desc, err := g.queryExecutionResultDescriptor(ctx, normalized, wsID)
	if err != nil {
		return execution.ResultPage{}, err
	}
	if desc.inlineBytes > 0 {
		page, empty, inlineErr := g.readPreparedExecutionResultPage(
			executionResultCacheKey{
				executionID: normalized.ExecutionID,
				sourceKind:  executionResultSourceInline,
				rawBytes:    desc.inlineBytes,
				status:      desc.status,
				endedAt:     desc.endedAt,
			},
			offset,
			limit,
			effectiveLimit,
			func() ([]byte, error) { return g.loadInlineExecutionResultRaw(ctx, normalized, wsID) },
			func() ([]byte, error) {
				return g.sliceInlineExecutionResultBytes(ctx, normalized, wsID, offset, effectiveLimit)
			},
		)
		if inlineErr != nil || !empty {
			return page, inlineErr
		}
	}
	blobDesc, err := g.queryBlobResultDescriptor(ctx, normalized.RunID, normalized.ExecutionID)
	if err != nil {
		return execution.ResultPage{}, err
	}
	page, empty, err := g.readPreparedExecutionResultPage(
		executionResultCacheKey{
			executionID: normalized.ExecutionID,
			sourceKind:  executionResultSourceBlob,
			sourceRef:   blobDesc.outputRef,
			rawBytes:    blobDesc.blobBytes,
			status:      desc.status,
			endedAt:     desc.endedAt,
		},
		offset,
		limit,
		effectiveLimit,
		func() ([]byte, error) {
			return g.loadVerifiedBlobResultRaw(ctx, normalized.RunID, normalized.ExecutionID, blobDesc)
		},
		func() ([]byte, error) {
			return g.sliceBlobExecutionResultBytes(ctx, blobDesc.outputRef, offset, effectiveLimit)
		},
	)
	if err != nil {
		return execution.ResultPage{}, err
	}
	if empty {
		return execution.ResultPage{}, execution.ErrResultNotFound
	}
	return page, nil
}

func (g *LoopExecutionRepo) closeResultCache() error {
	if g == nil || g.resultCache == nil {
		return nil
	}
	return g.resultCache.close()
}

func (g *LoopExecutionRepo) readPreparedExecutionResultPage(
	cacheKey executionResultCacheKey,
	offset int64,
	limit int64,
	effectiveLimit int64,
	loadFull func() ([]byte, error),
	sliceBytes func() ([]byte, error),
) (page execution.ResultPage, empty bool, retErr error) {
	if cached, release, hit := g.resultCache.get(cacheKey); hit {
		if release != nil {
			defer func() {
				if relErr := release(); relErr != nil {
					slog.Warn("globaldb: release execution result spill", "error", relErr)
				}
			}()
		}
		if cached.empty {
			return execution.ResultPage{}, true, nil
		}
		if cached.corrupt {
			return execution.ResultPage{}, false, execution.ErrResultCorrupt
		}
		if cached.publicBytes != nil {
			page, err := execution.PageResult(cached.publicBytes, offset, limit)
			return page, false, err
		}
		if cached.spill != nil {
			page, err := pageSpilledExecutionResult(cached.spill, cached.totalBytes, offset, effectiveLimit)
			return page, false, err
		}
		page, err := g.pageVerifiedCleanResult(cached.totalBytes, offset, effectiveLimit, sliceBytes)
		return page, false, err
	}
	raw, err := loadFull()
	if err != nil {
		return execution.ResultPage{}, false, err
	}
	prepared, publicBytes := g.preparePublicExecutionResult(raw)
	if putErr := g.resultCache.put(cacheKey, prepared); putErr != nil {
		slog.Warn("globaldb: cache execution result", "execution_id", cacheKey.executionID, "error", putErr)
	}
	if prepared.empty {
		return execution.ResultPage{}, true, nil
	}
	if prepared.corrupt {
		return execution.ResultPage{}, false, execution.ErrResultCorrupt
	}
	page, err = execution.PageResult(publicBytes, offset, limit)
	return page, false, err
}

func pageSpilledExecutionResult(
	reader io.ReaderAt,
	totalBytes int64,
	offset int64,
	effectiveLimit int64,
) (execution.ResultPage, error) {
	if offset > totalBytes {
		return execution.ResultPage{}, fmt.Errorf(
			"%w: offset %d exceeds total bytes %d", execution.ErrInvalidRange, offset, totalBytes,
		)
	}
	if offset == totalBytes || effectiveLimit == 0 {
		return execution.ResultPage{
			DataBase64: "",
			Offset:     offset,
			NextOffset: offset,
			EOF:        offset == totalBytes,
			TotalBytes: totalBytes,
		}, nil
	}
	readLen := min(effectiveLimit, totalBytes-offset)
	buf := make([]byte, readLen)
	n, err := reader.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return execution.ResultPage{}, fmt.Errorf("store: read spilled execution result page: %w", err)
	}
	if int64(n) != readLen {
		return execution.ResultPage{}, fmt.Errorf(
			"store: short read from spilled execution result: got %d of %d bytes", n, readLen,
		)
	}
	end := offset + int64(n)
	return execution.ResultPage{
		DataBase64: base64.StdEncoding.EncodeToString(buf[:n]),
		Offset:     offset,
		NextOffset: end,
		EOF:        end == totalBytes,
		TotalBytes: totalBytes,
	}, nil
}

func (g *LoopExecutionRepo) preparePublicExecutionResult(raw []byte) (preparedExecutionResult, []byte) {
	g.resultPrepareCount.Add(1)
	if len(bytes.TrimSpace(raw)) == 0 {
		return preparedExecutionResult{empty: true}, nil
	}
	if !json.Valid(raw) {
		return preparedExecutionResult{corrupt: true}, nil
	}
	redacted := actor.RedactClaimTokenJSON(raw)
	wasRedacted := !bytes.Equal(redacted, raw)
	return preparedExecutionResult{
		totalBytes:  int64(len(redacted)),
		publicBytes: redacted,
		wasRedacted: wasRedacted,
	}, redacted
}

func (g *LoopExecutionRepo) pageVerifiedCleanResult(
	totalBytes int64,
	offset int64,
	effectiveLimit int64,
	sliceBytes func() ([]byte, error),
) (execution.ResultPage, error) {
	if offset > totalBytes {
		return execution.ResultPage{}, fmt.Errorf(
			"%w: offset %d exceeds total bytes %d", execution.ErrInvalidRange, offset, totalBytes,
		)
	}
	if offset == totalBytes || effectiveLimit == 0 {
		return execution.ResultPage{
			DataBase64: "",
			Offset:     offset,
			NextOffset: offset,
			EOF:        offset == totalBytes,
			TotalBytes: totalBytes,
		}, nil
	}
	chunk, err := sliceBytes()
	if err != nil {
		return execution.ResultPage{}, err
	}
	end := offset + int64(len(chunk))
	return execution.ResultPage{
		DataBase64: base64.StdEncoding.EncodeToString(chunk),
		Offset:     offset,
		NextOffset: end,
		EOF:        end == totalBytes,
		TotalBytes: totalBytes,
	}, nil
}

func (g *LoopExecutionRepo) queryExecutionResultDescriptor(
	ctx context.Context,
	key execution.Key,
	workspaceID string,
) (executionResultDescriptor, error) {
	var desc executionResultDescriptor
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT e.status, COALESCE(e.ended_at, ''), COALESCE(OCTET_LENGTH(e.result_json), 0)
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
	).Scan(&desc.status, &desc.endedAt, &desc.inlineBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return executionResultDescriptor{}, execution.ErrNotFound
	}
	if err != nil {
		return executionResultDescriptor{}, fmt.Errorf(
			"store: read scoped execution %q result descriptor: %w", key.ExecutionID, err,
		)
	}
	return desc, nil
}

func (g *LoopExecutionRepo) queryBlobResultDescriptor(
	ctx context.Context,
	loopRunID string,
	executionID string,
) (blobResultDescriptor, error) {
	var desc blobResultDescriptor
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT o.output_ref, COALESCE(OCTET_LENGTH(b.payload_json), 0), b.byte_size
		FROM loop_generation_outputs AS o
		JOIN loop_output_blobs AS b ON b.output_ref = o.output_ref
		WHERE o.loop_run_id = ?
		  AND o.execution_id = ?
		LIMIT 1`,
		loopRunID,
		executionID,
	).Scan(&desc.outputRef, &desc.blobBytes, &desc.storedByteSize)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && desc.blobBytes == 0) {
		return blobResultDescriptor{}, execution.ErrResultNotFound
	}
	if err != nil {
		return blobResultDescriptor{}, fmt.Errorf(
			"store: read output blob descriptor for execution %q: %w", executionID, err,
		)
	}
	return desc, nil
}

func (g *LoopExecutionRepo) sliceInlineExecutionResultBytes(
	ctx context.Context,
	key execution.Key,
	workspaceID string,
	offset int64,
	effectiveLimit int64,
) ([]byte, error) {
	g.resultStorageReads.Add(1)
	var chunk []byte
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUBSTR(CAST(e.result_json AS BLOB), ?, ?), X'')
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
	).Scan(&chunk)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, execution.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: slice inline execution %q result: %w", key.ExecutionID, err)
	}
	return chunk, nil
}

func (g *LoopExecutionRepo) sliceBlobExecutionResultBytes(
	ctx context.Context,
	outputRef string,
	offset int64,
	effectiveLimit int64,
) ([]byte, error) {
	g.resultStorageReads.Add(1)
	var chunk []byte
	err := g.readDB.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUBSTR(CAST(b.payload_json AS BLOB), ?, ?), X'')
		FROM loop_output_blobs AS b
		WHERE b.output_ref = ?`,
		offset+1,
		effectiveLimit,
		outputRef,
	).Scan(&chunk)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, execution.ErrResultNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: slice output blob %q: %w", outputRef, err)
	}
	return chunk, nil
}

func (g *LoopExecutionRepo) loadInlineExecutionResultRaw(
	ctx context.Context,
	key execution.Key,
	workspaceID string,
) ([]byte, error) {
	g.resultStorageReads.Add(1)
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
	if !raw.Valid {
		return nil, nil
	}
	return []byte(raw.String), nil
}

func (g *LoopExecutionRepo) loadVerifiedBlobResultRaw(
	ctx context.Context,
	loopRunID string,
	executionID string,
	desc blobResultDescriptor,
) ([]byte, error) {
	if desc.storedByteSize != desc.blobBytes {
		return nil, execution.ErrResultCorrupt
	}
	raw, err := g.loadBlobExecutionResultRaw(ctx, loopRunID, executionID)
	if err != nil {
		return nil, err
	}
	if err := verifyBlobResultIntegrity(desc, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func verifyBlobResultIntegrity(desc blobResultDescriptor, raw []byte) error {
	if desc.storedByteSize != int64(len(raw)) {
		return execution.ErrResultCorrupt
	}
	if looppkg.OutputRefLooksContentAddressed(desc.outputRef) &&
		looppkg.OutputRefForPayload(raw) != desc.outputRef {
		return execution.ErrResultCorrupt
	}
	return nil
}

func (g *LoopExecutionRepo) loadBlobExecutionResultRaw(
	ctx context.Context,
	loopRunID string,
	executionID string,
) ([]byte, error) {
	g.resultStorageReads.Add(1)
	raw, err := g.readQueries.GetLoopExecutionOutputBlob(ctx, sqlcgen.GetLoopExecutionOutputBlobParams{
		LoopRunID:   loopRunID,
		ExecutionID: sql.NullString{String: executionID, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, execution.ErrResultNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: read output blob for execution %q: %w", executionID, err)
	}
	return []byte(raw), nil
}
