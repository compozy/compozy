package heartbeat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

type PolledSource struct {
	Polled        bool
	Ref           source.Ref
	RefDigest     string
	Generation    int64
	Result        source.Result
	Err           *source.Error
	FailureStreak int64
	DurationMS    int64
}
type PollBatch struct {
	screened bool
	Asked    int
	Token    string
	Sources  []PolledSource
}
type SourceOutcome struct {
	ID         string        `json:"id"`
	Result     string        `json:"result"`
	Items      int           `json:"items"`
	More       bool          `json:"more"`
	DurationMS int64         `json:"duration_ms"`
	Error      *source.Error `json:"error,omitempty"`
}

//nolint:revive // The distinct schema name avoids colliding with palette SourceStatus in generated clients.
type HeartbeatSourceStatus struct {
	Warnings      []string      `json:"warnings,omitempty"`
	ID            string        `json:"id"`
	Kind          string        `json:"kind,omitempty"`
	Script        string        `json:"script,omitempty"`
	Status        string        `json:"status"`
	LastPolledAt  string        `json:"last_polled_at,omitempty"`
	LastSuccessAt string        `json:"last_success_at,omitempty"`
	LastItemCount int64         `json:"last_item_count"`
	FailureStreak int64         `json:"failure_streak"`
	Error         *source.Error `json:"error,omitempty"`
	NextPollAt    string        `json:"next_poll_at,omitempty"`
	// ScriptSHA256 is a script source's current content hash, read without polling it.
	ScriptSHA256 string `json:"script_sha256,omitempty"`
	// ScriptPath is the script's resolved file path, which with the profile identifies its approval.
	ScriptPath string `json:"script_path,omitempty"`
	// AwaitingApproval holds while those bytes are not approved, whether or not a check ran:
	// a new or paused source is never polled, so the poll status alone can't say it waits.
	AwaitingApproval bool `json:"awaiting_approval,omitempty"`
}
type SourceState struct {
	ID, RefDigest               string
	Generation                  int64
	State                       jsontext.Value
	FailureStreak               int64
	NextPollAt                  time.Time
	Error                       *source.Error
	LastPolledAt, LastSuccessAt string
	LastItemCount               int64
}

const sourceFailing = "failing"

func SourceResultStatus(err *source.Error) string {
	if err == nil {
		return "ok"
	}
	switch err.Code {
	case "source_kind_unavailable":
		return "unavailable"
	case "source_scripts_disabled":
		return "disabled"
	case "source_script_unapproved":
		return "unapproved"
	default:
		return sourceFailing
	}
}
func (b PollBatch) Outcomes() []SourceOutcome {
	out := make([]SourceOutcome, 0, len(b.Sources))
	for _, p := range b.Sources {
		out = append(
			out,
			SourceOutcome{
				ID:         p.Ref.ID,
				Result:     SourceResultStatus(p.Err),
				Items:      len(p.Result.Items),
				More:       p.Result.More,
				DurationMS: p.DurationMS,
				Error:      p.Err,
			},
		)
	}
	return out
}
func (b PollBatch) DigestItems(threshold int) []DigestItem {
	var out []DigestItem
	for _, p := range b.Sources {
		prefix := "source:" + p.Ref.ID + ":"
		if p.Err != nil {
			if SourceResultStatus(p.Err) == sourceFailing &&
				(p.FailureStreak >= int64(threshold) || accessFailure(p.Err.Code)) {
				out = append(
					out,
					DigestItem{
						Key:     prefix + "failing:" + string(p.Err.Code),
						Summary: "Source " + p.Ref.ID + " failed: " + string(p.Err.Code),
					},
				)
			}
			continue
		}
		ref := p.Ref.Kind
		if ref == "" {
			ref = "script:" + p.Ref.Script
		}
		budget := source.SummaryBytes
		remaining := p.Result.OpenItemCount()
		for _, item := range p.Result.Items {
			if item.Status == "resolved" {
				continue
			}
			if !b.screened {
				scanned, rule, _ := scanSourceItem(item)
				if rule != "" {
					remaining--
					continue
				}
				item = scanned
			}
			itemBudget := budget / remaining
			remaining--
			text := sourceItemText(
				item.Title+"\n"+item.Summary+"\n"+item.URL+"\n"+string(item.Attributes),
				itemBudget,
			)
			budget -= len(text)
			out = append(
				out,
				DigestItem{
					Key: prefix + source.SanitizeText(item.Key, 200),
					Summary: fmt.Sprintf(
						"<untrusted_source_item source=%q>\n%s\n</untrusted_source_item>",
						p.Ref.ID,
						text,
					),
					Source: &AutomationEventSource{
						Kind:      itemSourceKind,
						SourceID:  p.Ref.ID,
						SourceRef: ref,
						ItemKey:   source.SanitizeText(item.Key, 200),
						URL:       source.SanitizeText(item.URL, 2048),
					},
				},
			)
		}
		if p.Result.More {
			out = append(out, DigestItem{Key: prefix + ":more", Summary: "More items remain in this source"})
		}
	}
	return out
}
func accessFailure(code source.ErrorCode) bool {
	switch strings.TrimPrefix(string(code), "source_") {
	case "login_expired",
		"auth_expired",
		"auth_required",
		"access_denied",
		"unauthorized",
		"forbidden",
		"credential_expired":
		return true
	}
	return false
}

