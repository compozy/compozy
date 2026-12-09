package sessiondb

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcriptblock"
)

// ClaimComponent inserts a pending snapshot or returns the existing claim for this session key.
func (s *SessionDB) ClaimComponent(
	ctx context.Context, record store.ComponentRecord,
) (store.ComponentRecord, bool, error) {
	result, err := s.enqueueSessionWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteComponentClaim, component: &record, result: make(chan sessionWriteResult, 1),
	})
	return result.component, result.inserted, err
}

// FinalizeComponent commits the finalized snapshot, its event and projection atomically.
func (s *SessionDB) FinalizeComponent(ctx context.Context, record store.ComponentRecord) (store.SessionEvent, error) {
	result, err := s.enqueueSessionWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteComponentFinalize, component: &record, result: make(chan sessionWriteResult, 1),
	})
	return result.event, err
}

// ComponentBlock reads a persisted component by its session-local ID.
func (s *SessionDB) ComponentBlock(ctx context.Context, blockID string) (store.ComponentRecord, error) {
	row, err := sqlcgen.New(s.readDB).GetComponentBlock(ctx, blockID)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	return componentRecordFromSQL(row)
}

// ComponentByDedupeKey reads a persisted snapshot or claim.
func (s *SessionDB) ComponentByDedupeKey(ctx context.Context, key string) (store.ComponentRecord, error) {
	row, err := sqlcgen.New(s.readDB).GetComponentBlockByDedupeKey(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ComponentRecord{}, nil
	}
	if err != nil {
		return store.ComponentRecord{}, err
	}
	return componentRecordFromSQL(row)
}

// HasOrphanedComponentBlocks lets boot open a writer only when a retained session needs recovery.
func (s *SessionDB) HasOrphanedComponentBlocks(ctx context.Context, lifetimeID string) (bool, error) {
	return sqlcgen.New(s.readDB).HasOrphanedComponentBlocks(ctx, lifetimeID)
}

func (s *ReadOnlySessionDB) HasOrphanedComponentBlocks(ctx context.Context, lifetimeID string) (bool, error) {
	return sqlcgen.New(s.db).HasOrphanedComponentBlocks(ctx, lifetimeID)
}

func (l *readOnlyPoolLease) HasOrphanedComponentBlocks(ctx context.Context, lifetimeID string) (bool, error) {
	reader, ok := l.entry.recorder.(interface {
		HasOrphanedComponentBlocks(context.Context, string) (bool, error)
	})
	if !ok {
		return false, errors.New("store: pooled recorder has no component claim reader")
	}
	return reader.HasOrphanedComponentBlocks(ctx, lifetimeID)
}

func (s *SessionDB) recoverComponentBlocks(ctx context.Context, lifetimeID string) error {
	rows, err := sqlcgen.New(s.readDB).ListOrphanedComponentBlocks(ctx, lifetimeID)
	if err != nil {
		return fmt.Errorf("store: read orphaned component claims: %w", err)
	}
	for _, row := range rows {
		record, err := componentRecordFromSQL(row)
		if err != nil {
			return err
		}
		record.Status = store.ComponentError
		record.ErrorCode = store.ComponentRenderInterrupted
		if _, err := s.writeComponentFinalize(ctx, record); err != nil && !errors.Is(err, store.ErrComponentClaimLost) {
			return err
		}
	}
	return nil
}

