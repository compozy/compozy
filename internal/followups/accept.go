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
	wish        = regexp.MustCompile(`(?i)\b(maybe|wish|might|perhaps|talvez|gostaria|quem sabe|if|se)\b`)
	dateTail    = regexp.MustCompile(`(?i)^\s*(?:(?:at|às|as)\s+)?\d{1,2}(?::\d\d)?(?:\s*(?:am|pm))?\b`)
	reported    = regexp.MustCompile(`(?i)\b(said|wrote|says|email|quoted|disse|escreveu)\b`)
	datePattern = regexp.MustCompile(
		`(?i)^(today|tomorrow|hoje|amanhã|amanha|monday|tuesday|wednesday|thursday|friday|saturday|sunday|domingo|segunda|terça|quarta|quinta|sexta|sábado|\d{4}-\d{2}-\d{2})(?:-feira)?(?:[ t]+(?:(?:at|às|as) )?(\d{1,2})(?:[:h](\d\d)?)? *(am|pm)?)?$`,
	)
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
	if !directStatement(text, quote) || wish.MatchString(quote) {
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
		Timezone:        t.At.Location().String(),
	}
	if c.DateQuote != "" {
		if !strings.Contains(quote, c.DateQuote) {
			return Item{}, ErrQuoteMissing
		}
		due, dateOnly, err := deadline(t.At, c.DateQuote)
		if err != nil {
			return Item{}, err
		}
		_, remaining, _ := strings.Cut(quote, c.DateQuote)
		if dateOnly && dateTail.MatchString(remaining) {
			return Item{}, ErrInvalid
		}
		item.DueAt, item.DueDateOnly = &due, dateOnly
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
	return !strings.ContainsAny(prefix, ">:\"“”\x60") && !strings.ContainsAny(quote, "\n\"“”\x60") &&
		!strings.HasPrefix(
			quote,
			">",
		) && !reported.MatchString(prefix) && !wish.MatchString(prefix) && strings.Count(before, "\x60\x60\x60")%2 == 0
}
func deadlineDate(now time.Time, dayText string) (time.Time, error) {
	date := now
	switch dayText {
	case "tomorrow", "amanhã", "amanha":
		date = now.AddDate(0, 0, 1)
	case "today", "hoje":
	default:
		if strings.Contains(dayText, "-") {
			parsed, err := time.ParseInLocation(time.DateOnly, dayText, now.Location())
			if err != nil {
				return time.Time{}, ErrInvalid
			}
			date = parsed
		} else {
			days := []string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}
			for i, day := range days {
				if dayText == day || strings.EqualFold(dayText, time.Weekday(i).String()) {
					offset := (i - int(now.Weekday()) + 7) % 7
					if offset == 0 {
						offset = 7
					}
					date = now.AddDate(0, 0, offset)
					break
				}
			}
		}
	}
	return date, nil
}

func deadline(now time.Time, literal string) (time.Time, bool, error) {
	parts := datePattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(literal)))
	if parts == nil {
		return time.Time{}, false, ErrInvalid
	}
	date, err := deadlineDate(now, parts[1])
	if err != nil {
		return time.Time{}, false, err
	}
	hour, minute := 0, 0
	if parts[2] != "" {
		hour, err = strconv.Atoi(parts[2])
		if err != nil {
			return time.Time{}, false, ErrInvalid
		}
	}
	if parts[3] != "" {
		minute, err = strconv.Atoi(parts[3])
		if err != nil {
			return time.Time{}, false, ErrInvalid
		}
	}
	if parts[4] != "" {
		if hour < 1 || hour > 12 {
			return time.Time{}, false, ErrInvalid
		}
		hour %= 12
		if parts[4] == "pm" {
			hour += 12
		}
	}
	due := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, now.Location())
	if due.Hour() != hour || due.Minute() != minute ||
		due.Before(now) && (parts[2] != "" || date.Year() != now.Year() || date.YearDay() != now.YearDay()) {
		return time.Time{}, false, ErrInvalid
	}
	return due, parts[2] == "", nil
}
