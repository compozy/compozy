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

var errComponentAlreadyClaimed = errors.New("store: component is already claimed")

// ClaimComponent returns a persisted event only when it inserts and projects a new claim.
func (s *SessionDB) ClaimComponent(
	ctx context.Context, record store.ComponentRecord,
) (store.ComponentRecord, store.SessionEvent, error) {
	result, err := s.enqueueSessionWrite(ctx, sessionWriteRequest{
		ctx: ctx, kind: sessionWriteComponentClaim, component: &record, result: make(chan sessionWriteResult, 1),
	})
	return result.component, result.event, err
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

func (s *ReadOnlySessionDB) ComponentBlock(ctx context.Context, blockID string) (store.ComponentRecord, error) {
	row, err := sqlcgen.New(s.db).GetComponentBlock(ctx, blockID)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	return componentRecordFromSQL(row)
}

func (l *readOnlyPoolLease) ComponentBlock(ctx context.Context, blockID string) (store.ComponentRecord, error) {
	reader, ok := l.entry.recorder.(interface {
		ComponentBlock(context.Context, string) (store.ComponentRecord, error)
	})
	if !ok {
		return store.ComponentRecord{}, errors.New("store: pooled recorder cannot read component blocks")
	}
	return reader.ComponentBlock(ctx, blockID)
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
) (store.ComponentRecord, store.SessionEvent, error) {
	record.Status = store.ComponentPending
	record.ErrorCode, record.Block = "", nil
	record.CreatedAt = s.now()
	content, candidate, err := redactComponentRecord(record)
	if err != nil {
		return store.ComponentRecord{}, store.SessionEvent{}, err
	}
	safe := candidate
	event := s.newComponentEvent(store.ComponentClaimEventID(safe.BlockID), safe, content)
	var existing store.ComponentRecord
	persisted, _, err := s.writeProjectedEventsWithMutation(ctx, []store.SessionEvent{event}, false,
		func(ctx context.Context, queries *sqlcgen.Queries, events []store.SessionEvent) error {
			if candidate.Origin != transcriptblock.OriginAgent {
				return nil
			}
			// The client supplies the public message ID. Resolve it on the same snapshot as event assignment.
			var err error
			safe, events[0], err = prepareAgentClaimEvent(ctx, queries, candidate, event)
			return err
		},
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			var err error
			existing, err = insertComponentClaim(ctx, queries, safe)
			return err
		})
	if errors.Is(err, errComponentAlreadyClaimed) {
		return existing, store.SessionEvent{}, nil
	}
	if err != nil {
		return store.ComponentRecord{}, store.SessionEvent{}, err
	}
	return safe, persisted[0], nil
}

