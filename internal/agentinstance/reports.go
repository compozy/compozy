package agentinstance

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DeliveryEvidenceStep contains only the tool and status of a recorded event.
type DeliveryEvidenceStep struct {
	Tool   string `json:"tool"`
	Status string `json:"status"`
}

type ReportInput struct {
	SourceKey   string
	Kind        string
	Payload     jsontext.Value
	Fingerprint string
}

const (
	ReportKindProposal = "proposal"
	reportKindFailure  = "failure"
)

type Report struct {
	NoticeDecision string `json:"-"`
	PicksTracked   bool   `json:"-"`
	ToolCalls      CheckInToolSummary
	ID             string
	InstanceID     string
	ReportInput
	State             string
	PromptAdmissionID string
	EventSessionID    string
	EventSeq          int64
	CreatedAt         time.Time
	DeliveredAt       *time.Time
}

type ReportPublication struct {
	Report        Report
	MainSessionID string
}

type ReportQuery struct {
	State          string
	InstanceID     string
	AfterCreatedAt time.Time
	AfterID        string
	Limit          int
}

type ReportStore interface {
	AppendReport(context.Context, string, ReportInput) (Report, error)
	ListReports(context.Context, ReportQuery) ([]Report, error)
	UnpublishedReports(context.Context, string, int) ([]ReportPublication, error)
	MarkReportPublished(context.Context, string, string, int64) error
}

// Publish must durably deduplicate by (sessionID, Report.ID), including after restart.
type ReportEventWriter interface {
	Publish(context.Context, string, Report) (int64, error)
}

type ReportPublisher struct {
	Store     ReportStore
	Writer    ReportEventWriter
	BatchSize int
}

func (p ReportPublisher) Sweep(ctx context.Context) error {
	if p.Store == nil || p.Writer == nil || p.BatchSize <= 0 {
		return errors.New("agentinstance: report publisher requires store, writer and positive batch size")
	}
	var failures []error
	after := ""
	for {
		rows, err := p.Store.UnpublishedReports(ctx, after, p.BatchSize)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, row := range rows {
			after = row.Report.ID
			seq, err := p.Writer.Publish(ctx, row.MainSessionID, row.Report)
			if err == nil {
				err = p.Store.MarkReportPublished(ctx, row.Report.ID, row.MainSessionID, seq)
			}
			if err != nil {
				failures = append(failures, fmt.Errorf("publish report %s: %w", row.Report.ID, err))
			}
		}
		if len(rows) < p.BatchSize {
			return errors.Join(failures...)
		}
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
	}
}

func (r ReportInput) Validate() error {
	if !r.validSourceKey() {
		return errors.New("agentinstance: invalid report source key")
	}
	if len(r.Payload) == 0 || len(r.Payload) > 65536 || !r.Payload.IsValid() {
		return errors.New("agentinstance: report payload must be valid JSON within 64 KiB")
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(r.Payload, &fields); err != nil || fields == nil {
		return errors.New("agentinstance: report payload must be an object")
	}
	var required []string
	switch r.Kind {
	case ReportKindProposal:
		return validateReportProposals(fields)
	case "repeat_stopped":
		required = []string{sessionIDKey, "turn_id", reasonKey, "detail"}
	case reportKindFailure, "activity", "delivery_unchecked":
		required = []string{reasonKey, "detail"}
	case "approval_expired":
		required = []string{sessionIDKey, "tool", "expired_by"}
	case "interrupted":
		required = []string{sessionIDKey, "cause"}
	case "rotation_failed", "rotation_deferred":
		required = []string{reasonKey, "since"}
	default:
		return errors.New("agentinstance: invalid report kind")
	}
	for _, key := range required {
		var value string
		if err := json.Unmarshal(fields[key], &value); err != nil || strings.TrimSpace(value) == "" {
			return fmt.Errorf("agentinstance: report %s is required", key)
		}
		if key == "expired_by" && value != "timeout" && value != "provider" {
			return errors.New("agentinstance: invalid expiry source")
		}
	}
	return nil
}

func (r ReportInput) validSourceKey() bool {
	prefix, suffix, ok := strings.Cut(r.SourceKey, ":")
	linkedGoal := (prefix == "goal" || prefix == "goal-start") && (r.Kind == "activity" || r.Kind == reportKindFailure)
	rotation := prefix == "rotation" && (r.Kind == "rotation_failed" || r.Kind == "rotation_deferred")
	skillReview := prefix == "skill_review" && r.Kind == ReportKindProposal
	lostMonitor := prefix == "monitor" && (r.Kind == "interrupted" || r.Kind == reportKindFailure)
	if !ok || strings.TrimSpace(suffix) == "" ||
		(!linkedGoal && !rotation && !skillReview && !lostMonitor &&
			prefix != "occ" && prefix != "interaction" && prefix != "turn") {
		return false
	}
	return true
}

func validateReportProposals(fields map[string]jsontext.Value) error {
	var proposals []struct {
		Title    string   `json:"title"`
		Body     string   `json:"body"`
		ItemKeys []string `json:"item_keys"`
	}
	if err := json.Unmarshal(
		fields["proposals"],
		&proposals,
	); err != nil || len(proposals) == 0 ||
		len(proposals) > 20 {
		return errors.New("agentinstance: invalid proposals")
	}
	for _, proposal := range proposals {
		if strings.TrimSpace(proposal.Title) == "" || strings.TrimSpace(proposal.Body) == "" {
			return errors.New("agentinstance: proposal title and body are required")
		}
	}
	return nil
}

// reasonKey is the "reason" field of a report payload and of a skill log record.
const (
	reasonKey    = "reason"
	sessionIDKey = "session_id"
)
