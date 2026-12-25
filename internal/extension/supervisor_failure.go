package extensionpkg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

const supervisorFailureCode = "restart_limit_reached"

type supervisorFailure struct {
	Reason   string              `json:"reason"`
	Failures int                 `json:"failures"`
	At       time.Time           `json:"at"`
	Logs     []ExtensionLogEntry `json:"logs,omitempty"`
}

func (f supervisorFailure) encode() (string, error) {
	raw, err := json.Marshal(f)
	if err != nil {
		return "", fmt.Errorf("extension: encode supervisor failure: %w", err)
	}
	return string(raw), nil
}

// Retain only recent redacted records, with an independent size limit per record.
func supervisorLogs(ring *ExtensionLogRing) []ExtensionLogEntry {
	entries := ring.snapshot(ExtensionLogCursor{}).Entries
	entries = entries[max(0, len(entries)-20):]
	for i := range entries {
		entries[i].Message = diagnostics.RedactAndBound(entries[i].Message, maxExtensionFailureBytes)
	}
	return entries
}

func (r *Registry) supervisorFailure(ctx context.Context, key InstanceKey) (supervisorFailure, error) {
	if !key.IsGlobal() {
		return supervisorFailure{}, nil
	}
	profileID := strings.TrimSpace(key.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	var raw string
	err := r.readDB.QueryRowContext(ctx, `SELECT supervisor_failure_json FROM extension_profile_enablement
		WHERE extension_name = ? AND profile_id = ? AND enabled = 0`, key.Name, profileID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || err == nil && raw == "" {
		return supervisorFailure{}, nil
	}
	if err != nil {
		return supervisorFailure{}, fmt.Errorf("extension: read supervisor failure: %w", err)
	}
	var failure supervisorFailure
	if err := json.Unmarshal([]byte(raw), &failure); err != nil {
		return supervisorFailure{}, fmt.Errorf("extension: decode supervisor failure: %w", err)
	}
	return failure, nil
}

func (f supervisorFailure) snapshot(cursor ExtensionLogCursor) ExtensionLogSnapshot {
	if len(f.Logs) == 0 {
		return ExtensionLogSnapshot{Entries: []ExtensionLogEntry{}}
	}
	stream := ExtensionLogRing{entries: f.Logs, epoch: f.Logs[0].StreamEpoch}
	return stream.snapshot(cursor)
}
