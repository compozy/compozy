package followups

import (
	"strconv"
	"strings"
	"time"
)

func (i Item) Key() string {
	return "source:follow_ups:" + i.ID + ":" + strconv.FormatInt(i.DeadlineGeneration, 10)
}
func (i Item) Bound() bool {
	return i.SourceTool != "" && i.SourceAccount != "" && (i.SourceRef != "" || i.Subject != "")
}
func (i Item) Due(now time.Time) bool {
	if i.State == stateSnoozed {
		return i.SnoozedUntil != nil && !i.SnoozedUntil.After(now)
	}
	if i.State != stateOpen {
		return false
	}
	if i.DueAt == nil {
		return i.Bound()
	}
	return i.deadlineReached(now) && (i.Bound() || i.NudgedGeneration < i.DeadlineGeneration)
}

type Proof struct {
	Timestamp time.Time `json:"timestamp"`
	ID        string    `json:"id"`
	Account   string    `json:"account"`
	Person    string    `json:"person"`
	Subject   string    `json:"subject"`
	ThreadID  string    `json:"thread_id"`
	Sent      bool      `json:"sent"`
	Received  bool      `json:"received"`
}

const UnverifiedRead = "unverified_read"

// SourceFailed excludes reads that cannot prove completion but still allow a nudge.
func (i Item) SourceFailed() bool {
	return i.LastCheckError != "" && i.LastCheckError != UnverifiedRead && i.LastCheckError != "expected_args_mismatch"
}

type Check struct {
	Item     Item
	Error    string
	Messages []Proof
}

func (i Item) matches(p Proof, open []Item) bool {
	if i.EvidenceAfter == nil || p.Timestamp.UnixMilli() <= i.EvidenceAfter.UnixMilli() {
		return false
	}
	if p.ID == "" || len(p.ID) > 512 || i.SourceAccount != p.Account || i.Person == "" ||
		!strings.EqualFold(i.Person, p.Person) {
		return false
	}
	if p.Sent == p.Received || p.Received != (i.Kind == kindReply) {
		return false
	}
	if i.SourceRef != "" {
		return p.ThreadID == i.SourceRef
	}
	if !strings.EqualFold(p.Subject, i.Subject) {
		return false
	}
	for _, o := range open {
		if o.ID != i.ID && o.InstanceID == i.InstanceID && (o.State == stateOpen || o.State == stateSnoozed) &&
			strings.EqualFold(o.Subject, i.Subject) {
			return false
		}
	}
	return true
}

// Settle returns the new state and whether the same transaction must persist a nudge.
func (c Check) Settle(now time.Time, open []Item) (Item, bool) {
	i := c.Item
	if !i.Due(now) {
		return i, false
	}
	snoozed := i.State == stateSnoozed
	i.LastCheckAt, i.LastCheckError = &now, c.Error
	if i.SourceFailed() {
		return i, false
	}
	i.State, i.SnoozedUntil = stateOpen, nil
	if i.Bound() && c.Error == "" {
		for _, p := range c.Messages {
			if i.matches(p, open) {
				i.State, i.ClosedAt, i.ClosedReason = stateDone, &now, "message:"+p.ID
				return i, false
			}
		}
	}
	if !snoozed && i.DueAt == nil || i.NudgedGeneration >= i.DeadlineGeneration {
		return i, false
	}
	i.NudgedGeneration = i.DeadlineGeneration
	return i, true
}
