package followups

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Turn struct {
	SessionID, TurnID, Operator, Reply string
	At                                 time.Time
}
type Candidate struct {
	Speaker       string `json:"speaker"`
	Kind          string `json:"kind"`
	Owner         string `json:"owner"`
	Title         string `json:"title"`
	Quote         string `json:"quote"`
	DateQuote     string `json:"date_quote"`
	Person        string `json:"person"`
	Subject       string `json:"subject"`
	SourceTool    string `json:"source_tool"`
	SourceAccount string `json:"source_account"`
	SourceRef     string `json:"source_ref"`
}

var (
	promise = regexp.MustCompile(
		`(?i)\b(i will|i['’]ll|we will|we['’]ll|i promise|i commit to|vou|vamos|prometo|enviarei|farei)\s+\S+`,
	)
	waiting = regexp.MustCompile(
		`(?i)\b((waiting|wait|looking) for|expect(ing)?|await(ing)?|aguard(o|ando)|esper(o|ando))\s+\S+`,
	)
	wish     = regexp.MustCompile(`(?i)\b(maybe|wish|might|perhaps|talvez|gostaria|quem sabe|if|se)\b`)
	reported = regexp.MustCompile(`(?i)\b(said|wrote|says|quoted|disse|escreveu)\b`)
	purpose  = regexp.MustCompile(
		`(?i)\s+(?:to (?:ask|see|check|find out) if|para (?:ver|saber|perguntar|checar) se)\b`,
	)
	emailSource = regexp.MustCompile(`(?i)\b(?:from|in|no|do) (?:the |an |um )?e-?mail\b`)
)

func (s *Service) Accept(ctx context.Context, instanceID string, turn Turn, c Candidate) (Item, error) {
	item, err := accept(instanceID, turn, c)
	if err != nil {
		return Item{}, err
	}
	return s.insert(ctx, item)
}
func accept(instanceID string, t Turn, c Candidate) (Item, error) {
	text := t.Operator
	if c.Speaker == "agent" {
		text = t.Reply
	} else if c.Speaker != ownerPerson {
		return Item{}, ErrInvalid
	}
	if t.SessionID == "" || t.TurnID == "" || t.At.IsZero() || strings.TrimSpace(c.Title) == "" {
		return Item{}, ErrInvalid
	}
	quote := strings.TrimSpace(c.Quote)
	if quote == "" || len(quote) > 4096 || !strings.Contains(text, quote) {
		return Item{}, ErrQuoteMissing
	}
	if !directStatement(text, quote) {
		return Item{}, ErrInvalid
	}
	if !c.matchesQuote(quote) {
		return Item{}, ErrInvalid
	}
	item := Item{
		InstanceID:      instanceID,
		Origin:          "conversation",
		EvidenceAfter:   new(t.At),
		Kind:            c.Kind,
		Owner:           c.Owner,
		Title:           strings.TrimSpace(c.Title),
		Quote:           quote,
		SourceAnchor:    c.sourceAnchor(text, quote),
		QuoteDigest:     fmt.Sprintf("%x", sha256.Sum256([]byte(quote))),
		Person:          c.Person,
		Subject:         c.Subject,
		SourceSessionID: t.SessionID,
		SourceTurnID:    t.TurnID,
		SourceTool:      c.SourceTool,
		SourceAccount:   c.SourceAccount,
		SourceRef:       c.SourceRef,
		Timezone:        namedTimezone(t.At.Location().String()),
	}
	if err := item.setDeadline(t.At, c.DateQuote); err != nil {
		return Item{}, err
	}
	return item, nil
}

// The speaker and the start of the promise survive a change in quote boundaries.
func (c Candidate) sourceAnchor(text, quote string) string {
	pattern := promise
	if c.Kind == kindReply {
		pattern = waiting
	}
	start := pattern.FindStringIndex(quote)
	if start == nil {
		return ""
	}
	return c.Speaker + ":" + strconv.Itoa(strings.Index(text, quote)+start[0])
}

func (c Candidate) matchesQuote(quote string) bool {
	switch c.Kind {
	case kindCommitment:
		return c.Owner == c.Speaker && promise.MatchString(quote)
	case kindReply:
		return c.Owner == "third_party" && waiting.MatchString(quote) && strings.TrimSpace(c.Person) != "" &&
			strings.TrimSpace(c.Subject) != ""
	default:
		return false
	}
}

func directStatement(text, quote string) bool {
	before, _, _ := strings.Cut(text, quote)
	prefix := strings.TrimSpace(before[strings.LastIndexAny(before, "\n.!?")+1:])
	if !isDirectClause(prefix) || emailSource.MatchString(prefix) || strings.ContainsAny(prefix, ">:\"“”\x60") {
		return false
	}
	if strings.ContainsAny(quote, "\n\"“”\x60") || strings.HasPrefix(quote, ">") ||
		strings.Count(before, "\x60\x60\x60")%2 != 0 {
		return false
	}
	if at := purpose.FindStringIndex(quote); at != nil {
		main := quote[:at[0]]
		if promise.MatchString(main) || waiting.MatchString(main) {
			return isDirectClause(main)
		}
	}
	return isDirectClause(quote)
}

func isDirectClause(text string) bool {
	return !wish.MatchString(text) && !reported.MatchString(text)
}
