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
	veto              bool
}

func (i Item) evaluate(p *Proof, open []Item) answer {
	text, ok := p.messageText()
	a := answer{id: p.ID, at: p.Timestamp, text: diagnostics.RedactAndBound(text, 500), verdict: unclear}
	switch i.Expects {
	case Approval:
		a.unreadable = !ok
		if ok && !forwarded.MatchString(p.Subject) {
			complete := len(p.Truncated) == 0 || p.Truncated.Kind() == 'f'
			if complete && len(text) <= 8192 {
				a.verdict = i.approvalVerdict(originalText(text), p.Timestamp, open)
			} else {
				// Partial evidence cannot approve or leave a possible withdrawal unanswered.
				a.veto = i.hasRefusal(originalText(text), open)
			}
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
func (i *Item) applyAnswers(messages []Proof, open []Item, now time.Time) bool {
	seen := make(map[string]bool)
	var matches []*Proof
	for index := range messages {
		p := &messages[index]
		if i.Expects == Approval && p.Timestamp.After(now) {
			continue
		}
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
		if last.verdict == accepted || last.verdict == refused || last.veto {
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
	forwarded   = regexp.MustCompile(`(?i)^\s*(?:fw|fwd|enc):`)
	replyHeader = regexp.MustCompile(`(?i)^(?:on .+ wrote:|em .+ escreveu:|(?:from|de):\s+.+|` +
		`[- ]+(?:original message|mensagem original)[- ]+)$`)
	greeting = regexp.MustCompile(`^(?:hi|hello|hey|good morning|good afternoon|good evening|` +
		`oi|olá|ola|bom dia|boa tarde|boa noite)(?:[ ,.!]+|$)`)
	thanks = regexp.MustCompile(
		`(?:^|[, .!]+)(?:thanks|thank you|many thanks|obrigad[oa]|muito obrigad[oa]|valeu)$`,
	)
	quotedText = regexp.MustCompile(`"[^"]*"|“[^”]*”|«[^»]*»|‘[^’]*’|\B'[^']*'\B`)
	refusal    = regexp.MustCompile(`(?:^|[^\pL\pN])(?:no|not|never|reject(?:ed)?|declined|denied|withdraw(?:n)?|` +
		`revoked?|cancel(?:led)?|hold off|stop|don['’]t|cannot|can['’]t|do not|take it back|disregard|não|nao|nunca|` +
		`recusad[oa]|reprovad[oa]|rejeitad[oa]|negad[oa]|retiro|revogo|revogad[oa]|cancelad[oa]|` +
		`desconsidere|cancelo|suspendo|pare)(?:$|[^\pL\pN])`)
	condition = regexp.MustCompile(`(?:^|[ ,.:])(?:if|unless|provided|except|only|subject to|se|caso|` +
		`desde que|somente|exceto|apenas)(?:$|[ ,.:])`)
	approvalSentence = regexp.MustCompile(
		`^(?:yes,? |sim,? )?(?:(?:it's |it is )?approved(?: by me| on my end| as is)?|` +
			`(?:i|we) approve(?: it| this)?|you have my approval|i give my approval|go ahead|please proceed|` +
			`you can proceed|(?:está )?aprovad[oa](?: por mim| sem ressalvas)?|(?:eu )?aprovo(?: isso)?|` +
			`aprovamos|(?:você )?tem minha aprovação|pode seguir|pode prosseguir|autorizo)$`,
	)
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

func (i Item) hasRefusal(s string, open []Item) bool {
	own := strings.TrimSpace(quotedText.ReplaceAllString(s, " "))
	return refusal.MatchString(own) && !i.refusesOther(own, open)
}

func (i Item) approvalVerdict(s string, at time.Time, open []Item) string {
	response, named := i.approvalResponse(s, open)
	if i.hasRefusal(response, open) {
		return refused
	}
	if s == "" || strings.ContainsAny(s, "?？؟“”«»\"") || condition.MatchString(s) {
		return unclear
	}
	if named && approvalSentence.MatchString(response) {
		return accepted
	}
	if !approvalSentence.MatchString(s) || slices.ContainsFunc(open, i.ApprovalPeer) ||
		i.NameRequiredUntil != nil && at.UnixMilli() <= i.NameRequiredUntil.UnixMilli() {
		return unclear
	}
	return accepted
}

// Ignore a refusal only when a distinct subject introduces it explicitly.
func (i Item) refusesOther(s string, open []Item) bool {
	subject := normalizedSubject(i.Subject)
	for _, peer := range open {
		if !i.ApprovalPeer(peer) {
			continue
		}
		name := normalizedSubject(peer.Subject)
		if name == "" || name == subject {
			continue
		}
		rest, ok := strings.CutPrefix(s, name)
		if !ok || strings.TrimLeft(rest, " ,:-–—") == rest {
			continue
		}
		switch strings.TrimLeft(rest, " ,:-–—") {
		case "not approved", "rejected", "declined", "não aprovado", "não aprovada", "reprovado", "reprovada":
			return true
		}
	}
	return false
}

func normalizedSubject(subject string) string {
	return strings.ToLower(strings.Join(strings.Fields(subject), " "))
}

// Only a unique subject can remove words such as "No" in "Go/No-Go" from the answer.
func (i Item) approvalResponse(s string, open []Item) (string, bool) {
	response, named := splitApprovalSubject(s, normalizedSubject(i.Subject))
	if !named {
		return s, false
	}
	for _, other := range open {
		if !i.ApprovalPeer(other) {
			continue
		}
		if _, matches := splitApprovalSubject(s, normalizedSubject(other.Subject)); matches {
			return s, false
		}
	}
	return response, true
}

func splitApprovalSubject(s, subject string) (string, bool) {
	// A bare negation in "not approved" must never become a subject.
	if subject == "" || refusal.FindString(subject) == subject {
		return s, false
	}
	const punctuation = " ,:.-!–—"
	if rest, ok := strings.CutPrefix(s, subject); ok && strings.TrimLeft(rest, punctuation) != rest {
		rest = strings.TrimLeft(rest, punctuation)
		return strings.TrimPrefix(rest, "is "), true
	}
	rest, ok := strings.CutSuffix(s, subject)
	if !ok || strings.TrimRight(rest, punctuation) == rest {
		return s, false
	}
	rest = strings.TrimRight(rest, punctuation)
	for _, article := range []string{" the", " o", " a"} {
		if prefix, ok := strings.CutSuffix(rest, article); ok {
			switch prefix {
			case "i approve", "we approve", "aprovo", "eu aprovo", "aprovamos":
				return prefix, true
			}
		}
	}
	return rest, true
}
