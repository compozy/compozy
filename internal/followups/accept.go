package followups

import (
	"cmp"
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
	// InputTurnID is the turn that recorded Operator. A quota replay answers the input of an earlier turn.
	InputTurnID string
	At          time.Time
}
type Candidate struct {
	Expects       string `json:"expects"`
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
		`(?i)\b(i will|i['’]ll|we will|we['’]ll|i promise|i commit to|i(?: am|[’']m) going to|te mando|envio|vou|vamos|prometo|enviarei|farei)\s+\S+`,
	)
	waiting = regexp.MustCompile(
		`(?i)\b((waiting|wait|looking) for|expect(ing)?|await(ing)?|aguard(o|ando)|esper(o|ando))\s+\S+`,
	)
	nonPromise = regexp.MustCompile(
		`(?i)\b(will not|won['’]t|not going to|não vou|nao vou|would like|hope|want to|queria)\b`,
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
	// The refused turn can have the same person quote already, so that quote keeps the turn of the input.
	text, sourceTurnID := t.Operator, cmp.Or(t.InputTurnID, t.TurnID)
	if c.Speaker == "agent" {
		text, sourceTurnID = t.Reply, t.TurnID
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
	if !validExpectation(c.Expects) {
		c.Expects = kindReply
	}
	item := Item{
		Expects:         c.Expects,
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
		SourceTurnID:    sourceTurnID,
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
	offset := strings.Index(text, quote)
	if start != nil {
		offset += start[0]
	}
	return c.Speaker + ":" + strconv.Itoa(offset)
}

func (c Candidate) matchesQuote(quote string) bool {
	switch c.Kind {
	case kindCommitment:
		return c.Owner == c.Speaker && (promise.MatchString(quote) || !waiting.MatchString(quote))
	case kindReply:
		return c.Owner == "third_party" && strings.TrimSpace(c.Person) != "" &&
			strings.TrimSpace(c.Subject) != ""
	default:
		return false
	}
}

func directStatement(text, quote string) bool {
	before, _, _ := strings.Cut(text, quote)
	prefix := strings.TrimSpace(before[strings.LastIndexAny(before, "\n.!?")+1:])
	if !isDirectClause(prefix) || emailSource.MatchString(prefix) ||
		strings.Contains(quote, "\n") || strings.HasSuffix(strings.TrimSpace(quote), "?") {
		return false
	}
	line := strings.TrimSpace(before[strings.LastIndex(before, "\n")+1:])
	if strings.HasPrefix(line+quote, ">") || strings.HasPrefix(line+quote, "~~~") ||
		strings.Count(before, "~~~")%2 != 0 || strings.Count(before, "\x60\x60\x60")%2 != 0 {
		return false
	}
	// Inline titles and file names are valid. Reject a quotation of the entire statement.
	if quotedStatement(line, quote) {
		return false
	}
	if at := purpose.FindStringIndex(quote); at != nil {
		return isDirectClause(quote[:at[0]])
	}
	return isDirectClause(quote)
}

func quotedStatement(line, quote string) bool {
	return strings.ContainsAny(quote[:1], ">\x60\"'") || strings.HasPrefix(quote, "“") ||
		strings.HasPrefix(quote, "‘") || strings.HasSuffix(line, "'") ||
		strings.Count(line, "\"")%2 != 0 || strings.Count(line, "\x60")%2 != 0 ||
		strings.Count(line, "“") > strings.Count(line, "”") || strings.HasSuffix(line, "‘")
}

func isDirectClause(text string) bool {
	return !wish.MatchString(text) && !reported.MatchString(text) && !nonPromise.MatchString(text)
}
