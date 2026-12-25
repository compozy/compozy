package speccycle

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type activityPage struct {
	entries []contracts.PanelLogEntry
	more    bool
}

// Reserve a namespace above epoch milliseconds while keeping continuations exact in JSON clients.
const activityCursorFlag = 1 << 52

func activityCursor(scope, id string) int64 {
	sum := sha256.Sum256([]byte(scope + "\x00" + id))
	return int64(binary.BigEndian.Uint64(sum[:8])&(activityCursorFlag-1)) | activityCursorFlag
}

func (p *provider) readActivityPage(
	ctx context.Context, host hostAPI, model *panelModel, limit int, after int64,
) (*activityPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	source := model.source
	binding := &source.Attachment
	var data activityData
	data.addTransitions(model)
	for _, id := range slices.Sorted(maps.Keys(source.Sessions)) {
		session := source.Sessions[id]
		if !session.Available {
			continue
		}
		entries, err := model.locale.readSessionActivity(ctx, host, binding.Workspace, &session)
		if err != nil {
			return nil, err
		}
		data.entries = append(data.entries, entries...)
	}
	scope := p.profile + "\x00" + binding.Workspace + "\x00" + binding.Session + "\x00" + binding.SpecDir
	return pageActivity(data.entries, scope, limit, after)
}

func (locale panelLanguage) readSessionActivity(
	ctx context.Context, host hostAPI, workspace string, facts *sessionFacts,
) ([]contracts.PanelLogEntry, error) {
	const batch = 200
	query := contracts.SessionEventsParams{
		WorkspaceID: workspace, SessionID: facts.ID, Forward: true, Limit: batch,
		Types: []string{eventStart, eventDone, eventError, eventStop},
	}
	var entries []contracts.PanelLogEntry
	for {
		var events []contracts.SessionEvent
		if err := host.Request(ctx, sdk.HostAPIMethodSessionsEvents, query, &events); err != nil {
			return nil, fmt.Errorf("read activity for %s: %w", facts.ID, err)
		}
		for i := range events {
			if entry, ok := locale.activityEntry(facts, &events[i]); ok {
				entries = append(entries, entry)
			}
		}
		if len(events) < batch {
			return entries, nil
		}
		next := events[len(events)-1].Sequence
		if next <= query.Offset {
			return nil, fmt.Errorf("activity continuation did not advance for %s", facts.ID)
		}
		query.Offset = next
	}
}

func pageActivity(entries []contracts.PanelLogEntry, scope string, limit int, after int64) (*activityPage, error) {
	slices.SortFunc(entries, compareActivity)
	if after >= activityCursorFlag {
		anchor := slices.IndexFunc(entries, func(entry contracts.PanelLogEntry) bool {
			return activityCursor(scope, entry.ID) == after
		})
		if anchor < 0 {
			return nil, sdk.NewInvalidParamsError("Use an activity continuation from this spec run", nil)
		}
		entries = entries[:anchor]
	} else if after > 0 {
		entries = slices.DeleteFunc(entries, func(entry contracts.PanelLogEntry) bool { return *entry.At <= after })
	}
	window := activityLimit(limit)
	page := &activityPage{entries: entries[max(0, len(entries)-window):], more: len(entries) > window}
	for i := range page.entries {
		entry := &page.entries[i]
		entry.ID = strconv.FormatInt(activityCursor(scope, entry.ID), 10)
	}
	return page, nil
}