func prepareAgentClaimEvent(
	ctx context.Context, queries *sqlcgen.Queries, record store.ComponentRecord, event store.SessionEvent,
) (store.ComponentRecord, store.SessionEvent, error) {
	entry, err := queries.GetComponentEntryByMessageID(ctx, sql.NullString{String: record.EntryKey, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return record, event, nil
	}
	if err != nil {
		return store.ComponentRecord{}, store.SessionEvent{},
			fmt.Errorf("store: map component message ID to entry: %w", err)
	}
	record.EntryKey, record.TurnID = entry.EntryKey, entry.TurnID
	content, safe, err := redactComponentRecord(record)
	if err != nil {
		return store.ComponentRecord{}, store.SessionEvent{}, err
	}
	event.Content, event.TurnID = content, cmp.Or(safe.TurnID, safe.HostedCallID, safe.BlockID)
	return safe, event, nil
}

func insertComponentClaim(
	ctx context.Context, queries *sqlcgen.Queries, record store.ComponentRecord,
) (store.ComponentRecord, error) {
	var limited bool
	if record.Origin == transcriptblock.OriginAgent {
		count, err := queries.CountAgentComponentBlocks(ctx, record.EntryKey)
		if err != nil {
			return store.ComponentRecord{}, fmt.Errorf("store: count component claims for message: %w", err)
		}
		limited = count >= store.MaxAgentComponentsPerEntry
	}
	if !limited {
		count, err := queries.ClaimComponentBlock(ctx, sqlcgen.ClaimComponentBlockParams{
			BlockID: record.BlockID, DedupeKey: record.DedupeKey, Origin: string(record.Origin),
			ComponentID: record.ComponentID, Title: record.Title, Extension: record.Extension,
			ExtensionVersion: record.ExtensionVersion, ToolCallID: record.ToolCallID, HostedCallID: record.HostedCallID,
			TurnID: record.TurnID, OpenuiName: record.OpenUIName, FenceIndex: record.FenceIndex,
			NodePath: record.NodePath, EntryKey: record.EntryKey, ClaimOwner: record.ClaimOwner,
			Live: boolToSQLite(record.Live), PropsJson: string(record.Props),
			CreatedAt: store.FormatTimestamp(record.CreatedAt),
		})
		if err != nil {
			return store.ComponentRecord{}, fmt.Errorf("store: insert component claim: %w", err)
		}
		if count == 1 {
			return store.ComponentRecord{}, nil
		}
	}
	row, err := queries.GetComponentBlockByDedupeKey(ctx, record.DedupeKey)
	if limited && errors.Is(err, sql.ErrNoRows) {
		return store.ComponentRecord{}, store.ErrComponentResolveLimit
	}
	if err != nil {
		return store.ComponentRecord{}, fmt.Errorf("store: read existing component claim: %w", err)
	}
	existing, err := componentRecordFromSQL(row)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	return existing, errComponentAlreadyClaimed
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
	event := s.newComponentEvent("ev_"+strings.TrimPrefix(safe.BlockID, "cb_"), safe, content)
	params := sqlcgen.FinalizeComponentBlockParams{
		BlockID: safe.BlockID, ClaimOwner: safe.ClaimOwner, Status: safe.Status, ErrorCode: safe.ErrorCode,
		PropsJson: string(safe.Props), BlockJson: string(safe.Block), ExtensionVersion: safe.ExtensionVersion,
		Title: safe.Title, Live: boolToSQLite(safe.Live),
	}
	persisted, _, err := s.writeProjectedEventsWithMutation(ctx, []store.SessionEvent{event}, false, nil,
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			updated, err := queries.FinalizeComponentBlock(ctx, params)
			if err != nil {
				return fmt.Errorf("store: finalize component block: %w", err)
			}
			if updated == 0 {
				return store.ErrComponentClaimLost
			}
			return nil
		})
	if err != nil {
		return store.SessionEvent{}, err
	}
	return persisted[0], nil
}

func (s *SessionDB) newComponentEvent(id string, record store.ComponentRecord, content string) store.SessionEvent {
	return store.SessionEvent{
		ID: id, SessionID: s.owner.SessionID,
		TurnID: cmp.Or(record.TurnID, record.HostedCallID, record.BlockID), Type: store.ComponentBlockEvent,
		AgentName: "system", Content: content, Timestamp: s.now(),
	}
}

func redactComponentRecord(record store.ComponentRecord) (string, store.ComponentRecord, error) {
	raw, err := jsonv2.Marshal(record, json.DefaultOptionsV1(), jsontext.AllowDuplicateNames(false))
	if err != nil {
		return "", store.ComponentRecord{}, fmt.Errorf("store: encode component record: %w", err)
	}
	content, ok := redact.ProcessEngine().RedactJSONText(
		string(raw), componentEventContentFields, redact.RegisteredSecretSnapshot(), protectComponentProtocolString,
		func(path []string) bool { return path[0] == "block" && transcriptblock.ClearSensitiveArray(path[1:]) },
	)
	if !ok {
		return "", store.ComponentRecord{}, errors.New("store: component record is not valid JSON")
	}
	var safe store.ComponentRecord
	if err := jsonv2.Unmarshal([]byte(content), &safe, json.DefaultOptionsV1()); err != nil {
		return "", store.ComponentRecord{}, fmt.Errorf("store: decode redacted component record: %w", err)
	}
	return content, safe, nil
}

func protectComponentProtocolString(path []string, value string) bool {
	switch path[0] {
	case "block":
		return transcriptblock.ProtectProtocolString(path[1:], value)
	case "props", "title":
		return false
	default:
		return true
	}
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