func (s *SessionDB) writeComponentClaim(
	ctx context.Context, record store.ComponentRecord,
) (stored store.ComponentRecord, inserted bool, err error) {
	record.Status = store.ComponentPending
	record.CreatedAt = s.now()
	_, candidate, err := redactComponentRecord(record)
	if err != nil {
		return stored, false, err
	}
	err = store.ExecuteWrite(ctx, s.db, func(ctx context.Context, tx *store.WriteTx) error {
		safe := candidate
		queries := sqlcgen.New(tx)
		if safe.Origin == transcriptblock.OriginAgent {
			row, err := queries.GetComponentBlockByDedupeKey(ctx, safe.DedupeKey)
			if err == nil {
				stored, err = componentRecordFromSQL(row)
				return err
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := prepareAgentComponentClaim(ctx, queries, &safe); err != nil {
				return err
			}
		}
		count, err := queries.ClaimComponentBlock(ctx, sqlcgen.ClaimComponentBlockParams{
			BlockID:          safe.BlockID,
			DedupeKey:        safe.DedupeKey,
			Origin:           string(safe.Origin),
			ComponentID:      safe.ComponentID,
			Title:            safe.Title,
			Extension:        safe.Extension,
			ExtensionVersion: safe.ExtensionVersion,
			ToolCallID:       safe.ToolCallID,
			HostedCallID:     safe.HostedCallID,
			TurnID:           safe.TurnID,
			OpenuiName:       safe.OpenUIName,
			FenceIndex:       safe.FenceIndex,
			NodePath:         safe.NodePath,
			EntryKey:         safe.EntryKey,
			ClaimOwner:       safe.ClaimOwner,
			Live: boolToSQLite(
				safe.Live,
			),
			PropsJson: string(safe.Props),
			CreatedAt: store.FormatTimestamp(safe.CreatedAt),
		})
		if err != nil {
			return fmt.Errorf("store: insert component claim: %w", err)
		}
		inserted = count == 1
		if inserted {
			stored = safe
			return nil
		}
		row, err := queries.GetComponentBlockByDedupeKey(ctx, safe.DedupeKey)
		if err != nil {
			return fmt.Errorf("store: read existing component claim: %w", err)
		}
		stored, err = componentRecordFromSQL(row)
		return err
	})
	return stored, inserted, err
}

func prepareAgentComponentClaim(
	ctx context.Context, queries *sqlcgen.Queries, record *store.ComponentRecord,
) error {
	// The client supplies the public message ID. Events use the projection's internal entry key.
	entry, err := queries.GetComponentEntryByMessageID(ctx, sql.NullString{String: record.EntryKey, Valid: true})
	if err == nil {
		record.EntryKey, record.TurnID = entry.EntryKey, entry.TurnID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	count, err := queries.CountAgentComponentBlocks(ctx, record.EntryKey)
	if err != nil {
		return err
	}
	if count >= store.MaxAgentComponentsPerEntry {
		return store.ErrComponentResolveLimit
	}
	return nil
}

func (s *SessionDB) writeComponentFinalize(
	ctx context.Context, record store.ComponentRecord,
) (store.SessionEvent, error) {
	if record.Status != store.ComponentOK && record.Status != store.ComponentError {
		return store.SessionEvent{}, errors.New("store: component finalization requires a terminal status")
	}
	content, safe, err := redactComponentRecord(record)
	if err != nil {
		return store.SessionEvent{}, err
	}
	if safe.Status == store.ComponentOK && !bytes.Equal(record.Block, safe.Block) {
		// Redaction can expand a text field beyond the validated block limits.
		if _, blockErr := transcriptblock.Decode(safe.Block, transcriptblock.Options{}); blockErr != nil {
			safe.Status, safe.ErrorCode, safe.Block = store.ComponentError, transcriptblock.InvalidCode, nil
			content, safe, err = redactComponentRecord(safe)
			if err != nil {
				return store.SessionEvent{}, err
			}
		}
	}
	event := store.SessionEvent{
		ID: "ev_" + strings.TrimPrefix(safe.BlockID, "cb_"), SessionID: s.owner.SessionID,
		TurnID: cmp.Or(safe.TurnID, safe.HostedCallID, safe.BlockID), Type: store.ComponentBlockEvent,
		AgentName: "system", Content: content, Timestamp: s.now(),
	}
	persisted, _, err := s.writeProjectedEventsWithComponent(ctx, []store.SessionEvent{event}, false,
		&sqlcgen.FinalizeComponentBlockParams{
			BlockID: safe.BlockID, ClaimOwner: safe.ClaimOwner, Status: safe.Status, ErrorCode: safe.ErrorCode,
			PropsJson: string(safe.Props), BlockJson: string(safe.Block), ExtensionVersion: safe.ExtensionVersion,
			Title: safe.Title, Live: boolToSQLite(safe.Live),
		})
	if err != nil {
		return store.SessionEvent{}, err
	}
	return persisted[0], nil
}

func redactComponentRecord(record store.ComponentRecord) (string, store.ComponentRecord, error) {
	raw, err := jsonv2.Marshal(record, json.DefaultOptionsV1(), jsontext.AllowDuplicateNames(false))
	if err != nil {
		return "", store.ComponentRecord{}, fmt.Errorf("store: encode component record: %w", err)
	}
	content, ok := redact.ProcessEngine().
		RedactJSONStringWithFieldSet(string(raw), componentEventContentFields, nil, nil)
	if !ok {
		return "", store.ComponentRecord{}, errors.New("store: component record is not valid JSON")
	}
	var safe store.ComponentRecord
	if err := jsonv2.Unmarshal([]byte(content), &safe, json.DefaultOptionsV1()); err != nil {
		return "", store.ComponentRecord{}, fmt.Errorf("store: decode redacted component record: %w", err)
	}
	return content, safe, nil
}

func componentRecordFromSQL(row sqlcgen.ComponentBlock) (store.ComponentRecord, error) {
	createdAt, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return store.ComponentRecord{}, fmt.Errorf("store: parse component claim timestamp: %w", err)
	}
	return store.ComponentRecord{
		BlockID:          row.BlockID,
		DedupeKey:        row.DedupeKey,
		Origin:           transcriptblock.Origin(row.Origin),
		ComponentID:      row.ComponentID,
		Title:            row.Title,
		Extension:        row.Extension,
		ExtensionVersion: row.ExtensionVersion,
		ToolCallID:       row.ToolCallID,
		HostedCallID:     row.HostedCallID,
		TurnID:           row.TurnID,
		OpenUIName:       row.OpenuiName,
		FenceIndex:       row.FenceIndex,
		NodePath:         row.NodePath,
		EntryKey:         row.EntryKey,
		Status:           row.Status,
		ClaimOwner:       row.ClaimOwner,
		ErrorCode:        row.ErrorCode,
		Live:             row.Live != 0,
		CreatedAt:        createdAt,
		Props:            json.RawMessage(row.PropsJson),
		Block:            json.RawMessage(row.BlockJson),
	}, nil
}
