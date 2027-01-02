package followups

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (i Item) Key() string {
	return "source:follow_ups:" + i.ID + ":" + strconv.FormatInt(i.DeadlineGeneration, 10)
}
func (i Item) Bound() bool {
	return strings.TrimSpace(i.Person) != "" && strings.TrimSpace(i.SourceTool) != "" &&
		strings.TrimSpace(i.SourceAccount) != "" &&
		(strings.TrimSpace(i.SourceRef) != "" || strings.TrimSpace(i.Subject) != "")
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

type attachment struct {
	Filename string `json:"filename"`
}

type Proof struct {
	Truncated   jsontext.Value `json:"truncated,omitempty"`
	Text        jsontext.Value `json:"text,omitempty"`
	Body        jsontext.Value `json:"body,omitempty"`
	Attachments jsontext.Value `json:"attachments,omitempty"`
	Timestamp   time.Time      `json:"timestamp"`
	ID          string         `json:"id"`
	Account     string         `json:"account"`
	Person      string         `json:"person"`
	Subject     string         `json:"subject"`
	ThreadID    string         `json:"thread_id"`
	Sent        bool           `json:"sent"`
	Received    bool           `json:"received"`
}

const UnverifiedRead = "unverified_read"

// SourceFailed excludes reads that cannot prove completion but still allow a nudge.
func (i Item) SourceFailed() bool {
	return i.LastCheckError != "" && i.LastCheckError != UnverifiedRead &&
		i.LastCheckError != AnswerUnreadable && i.LastCheckError != "expected_args_mismatch"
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
		if p.ThreadID != i.SourceRef {
			return false
		}
		if i.Kind == kindReply || i.Expects == ExpectedItem {
			return true
		}
		return fileDelivery.MatchString(i.Title) && i.sentPromisedFile(p, open)
	}
	return i.uniqueSubject(p.Subject, open)
}

func (i Item) uniqueSubject(subject string, open []Item) bool {
	if !strings.EqualFold(subject, i.Subject) {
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

var fileDelivery = regexp.MustCompile(
	`(?i)^(send|email|attach|forward|share|enviar|envio|enviarei|mandar|mando|anexar|encaminhar|compartilhar)\b`,
)

// A thread can contain unrelated messages with the same subject. Only a
// delivered file can prove a promise to send that file in an existing thread.
func (i Item) sentPromisedFile(p Proof, open []Item) bool {
	if strings.TrimSpace(i.Subject) == "" {
		return false
	}
	// Unknown attachment formats must not invalidate a reply in the same read.
	var files []attachment
	if json.Unmarshal(p.Attachments, &files) != nil {
		return false
	}
	for _, file := range files {
		if file.matches(i.Subject) && !i.ambiguousFile(file, open) {
			return true
		}
	}
	return false
}

func (file attachment) matches(subject string) bool {
	name := strings.TrimSpace(file.Filename)
	return name != "" && (strings.EqualFold(name, subject) ||
		strings.EqualFold(strings.TrimSuffix(name, path.Ext(name)), subject))
}

func (i Item) ambiguousFile(file attachment, open []Item) bool {
	for _, other := range open {
		if other.ID == i.ID || other.InstanceID != i.InstanceID ||
			(other.Kind != kindCommitment && other.Expects != ExpectedItem) ||
			(other.State != stateOpen && other.State != stateSnoozed) {
			continue
		}
		if other.SourceAccount == i.SourceAccount && other.SourceRef == i.SourceRef &&
			strings.EqualFold(other.Person, i.Person) && file.matches(other.Subject) {
			return true
		}
	}
	return false
}

// Settle returns the new state and whether the same transaction must persist a nudge.
func (c *Check) Settle(now time.Time, open []Item) (Item, bool) {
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
	if i.Bound() && c.Error == "" && i.applyAnswers(c.Messages, open, now) {
		i.State, i.ClosedAt, i.ClosedReason = stateDone, &now, "message:"+i.AnswerMessageID
		return i, false
	}
	if !snoozed && i.DueAt == nil || i.NudgedGeneration >= i.DeadlineGeneration {
		return i, false
	}
	i.NudgedGeneration = i.DeadlineGeneration
	return i, true
}
