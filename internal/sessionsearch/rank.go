package sessionsearch

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	operatorWeight = 1.35
	agentWeight    = 1.0
	otherWeight    = 0.6

	recencyHalfLife = 30 * 24 * time.Hour
	recencyFloor    = 0.25

	// The distance between two levels is larger than any score inside a level.
	wholeWordScore = 100
	phraseScore    = 200

	titleScore       = 1000
	titlePrefixScore = 2000
	titleExactScore  = 3000
	// titleTimeScale keeps the activity time below one point.
	titleTimeScale = 1e13

	// phraseCharacters is the shortest text that the full-text index can find.
	phraseCharacters = 3
)

// matcher compares folded text with the terms of one query.
type matcher struct {
	needles []string
	// phrase is the complete query. It is empty for one word, which has no order to keep.
	phrase string
	// longest is the character count of the longest needle.
	longest int
}

func newMatcher(terms []searchtext.Term) matcher {
	var match matcher
	texts := make([]string, 0, len(terms))
	for _, term := range terms {
		needle := searchtext.MatchKey(term.Text)
		match.needles = append(match.needles, needle)
		match.longest = max(match.longest, utf8.RuneCountInString(needle))
		texts = append(texts, needle)
	}
	if joined := strings.Join(texts, " "); strings.Contains(joined, " ") {
		match.phrase = joined
	}
	return match
}

// indexPhrases returns the needles that the full-text index can find.
func (m *matcher) indexPhrases() []string {
	var phrases []string
	for _, needle := range m.needles {
		if utf8.RuneCountInString(needle) >= phraseCharacters {
			phrases = append(phrases, needle)
		}
	}
	return phrases
}

// score rates one message, and returns false when a word is not in it.
func (m *matcher) score(content string, author searchdb.Author, age time.Duration) (float64, bool) {
	if len(m.needles) == 0 {
		return 0, false
	}
	return m.scoreKey(searchtext.MatchKey(content), author, age)
}

// scoreKey is score for a text that is folded already. The matcher must have a word.
func (m *matcher) scoreKey(key string, author searchdb.Author, age time.Duration) (float64, bool) {
	matches, whole := 0, true
	for _, needle := range m.needles {
		count, isWord := occurrences(key, needle)
		if count == 0 {
			return 0, false
		}
		matches += count
		whole = whole && isWord
	}
	level := 0.0
	switch {
	case m.phrase != "" && strings.Contains(key, m.phrase):
		level = phraseScore
	case whole:
		level = wholeWordScore
	}
	return level + (1+math.Log2(1+float64(matches)))*authorWeight(author)*recency(age), true
}

// occurrences counts needle in key, and tells if one of them is a complete word.
func occurrences(key, needle string) (count int, isWord bool) {
	for at := 0; ; {
		next := strings.Index(key[at:], needle)
		if next < 0 {
			return count, isWord
		}
		start := at + next
		at = start + len(needle)
		count++
		if !isWord {
			before, _ := utf8.DecodeLastRuneInString(key[:start])
			after, _ := utf8.DecodeRuneInString(key[at:])
			isWord = !inWord(before) && !inWord(after)
		}
	}
}

func inWord(char rune) bool {
	return char != utf8.RuneError && (unicode.IsLetter(char) || unicode.IsDigit(char) || unicode.IsMark(char))
}

func authorWeight(author searchdb.Author) float64 {
	switch author {
	case searchdb.AuthorOperator:
		return operatorWeight
	case searchdb.AuthorAgent:
		return agentWeight
	default:
		return otherWeight
	}
}

func recency(age time.Duration) float64 {
	return max(recencyFloor, math.Exp2(-float64(max(0, age))/float64(recencyHalfLife)))
}

// scoredMessage is one message that matches. Its text stays in the database.
type scoredMessage struct {
	id         int64
	sessionID  string
	occurredAt int64
	score      float64
}

func (m *scoredMessage) compare(other *scoredMessage) int {
	return cmp.Or(
		cmp.Compare(other.score, m.score),
		cmp.Compare(other.occurredAt, m.occurredAt),
		cmp.Compare(other.id, m.id),
	)
}

