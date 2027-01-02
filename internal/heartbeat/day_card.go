package heartbeat

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/agentinstance"
)

const (
	daySectionLimit = 20
	dayTitleLimit   = 200
	dayCardBytes    = 64 << 10
	pendingItem     = "pending"
)

type BriefingItem struct {
	Key         string `json:"key,omitempty"`
	Title       string `json:"title"`
	State       string `json:"state"`
	ResourceRef string `json:"resource_ref,omitempty"`
}

type Briefing struct {
	Quiet   bool                        `json:"quiet,omitzero"`
	Summary *agentinstance.CheckSummary `json:"summary"`
	Items   []BriefingItem              `json:"items,omitzero"`
}

func (b Briefing) validItems() bool {
	if len(b.Items) > daySectionLimit {
		return false
	}
	for _, i := range b.Items {
		if strings.TrimSpace(i.Title) == "" || utf8.RuneCountInString(i.Title) > dayTitleLimit ||
			len(i.ResourceRef) > 512 || len(i.Key) > 128 ||
			(i.State != pendingItem && i.State != "info" && i.State != "done") {
			return false
		}
	}
	return true
}

func dayKey(job, kind, value string) string {
	digest := sha256.Sum256([]byte(job + "\x00" + kind + "\x00" + value))
	return hex.EncodeToString(digest[:])
}

func normalizedTitle(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), " "))
}

func identifyItem(previous []agentinstance.DayCardItem, job string, item BriefingItem,
	confirmed map[string]bool,
) agentinstance.DayCardItem {
	out := agentinstance.DayCardItem{Title: strings.TrimSpace(item.Title), State: item.State}
	switch {
	case item.ResourceRef != "" && confirmed[item.ResourceRef]:
		out.Key = dayKey(job, "resource", item.ResourceRef)
		out.ResourceRef = item.ResourceRef
	default:
		for _, prior := range previous {
			if item.Key != "" && prior.Key == item.Key {
				out.Key, out.ResourceRef = prior.Key, prior.ResourceRef
				return out
			}
		}
		out.Key = dayKey(job, "title", normalizedTitle(out.Title))
	}
	return out
}

func (b Briefing) Section(card *agentinstance.DayCard, job string, confirmed map[string]bool,
	incomplete bool,
) agentinstance.DayCardSection {
	section := agentinstance.DayCardSection{JobID: job}
	for _, current := range card.Sections {
		if current.JobID == job {
			section = current
			break
		}
	}
	section.Incomplete = incomplete
	if incomplete || b.Summary == nil {
		return section
	}
	section.Quiet = b.Quiet
	section.Title, section.Body = b.Summary.Title, b.Summary.Body
	previous := section.Items
	section.Items = nil
	if b.Items != nil {
		section.Items = []agentinstance.DayCardItem{}
	}
	seen := make(map[string]bool)
	for _, input := range b.Items {
		item := identifyItem(previous, job, input, confirmed)
		if !seen[item.Key] {
			section.Items = append(section.Items, item)
			seen[item.Key] = true
		}
	}
	return section
}

func itemRank(item agentinstance.DayCardItem) int {
	switch item.State {
	case pendingItem:
		if !item.NewAt.IsZero() {
			return 0
		}
		return 1
	case "info":
		return 2
	default:
		return 3
	}
}

func markPending(next *agentinstance.DayCardSection, previous []agentinstance.DayCardItem,
	announced map[string]bool, now time.Time, revision int64) []string {
	next.Items = slices.Clone(next.Items)
	var keys []string
	if !next.Incomplete {
		for i, item := range next.Items {
			if item.State != pendingItem {
				continue
			}
			if !announced[item.Key] {
				keys = append(keys, item.Key)
				next.Items[i].NewAt = now
				next.Items[i].NewRevision = revision + 1
				continue
			}
			for _, old := range previous {
				if old.Key == item.Key {
					next.Items[i].NewAt = old.NewAt
					next.Items[i].NewRevision = old.NewRevision
					break
				}
			}
		}
	}
	slices.SortStableFunc(next.Items, func(a, b agentinstance.DayCardItem) int {
		if rank := cmp.Compare(itemRank(a), itemRank(b)); rank != 0 {
			return rank
		}
		return b.NewAt.Compare(a.NewAt)
	})
	return keys
}

// MergeDayCard returns the pending keys to remember even after their sections leave the bounded view.
func MergeDayCard(card agentinstance.DayCard, next agentinstance.DayCardSection,
	announced map[string]bool, now time.Time,
) (agentinstance.DayCard, []string, error) {
	card.Sections = slices.Clone(card.Sections)
	index := slices.IndexFunc(card.Sections, func(s agentinstance.DayCardSection) bool { return s.JobID == next.JobID })
	var prior agentinstance.DayCardSection
	if index >= 0 {
		prior = card.Sections[index]
	}
	keys := markPending(&next, prior.Items, announced, now, card.Revision)
	if index < 0 {
		card.Sections = append(card.Sections, next)
		index = len(card.Sections) - 1
	} else {
		card.Sections[index] = next
	}
	card.CheckedAt = now
	if prior.Title != next.Title || prior.Body != next.Body || prior.Incomplete != next.Incomplete ||
		prior.Quiet != next.Quiet || prior.JobID != next.JobID || !slices.Equal(prior.Items, next.Items) {
		card.UpdatedAt = now
	}
	if len(keys) > 0 ||
		card.Revision == 0 && !next.Incomplete && (len(next.Items) > 0 || next.Body != "" && next.Items == nil) {
		card.Revision++
	}
	for {
		raw, err := json.Marshal(card)
		if err != nil || len(raw) <= dayCardBytes {
			return card, keys, err
		}
		// Keep the current reading. The original reports retain the complete history.
		if len(card.Sections) == 1 {
			return card, nil, ErrTriageOutputInvalid
		}
		drop := 0
		if index == 0 {
			drop = 1
		} else {
			index--
		}
		card.Sections = slices.Delete(card.Sections, drop, drop+1)
	}
}
