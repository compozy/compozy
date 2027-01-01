package followups

import (
	"cmp"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	Approval         = "approval"
	ExpectedItem     = "item"
	AnswerUnreadable = "answer_unreadable"
	accepted         = "accepted"
	refused          = "refused"
	unclear          = "unclear"
)

func validExpectation(s string) bool {
	return s == kindReply || s == Approval || s == ExpectedItem
}

// ApprovalPeer includes snoozed waits. Without a thread, the exact subject identifies the conversation.
func (i Item) ApprovalPeer(other Item) bool {
	return other.ID != i.ID && other.InstanceID == i.InstanceID && other.Expects == Approval &&
		(other.State == stateOpen || other.State == stateSnoozed) &&
		other.SourceAccount == i.SourceAccount && strings.EqualFold(other.Person, i.Person) &&
		other.SourceRef == i.SourceRef && (i.SourceRef != "" || strings.EqualFold(i.Subject, other.Subject))
}

func (i Item) AnswerChanged(next Item) bool {
	return i.AnswerMessageID != next.AnswerMessageID || i.AnswerVerdict != next.AnswerVerdict ||
		i.AnswerText != next.AnswerText || (i.AnswerAt == nil) != (next.AnswerAt == nil) ||
		i.AnswerAt != nil && i.AnswerAt.UnixMilli() != next.AnswerAt.UnixMilli()
}

func (p *Proof) messageText() (string, bool) {
	var s string
	if p.Text.Kind() == '"' && json.Unmarshal(p.Text, &s) == nil {
		return s, true
	}
	if p.Body.Kind() == '"' && json.Unmarshal(p.Body, &s) == nil {
		return s, true
	}
	return "", false
}

type answer struct {
	id, text, verdict string
	at                time.Time
	unreadable        bool
}

func (i Item) evaluate(p *Proof, open []Item) answer {
	text, ok := p.messageText()
	a := answer{id: p.ID, at: p.Timestamp, text: diagnostics.RedactAndBound(text, 500), verdict: unclear}
	switch i.Expects {
	case Approval:
		a.unreadable = !ok
		if ok {
			a.verdict = i.approvalVerdict(text, p.Timestamp, open)
		}
	case ExpectedItem:
		if i.sentPromisedFile(*p, open) {
			a.verdict = accepted
		}
	case kindReply, "":
		a.verdict = accepted
	}
	return a
}

// Keep the last message for display, but an acknowledgement cannot cancel a decision.
func (i *Item) applyAnswers(messages []Proof, open []Item) bool {
	seen := make(map[string]bool)
	var matches []*Proof
	for index := range messages {
		p := &messages[index]
		if !seen[p.ID] && i.matches(*p, open) {
			seen[p.ID] = true
			matches = append(matches, p)
		}
	}
	slices.SortFunc(matches, func(a, b *Proof) int {
		return cmp.Or(a.Timestamp.Compare(b.Timestamp), strings.Compare(a.ID, b.ID))
	})
	var last, decision answer
	for _, p := range matches {
		if i.AnswerAt != nil && (p.Timestamp.UnixMilli() < i.AnswerAt.UnixMilli() ||
			p.Timestamp.UnixMilli() == i.AnswerAt.UnixMilli() && p.ID < i.AnswerMessageID) {
			continue
		}
		last = i.evaluate(p, open)
		if last.verdict == accepted || last.verdict == refused {
			decision = last
		}
	}
	if decision.verdict == accepted {
		last = decision
	}
	if last.id != "" {
		i.AnswerMessageID, i.AnswerAt, i.AnswerText, i.AnswerVerdict = last.id, &last.at, last.text, last.verdict
		if last.unreadable {
			i.LastCheckError = AnswerUnreadable
		}
	}
	return decision.verdict == accepted
}

var (
	replyHeader      = regexp.MustCompile(`(?i)^(?:on .+ wrote:|em .+ escreveu:|(?:from|de):\s+.+|[- ]+(?:original message|mensagem original)[- ]+)$`)
	greeting         = regexp.MustCompile(`^(?:hi|hello|hey|good morning|good afternoon|good evening|oi|olá|ola|bom dia|boa tarde|boa noite)(?:[ ,.!\n]+|$)`)
	thanks           = regexp.MustCompile(`(?:^|[, .!]+)(?:thanks|thank you|many thanks|obrigad[oa]|muito obrigad[oa]|valeu)$`)
	refusal          = regexp.MustCompile(`(?:^|[ ,.!:])(?:no|not|never|reject(?:ed)?|declined|withdraw(?:n)?|revoke[dt]?|cancel(?:led)?|hold off|stop|don't|do not|não|nao|nunca|recusad[oa]|reprovad[oa]|rejeitad[oa]|retiro|revogo|cancelad[oa]|cancelo|suspendo|pare)(?:$|[ ,.!:])`)
	approvalSentence = regexp.MustCompile(`^(?:yes,? |sim,? )?(?:approved(?: by me| on my end| as is)?|(?:i|we) approve(?: it| this)?|you have my approval|i give my approval|go ahead|please proceed|you can proceed|aprovad[oa](?: por mim| sem ressalvas)?|(?:eu )?aprovo(?: isso)?|aprovamos|minha aprovação|tem minha aprovação|pode seguir|pode prosseguir|autorizo)$`)
)

func originalText(text string) string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if replyHeader.MatchString(line) {
			break
		}
		if !strings.HasPrefix(line, ">") {
			lines = append(lines, line)
		}
	}
	s := strings.ToLower(strings.Join(strings.Fields(strings.Join(lines, " ")), " "))
	s = greeting.ReplaceAllString(s, "")
	return strings.TrimSpace(thanks.ReplaceAllString(strings.TrimRight(s, ".! "), ""))
}

func (i Item) approvalVerdict(text string, at time.Time, open []Item) string {
	if len(text) > 8192 {
		return unclear
	}
	s := originalText(text)
	if s == "" || strings.ContainsAny(s, "?？") {
		return unclear
	}
	if refusal.MatchString(s) {
		return refused
	}
	required := i.NameRequiredUntil != nil && at.UnixMilli() <= i.NameRequiredUntil.UnixMilli()
	subject := strings.ToLower(strings.Join(strings.Fields(i.Subject), " "))
	for _, other := range open {
		if !i.ApprovalPeer(other) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(other.Subject), subject) {
			return unclear
		}
		required = true
	}
	if !required && approvalSentence.MatchString(s) {
		return accepted
	}
	if subject == "" {
		return unclear
	}
	const punctuation = " ,:.-!–—"
	if rest, ok := strings.CutPrefix(s, subject); ok && strings.TrimLeft(rest, punctuation) != rest &&
		approvalSentence.MatchString(strings.TrimLeft(rest, punctuation)) {
		return accepted
	}
	if rest, ok := strings.CutSuffix(s, subject); ok && strings.TrimRight(rest, punctuation) != rest {
		rest = strings.TrimRight(rest, punctuation)
		if approvalSentence.MatchString(rest) {
			return accepted
		}
	}
	return unclear
}
