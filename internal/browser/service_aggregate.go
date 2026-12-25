package browser

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Only the interactive catalog can enumerate projects. Mutations use the owner.
func (m *Manager) aggregate(ctx context.Context, a Actor, op string, raw []byte) (any, error) {
	if a.Kind != ActorHuman || a.WorkspaceID != "" || m.cfg.Runtime.WorkspaceIDs == nil {
		return nil, denied()
	}
	if err := m.authorizeProfile(ctx, a); err != nil {
		return nil, err
	}
	actors, err := m.aggregateOwners(ctx, a)
	if err != nil {
		return nil, err
	}
	switch op {
	case "all-list":
		var req ListRequest
		if err := decodeInput(raw, &req); err != nil {
			return nil, err
		}
		return m.aggregateTabs(ctx, actors, req)
	case "all-servers":
		var req ListRequest
		if err := decodeInput(raw, &req); err != nil {
			return nil, err
		}
		if req.Limit == 0 {
			req.Limit = 100
		}
		if req.Limit < 1 || req.Limit > 100 || len(req.Cursor) > 2048 {
			return nil, invalidAction()
		}
		rows, err := listOwnerDevServers(ctx, actors, m.cfg.Processes)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(rows, func(a, b DevServerInfo) int {
			return cmp.Or(
				strings.Compare(a.WorkspaceID, b.WorkspaceID),
				strings.Compare(a.SessionID, b.SessionID),
				strings.Compare(a.URL, b.URL),
			)
		})
		return serverPage(a.ProfileID, rows, req)
	}
	var req JournalListRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	if op == "all-journal-facets" {
		return m.aggregateFacets(ctx, actors, req)
	}
	return m.aggregateJournal(ctx, a.ProfileID, actors, req)
}

func (m *Manager) aggregateOwners(ctx context.Context, a Actor) ([]Actor, error) {
	owners, err := m.cfg.Runtime.WorkspaceIDs(ctx)
	if err != nil {
		return nil, err
	}
	slices.Sort(owners)
	actors := make([]Actor, 0, len(owners))
	for _, id := range slices.Compact(owners) {
		a.WorkspaceID = id
		if err := m.authorize(ctx, a); err != nil {
			if e, ok := errors.AsType[*Error](err); ok {
				switch e.Code {
				case ErrorCodeDisabled,
					ErrorCodePermissionDenied,
					ErrorCodeWorkspaceAccessDenied,
					ErrorCodeRemoteScopeDenied:
					continue
				}
			}
			return nil, err
		}
		actors = append(actors, a)
	}
	return actors, ctx.Err()
}

func serverPage(profile string, rows []DevServerInfo, r ListRequest) (map[string]any, error) {
	type position struct{ Profile, Owner, Session, URL string }
	key := func(row DevServerInfo) position { return position{profile, row.WorkspaceID, row.SessionID, row.URL} }
	rows = slices.CompactFunc(rows, func(a, b DevServerInfo) bool { return key(a) == key(b) })
	total := len(rows)
	if r.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(r.Cursor)
		var last position
		if err != nil || json.Unmarshal(raw, &last) != nil || last.Profile != profile || last.Owner == "" ||
			last.Session == "" ||
			last.URL == "" {
			return nil, invalidAction()
		}
		offset, _ := slices.BinarySearchFunc(rows, last, func(row DevServerInfo, p position) int {
			return cmp.Or(
				strings.Compare(row.WorkspaceID, p.Owner),
				strings.Compare(row.SessionID, p.Session),
				strings.Compare(row.URL, p.URL),
			)
		})
		if offset < len(rows) && key(rows[offset]) == last {
			offset++
		}
		rows = rows[offset:]
	}
	next := ""
	if len(rows) > r.Limit {
		rows = rows[:r.Limit]
		raw, err := json.Marshal(key(rows[len(rows)-1]))
		if err != nil {
			return nil, err
		}
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	return map[string]any{opServers: rows, "total": total, "next_cursor": next}, nil
}

