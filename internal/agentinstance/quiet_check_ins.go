package agentinstance

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

type CheckInSource struct {
	SourceID      string        `json:"source_id"`
	Polled        bool          `json:"polled"`
	Result        string        `json:"result"`
	Items         int64         `json:"items"`
	ItemsMissing  int64         `json:"items_missing"`
	Error         *source.Error `json:"error,omitempty"`
	LastSuccessAt string        `json:"last_success_at,omitempty"`
}

type CheckInFilter struct {
	QuietReason  string `json:"quiet_reason,omitempty"`
	RawReason    string `json:"raw_reason,omitempty"`
	Evidence     string `json:"evidence,omitempty"`
	FailedSource string `json:"failed_source,omitempty"`
	Since        string `json:"since,omitempty"`
	Until        string `json:"until,omitempty"`
}

func (f *CheckInFilter) Normalize() error {
	switch f.QuietReason {
	case "", "source_failed", "outside_active_window", "not_run", "nothing_changed", "nothing_found":
	default:
		return errors.New("invalid quiet_reason")
	}
	if f.Evidence != "" && f.Evidence != "recorded" && f.Evidence != "unknown" {
		return errors.New("invalid evidence")
	}
	var since, until time.Time
	for _, field := range []struct {
		value  *string
		parsed *time.Time
	}{{&f.Since, &since}, {&f.Until, &until}} {
		if *field.value == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, *field.value)
		if err != nil {
			return errors.New("since and until must be RFC3339 timestamps")
		}
		*field.parsed = parsed
		*field.value = parsed.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	if !since.IsZero() && !until.IsZero() && !since.Before(until) {
		return errors.New("since must precede until")
	}
	return nil
}

type QuietCheckGroup struct {
	ID              string             `json:"id"`
	AgentInstanceID string             `json:"agent_instance_id"`
	AgentName       string             `json:"agent_name"`
	Reason          string             `json:"reason"`
	RawReason       string             `json:"raw_reason,omitempty"`
	Evidence        string             `json:"evidence"`
	Count           int64              `json:"count"`
	FirstAt         string             `json:"first_at"`
	LastAt          string             `json:"last_at"`
	Sources         []QuietCheckSource `json:"sources"`
}

type QuietCheckSource struct {
	SourceID      string        `json:"source_id"`
	Items         int64         `json:"items"`
	Error         *source.Error `json:"error,omitempty"`
	LastSuccessAt string        `json:"last_success_at,omitempty"`
}

type QuietSourceFailure struct {
	AgentInstanceID  string        `json:"agent_instance_id"`
	AgentName        string        `json:"agent_name"`
	SourceID         string        `json:"source_id"`
	Count            int64         `json:"count"`
	CalledModelCount int64         `json:"called_model_count"`
	FirstAt          string        `json:"first_at"`
	LastAt           string        `json:"last_at"`
	Error            *source.Error `json:"error,omitempty"`
	LastSuccessAt    string        `json:"last_success_at,omitempty"`
}

type QuietCheckSummary struct {
	Groups           []QuietCheckGroup    `json:"groups"`
	SourceFailures   []QuietSourceFailure `json:"source_failures"`
	HistoryFrom      string               `json:"history_from"`
	RecordedTotal    int64                `json:"recorded_total"`
	CalledModelTotal int64                `json:"called_model_total"`
	UnknownTotal     int64                `json:"unknown_total"`
}

type QuietCheckInReader interface {
	ListFilteredCheckIns(context.Context, string, string, int, CheckInFilter) ([]CheckIn, error)
	QuietCheckIns(context.Context, string, CheckInFilter) (QuietCheckSummary, error)
}
