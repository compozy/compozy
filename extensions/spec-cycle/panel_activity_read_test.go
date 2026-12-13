package speccycle

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestSpecCycleActivityPaging(t *testing.T) {
	t.Parallel()
	t.Run("Should continue through source pages and shared timestamps without gaps", func(t *testing.T) {
		t.Parallel()
		at := time.UnixMilli(1765000000000)
		lead := "sess-owner"
		events := make([]contracts.SessionEvent, 205)
		for i := range events {
			events[i] = contracts.SessionEvent{Sequence: int64(i + 1), Timestamp: at, Type: eventStart}
		}
		host := &refreshHost{events: map[string][]contracts.SessionEvent{
			lead:         events,
			"sess-other": {{Sequence: 1, Timestamp: at, Type: eventDone}},
		}}
		source := samplePanelSnapshot()
		for _, id := range []string{lead, "sess-other"} {
			source.Sessions[id] = sessionFacts{ID: id, Label: id, Available: true}
		}
		model := derivePanel(&source)
		p := &provider{}
		var after int64
		var got []contracts.PanelLogEntry
		for _, size := range []int{120, 86} {
			page, err := p.readActivityPage(t.Context(), host, &model, 120, after)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.entries) != size || page.more != (size == 120) {
				t.Fatalf("page size = %d, more = %t", len(page.entries), page.more)
			}
			got = append(page.entries, got...)
			after, err = strconv.ParseInt(page.entries[0].ID, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		}
		seen := make(map[string]bool)
		for i, entry := range got {
			if seen[entry.ID] || *entry.At != at.UnixMilli() || (i == 0) != (entry.Thread == "sess-other") {
				t.Fatalf("unexpected entry at %d: %+v", i, entry)
			}
			seen[entry.ID] = true
		}
	})

	t.Run("Should show the newest live window in chronological order", func(t *testing.T) {
		t.Parallel()
		entries := []contracts.PanelLogEntry{{ID: "later", At: new(int64(3))}, {ID: "first", At: new(int64(1))},
			{ID: "middle", At: new(int64(2))}}
		window := recentActivity(entries, 2)
		if len(window) != 2 || window[0].ID != "middle" || window[1].ID != "later" {
			t.Fatalf("recent activity = %+v", window)
		}
	})

	t.Run("Should show open completed failed and stopped span outcomes", func(t *testing.T) {
		t.Parallel()
		at := time.UnixMilli(1765000000000)
		facts := sessionFacts{ID: "sess-owner", Working: true}
		for i, kind := range []string{eventStart, eventDone, eventStart, eventError, eventStart, eventStop, eventStart} {
			facts.Events = append(facts.Events, contracts.SessionEvent{
				Type: kind, Timestamp: at.Add(time.Duration(i) * time.Second),
			})
		}
		spans := activitySpans(facts)
		var tones []string
		for _, span := range spans {
			tones = append(tones, span.Tone)
		}
		if !slices.Equal(tones, []string{done, failed, stoppedTone, running}) ||
			spans[len(spans)-1].To != facts.Events[len(facts.Events)-1].Timestamp.UnixMilli() {
			t.Fatalf("span tones = %v, spans = %+v", tones, spans)
		}
	})
}