func (m *Manager) aggregateTabs(ctx context.Context, owners []Actor, r ListRequest) (TabPage, error) {
	out := TabPage{Tabs: []TabSnapshot{}, Catalog: m.catalogCursor()}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if r.Limit < 1 || r.Limit > 100 {
		return out, invalidAction()
	}
	more := false
	for _, owner := range owners {
		page, err := m.List(ctx, owner, r)
		if err != nil {
			return TabPage{}, err
		}
		out.Awake += page.Awake
		out.AgentsActive += page.AgentsActive
		out.Audible += page.Audible
		out.Total += page.Total
		out.PendingLogins += page.PendingLogins
		out.Tabs = append(out.Tabs, page.Tabs...)
		slices.SortFunc(out.Tabs, func(a, b TabSnapshot) int { return strings.Compare(a.TabID, b.TabID) })
		more = more || len(out.Tabs) > r.Limit || page.NextCursor != ""
		out.Tabs = out.Tabs[:min(len(out.Tabs), r.Limit)]
	}
	if more && len(out.Tabs) > 0 {
		out.NextCursor = out.Tabs[len(out.Tabs)-1].TabID
	}
	return out, ctx.Err()
}

type journalPosition struct {
	Time int64
	ID   string
	Hash [32]byte
}

func (m *Manager) aggregateJournal(
	ctx context.Context,
	profile string,
	owners []Actor,
	r JournalListRequest,
) (JournalPage, error) {
	page := JournalPage{Entries: []JournalEntry{}}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if r.Limit < 1 || r.Limit > 200 || len(r.Cursor) > 2048 {
		return page, invalidAction()
	}
	cursor := r.Cursor
	r.Cursor = ""
	raw, err := json.Marshal([]any{profile, r})
	if err != nil {
		return page, err
	}
	hash := sha256.Sum256(raw)
	if cursor != "" {
		var pos journalPosition
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(data, &pos) != nil || pos.Hash != hash || pos.ID == "" {
			return page, invalidAction()
		}
		r.BeforeID, r.BeforeTime = pos.ID, pos.Time
	}
	more := false
	for _, a := range owners {
		rows, err := m.ListJournal(ctx, a, r)
		if err != nil {
			return JournalPage{}, err
		}
		for _, row := range rows.Entries {
			row.WorkspaceID = a.WorkspaceID
			page.Entries = append(page.Entries, row)
		}
		slices.SortFunc(page.Entries, func(a, b JournalEntry) int {
			return cmp.Or(
				b.CreatedAt.Compare(a.CreatedAt),
				strings.Compare(b.ID, a.ID),
				strings.Compare(a.WorkspaceID, b.WorkspaceID),
			)
		})
		more = more || rows.NextCursor != "" || len(page.Entries) > r.Limit
		page.Entries = page.Entries[:min(len(page.Entries), r.Limit)]
	}
	if more && len(page.Entries) > 0 {
		last := page.Entries[len(page.Entries)-1]
		token, err := json.Marshal(journalPosition{last.CreatedAt.UnixMilli(), last.ID, hash})
		if err != nil {
			return page, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(token)
	}
	return page, ctx.Err()
}

func combineBrowserFacets(rows []JournalFacet, extra []JournalFacet) []JournalFacet {
	values := map[string]JournalFacet{}
	for _, row := range append(rows, extra...) {
		row.Count += values[row.Value].Count
		values[row.Value] = row
	}
	out := make([]JournalFacet, 0, len(values))
	for _, row := range values {
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b JournalFacet) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Value, b.Value))
	})
	return out
}

func (m *Manager) aggregateFacets(ctx context.Context, owners []Actor, r JournalListRequest) (JournalFacets, error) {
	out := JournalFacets{
		Tabs:     []JournalFacet{},
		Sessions: []JournalFacet{},
		Outcomes: []JournalFacet{},
		Kinds:    []JournalFacet{},
		Actors:   []JournalFacet{},
	}
	for _, a := range owners {
		if err := m.journalAccess(ctx, a, r.TabID); err != nil {
			return JournalFacets{}, err
		}
		rows, err := m.cfg.Journal.Facets(ctx, a, r)
		if err != nil {
			return JournalFacets{}, err
		}
		out.Tabs = combineBrowserFacets(out.Tabs, rows.Tabs)
		out.Sessions = combineBrowserFacets(out.Sessions, rows.Sessions)
		out.Outcomes = combineBrowserFacets(out.Outcomes, rows.Outcomes)
		for _, kind := range rows.Kinds {
			out.Total += kind.Count
		}
		out.Kinds = combineBrowserFacets(out.Kinds, rows.Kinds)
		out.Actors = combineBrowserFacets(out.Actors, rows.Actors)
	}
	return out, ctx.Err()
}