// messageGroup is every matching message under one top-level session.
type messageGroup struct {
	rootID string
	best   scoredMessage
	// own is the best message of the top-level session itself. It is nil when only children match.
	own   *scoredMessage
	count int
}

// titleMessage returns the message for a title row. The row names the top-level session, so a message
// of that session comes before a better one of a child.
func (g *messageGroup) titleMessage() *scoredMessage {
	if g.own != nil {
		return g.own
	}
	return &g.best
}

// groupMessages makes one group for each top-level session, best first. refs has only the sessions
// that can appear, so a message of another session gives no row and no count.
func groupMessages(messages []scoredMessage, refs map[string]*SessionRef) []messageGroup {
	capacity := min(len(refs), len(messages))
	positions := make(map[string]int, capacity)
	groups := make([]messageGroup, 0, capacity)
	for index := range messages {
		message := &messages[index]
		ref, ok := refs[message.sessionID]
		if !ok {
			continue
		}
		root := ref.RootID
		position, found := positions[root]
		if !found {
			position = len(groups)
			positions[root] = position
			groups = append(groups, messageGroup{rootID: root, best: *message})
		}
		group := &groups[position]
		group.count++
		if message.compare(&group.best) < 0 {
			group.best = *message
		}
		if message.sessionID == root && (group.own == nil || message.compare(group.own) < 0) {
			group.own = message
		}
	}
	slices.SortFunc(groups, func(a, b messageGroup) int { return a.best.compare(&b.best) })
	return groups
}

// rankTitles makes one row for each top-level session that matches by a title, best first.
func rankTitles(refs []SessionRef, terms []searchtext.Term) []SessionHit {
	type candidate struct {
		ref   *SessionRef
		score float64
	}
	if len(terms) == 0 {
		return nil
	}
	wanted := titleText(terms)
	best := make(map[string]candidate)
	for index := range refs {
		ref := &refs[index]
		if !ref.TitleMatch {
			continue
		}
		next := candidate{ref: ref, score: titleTier(ref.Title, wanted) + activityScore(ref.RootActivityAt)}
		current, found := best[ref.RootID]
		if !found || compareTitles(next.ref, next.score, current.ref, current.score) < 0 {
			best[ref.RootID] = next
		}
	}
	hits := make([]SessionHit, 0, len(best))
	for rootID, found := range best {
		hit := SessionHit{
			SessionID: rootID, Title: found.ref.RootTitle, Score: found.score,
			TitleSegments: searchtext.Segments(found.ref.RootTitle, terms, 0),
		}
		if found.ref.ID != rootID {
			hit.Child = &TitleChild{
				SessionID: found.ref.ID, AgentName: found.ref.AgentName,
				TitleSegments: searchtext.Segments(found.ref.Title, terms, 0),
			}
		}
		hits = append(hits, hit)
	}
	slices.SortFunc(hits, func(a, b SessionHit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.SessionID, a.SessionID))
	})
	return hits
}

// compareTitles prefers the top-level session itself, and then the better title of its children.
func compareTitles(a *SessionRef, aScore float64, b *SessionRef, bScore float64) int {
	if aRoot, bRoot := a.ID == a.RootID, b.ID == b.RootID; aRoot != bRoot {
		if aRoot {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(bScore, aScore), b.ActivityAt.Compare(a.ActivityAt), cmp.Compare(b.ID, a.ID))
}

func titleText(terms []searchtext.Term) string {
	texts := make([]string, len(terms))
	for index, term := range terms {
		texts[index] = searchtext.MatchKey(term.Text)
	}
	return strings.Join(texts, " ")
}

func titleTier(title, wanted string) float64 {
	key := searchtext.MatchKey(strings.TrimSpace(title))
	switch {
	case key == wanted:
		return titleExactScore
	case strings.HasPrefix(key, wanted):
		return titlePrefixScore
	default:
		return titleScore
	}
}

func activityScore(at time.Time) float64 {
	return max(0, float64(at.UnixMilli())/titleTimeScale)
}