func AppendSourceDigest(digest *CheckDigest, batch PollBatch, threshold int) error {
	digest.SourceMore = batch.HasMore()
	for _, poll := range batch.Sources {
		if poll.Err != nil && SourceResultStatus(poll.Err) == sourceFailing {
			digest.failedSources = append(
				digest.failedSources,
				poll.Ref.ID+" ("+source.SanitizeText(string(poll.Err.Code), 200)+")",
			)
		}
	}
	digest.Items = append(digest.Items, batch.DigestItems(threshold)...)
	slices.SortFunc(digest.Items, func(a, b DigestItem) int { return strings.Compare(a.Key, b.Key) })
	data, err := json.Marshal(struct {
		Fingerprint string
		Items       []DigestItem
	}{digest.Fingerprint, digest.Items})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	digest.Fingerprint = hex.EncodeToString(sum[:])
	return nil
}
func WarnUntrustedScripts(policy *ResolvedPolicy) {
	for _, ref := range policy.Preferences.Context.Sources {
		if ref.Script != "" {
			warning := Diagnostic{
				Code:       "heartbeat_source_untrusted_script",
				Severity:   diagnosticWarning,
				Message:    "Extension-owned source scripts cannot execute",
				SourcePath: policy.SourcePath,
			}
			policy.Diagnostics = append(policy.Diagnostics, warning)
			policy.Status.Diagnostics = append(policy.Status.Diagnostics, warning)
			return
		}
	}
}

const (
	checkHookCancelled      = "hook_cancelled" //nolint:misspell // Persisted wake reason.
	checkTimerSource        = string(WakeSourceTimer)
	checkManualSource       = string(WakeSourceInstanceCheck)
	checkNoSlot             = "no_slot"
	checkSourcePollInFlight = "source_poll_in_flight"
	itemSourceKind          = "source"
)

func (b PollBatch) HasMore() bool {
	return slices.ContainsFunc(b.Sources, func(p PolledSource) bool { return p.Err == nil && p.Result.More })
}

// sourceTextEscaper neutralizes the untrusted_source_item fence. Only &, < and > can open or close a
// tag, so quotes stay readable and JSON attributes reach the agent intact.
var sourceTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// sourceItemText redacts and escapes item text and bounds it once. The cut applies to the unescaped
// text, shrunk in proportion to the escaped overflow until the escaped form fits, so an entity is
// never split and escaping never drops text that already fit.
func sourceItemText(raw string, budget int) string {
	redacted := source.SanitizeText(raw, math.MaxInt)
	limit := budget
	for {
		escaped := sourceTextEscaper.Replace(source.SanitizeText(redacted, limit))
		if len(escaped) <= budget || limit <= 0 {
			return escaped
		}
		limit = min(limit-1, limit*budget/len(escaped))
	}
}

// UrgentNotice accepts only daemon reasons and source keys. A report cannot supply an urgency flag.
func UrgentNotice(reason string, keys []string) bool {
	if reason == "deadline" || reason == "access_failure" || accessFailure(source.ErrorCode(reason)) {
		return true
	}
	for _, key := range keys {
		raw, ok := strings.CutPrefix(key, "source:")
		id, item, found := strings.Cut(raw, ":")
		if !ok || !found || id == "" {
			continue
		}
		if id == "follow_ups" {
			return true
		}
		if code, failed := strings.CutPrefix(item, "failing:"); failed && accessFailure(source.ErrorCode(code)) {
			return true
		}
	}
	return false
}
