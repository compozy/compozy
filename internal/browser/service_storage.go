package browser

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

func (m *Manager) storage(ctx context.Context, a Actor) (*workspacedb.DB, string, error) {
	if m.cfg.Database == nil {
		return nil, "", denied()
	}
	db, err := m.cfg.Database(ctx, WorkspaceStorageID(a.ProfileID, a.WorkspaceID))
	if err != nil {
		return nil, "", err
	}
	return db, filepath.Dir(db.Path()), nil
}

func (m *Manager) writeTab(
	ctx context.Context,
	t *liveTab,
	info *TabSnapshot,
	failed bool,
	reason tabSave,
	position *PagePosition,
) error {
	create := reason == saveNewTab || reason == saveOpeningTab
	q, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(info.Viewport)
	if err != nil {
		return err
	}
	row := workspacedb.BrowserTab{
		ID:                    t.id,
		CreatedAt:             t.createdAfter + 1,
		ProfileID:             t.owner.ProfileID,
		BrowserProfile:        info.BrowserProfile,
		CreatorKind:           string(t.owner.Kind),
		CreatorID:             t.owner.ID,
		OwnerLoopRunID:        t.owner.LoopRunID,
		TaintedSecretRefsJSON: "[]",
		LastURL:               info.URL,
		PositionJSON:          position.encode(),
		LastURLFailed:         failed,
		RequestedRuntime:      string(t.requestedRuntime),
		Title:                 info.Title,
		ViewportJSON:          string(raw),
		Zoom:                  info.Zoom,
		ColorScheme:           info.ColorScheme,
	}
	row.Life, row.FaviconURL = info.Life, info.FaviconURL
	if create {
		placementOf(t.anchor, info).store(&row)
		row.OpenerTabID = info.OpenerTabID
		row.ShelvedAt = sql.NullInt64{Int64: t.shelvedAt, Valid: t.shelvedAt != 0}
		if info.Origin != nil {
			row.CreatorID, row.OwnerSessionID = info.Origin.CreatorID, info.Origin.SessionID
			row.CreatorKind = string(info.Origin.CreatorKind)
			row.Background = info.Origin.Background
			row.Autonomous = t.owner.LoopRunID != ""
		}
		if err := t.loginInsert(&row); err != nil {
			return err
		}
	}
	visited := time.Now().UnixMilli()
	if err := q.SaveBrowserTab(ctx, row, create); err != nil {
		return err
	}
	if !failed && reason != saveDisplay && reason != saveOpeningTab {
		m.recordTabVisit(ctx, t, info, &row, reason, visited)
	}
	return nil
}

func (m *Manager) recordTabVisit(
	ctx context.Context, t *liveTab, info *TabSnapshot, row *workspacedb.BrowserTab, reason tabSave, visited int64,
) {
	catalog := m.cfg.Runtime.Catalog
	if catalog == nil || t.driver == nil || info.VaultTainted || info.Control.LoginReqID != "" {
		return
	}
	url := journalLocation(info.URL, t.values)
	if url == "" || url == blankURL {
		return
	}
	visit := browserdata.BrowserVisit{
		URL:       url,
		Title:     capChars(t.values.Scrub(info.Title), 160),
		VisitedAt: visited,
	}
	save := catalog.RecordVisit
	if reason == saveTitle {
		save = catalog.UpdateVisitTitle
	}
	if err := save(ctx, row.ProfileID, row.BrowserProfile, t.profileGeneration, visit); err != nil {
		slog.WarnContext(ctx, "Cannot save the recent browser visit.", "profile_id", row.ProfileID,
			"cause", diagnostics.FailureReason(err))
	}
}

func (m *Manager) markClosed(ctx context.Context, a Actor, id string) error {
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	return q.CloseBrowserTab(ctx, a.ProfileID, id)
}

// ReconcileWorkspace indexes open tabs without starting Chromium. A CLI tab may never have had a window.
func (m *Manager) ReconcileWorkspace(
	ctx context.Context,
	a Actor,
	windowIDs func() (map[string]bool, error),
	liveRun func(string) (bool, error),
) error {
	gate := &m.cfg.Runtime.state.gate
	if err := gate.RLock(ctx); err != nil {
		return err
	}
	defer gate.RUnlock()
	defer m.beginIndex(a)()
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	if m.cfg.Journal != nil {
		m.cfg.Journal.Watch(a)
	}
	if err := m.recoverLogin(ctx, a); err != nil {
		slog.WarnContext(ctx, "Cannot recover browser login requests", "workspace_id", a.WorkspaceID,
			"profile_id", a.ProfileID, "error", err)
	}
	groups, err := q.ListBrowserTabGroups(ctx, a.ProfileID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.historyLocked(actorScope(a)).load(groups)
	m.mu.Unlock()
	rows, err := q.ListOpenBrowserTabs(ctx, a.ProfileID)
	if err != nil || len(rows) == 0 {
		return err
	}
	windows, readErr := windowIDs()
	var reconcileErr error
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return errors.Join(readErr, reconcileErr, err)
		}
		if err := m.reconcileTab(ctx, a, row, windows[row.ID], liveRun); err != nil {
			reconcileErr = errors.Join(reconcileErr, err)
		}
	}
	return errors.Join(readErr, reconcileErr)
}

func (m *Manager) discardRetiredTab(ctx context.Context, a Actor, id string) error {
	m.mu.Lock()
	if saved, ok := m.dormant[id]; ok && saved.profile == a.ProfileID && saved.workspace == a.WorkspaceID {
		delete(m.dormant, id)
	}
	m.mu.Unlock()
	return m.markClosed(ctx, a, id)
}

func (m *Manager) reconcileTabProfile(ctx context.Context, a Actor, r *workspacedb.BrowserTab) (bool, error) {
	profile, err := m.cfg.Runtime.Catalog.GetBrowserProfile(ctx, a.ProfileID, r.BrowserProfile)
	if errors.Is(err, sql.ErrNoRows) {
		pending := m.cfg.Runtime.ResetPending
		if pending != nil && pending(a.ProfileID, WorkspaceStorageID(a.ProfileID, a.WorkspaceID)) {
			return false, nil
		}
		return false, m.discardRetiredTab(ctx, a, r.ID)
	}
	if err == nil && profile.ClearedAt > 0 && r.CreatedAt <= profile.ClearedAt {
		return false, m.discardRetiredTab(ctx, a, r.ID)
	}
	if err != nil {
		return false, err
	}
	if profile.RequestedRuntime != "" && r.CreatedAt <= profile.RuntimeSwitchedAt &&
		r.RequestedRuntime != profile.RequestedRuntime {
		r.RequestedRuntime = profile.RequestedRuntime
		if err := m.storeTabRuntime(ctx, a, r.ID, r.BrowserProfile, r.RequestedRuntime, r.Life); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (m *Manager) reconcileTab(
	ctx context.Context,
	a Actor,
	r workspacedb.BrowserTab,
	visible bool,
	liveRun func(string) (bool, error),
) error {
	if m.cfg.Runtime.Catalog != nil {
		keep, err := m.reconcileTabProfile(ctx, a, &r)
		if err != nil || !keep {
			return err
		}
	}
	tracked := (r.Autonomous || r.Background) && r.OwnerLoopRunID != ""
	stopped := false
	if tracked && liveRun != nil {
		live, err := liveRun(r.OwnerLoopRunID)
		if err != nil {
			return err
		}
		stopped = !live
	}
	tab, err := dormantFromRow(a, r)
	if err != nil {
		return err
	}
	tab.request.Reveal = visible
	tab.closing = stopped
	m.mu.Lock()
	if m.tabs[r.ID] != nil || m.dormant[r.ID].closing {
		m.mu.Unlock()
		return nil
	}
	b := m.layoutLocked(actorScope(a), r.ID)
	k := groupID{r.HomeSessionID.String, rowCreator(r)}
	g := b.history[k]
	if r.Group.CreatorKey != "" {
		g = TabGroup{Key: r.Group.CreatorKey, Color: int(r.Group.Color), Order: int(r.Group.Seq)}
	}
	if g.Key == "" {
		g = b.choose(k)
	}
	b.history[k] = g
	tab.request.placement = placementFromRow(r, g)
	m.dormant[r.ID] = tab
	m.mu.Unlock()
	if stopped {
		return m.closeDormant(ctx, tab.systemActor(), r.ID, tab, CloseLoopCanceled)
	}
	return nil
}

// RestoreWorkspace opens requested windows through the same quota and guard checks as a new tab.
func (m *Manager) RestoreWorkspace(ctx context.Context, a Actor, windows, liveRuns map[string]bool) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	err := m.ReconcileWorkspace(
		ctx,
		a,
		func() (map[string]bool, error) { return windows, nil },
		func(id string) (bool, error) { return liveRuns[id], nil },
	)
	if err != nil {
		return err
	}
	for id := range windows {
		m.mu.Lock()
		d, ok := m.dormant[id]
		m.mu.Unlock()
		if ok && d.profile == a.ProfileID && d.workspace == a.WorkspaceID {
			if _, err := m.Get(ctx, a, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Manager) SaveScreenshot(ctx context.Context, a Actor, id string) (SaveScreenshotResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return SaveScreenshotResult{}, err
	}
	if t.profile.Ephemeral {
		return SaveScreenshotResult{}, failure(
			ErrorCodeIncognitoPersistenceDenied,
			"Private tabs cannot save screenshots.",
		)
	}
	data, page, err := t.capturePNG(ctx, captureSurface)
	if err != nil {
		return SaveScreenshotResult{}, err
	}
	result, err := m.storeMedia(ctx, a, id, "screenshot", "", "image/png", bytes.NewReader(data))
	if err != nil {
		return result, err
	}
	result.Title = t.values.Scrub(page.Title)
	result.URL = t.values.Scrub(page.URL)
	return result, nil
}

func (m *Manager) GetArtifact(ctx context.Context, a Actor, id string) (ArtifactHandle, error) {
	if err := m.authorize(ctx, a); err != nil {
		return ArtifactHandle{}, err
	}
	q, base, err := m.storage(ctx, a)
	if err != nil {
		return ArtifactHandle{}, err
	}
	row, err := q.GetBrowserArtifact(ctx, a.ProfileID, id)
	if err != nil {
		return ArtifactHandle{}, ArtifactOpenError(ctx, id, err)
	}
	rel, err := filepath.Rel(base, row.Path)
	if err != nil || !filepath.IsLocal(rel) || row.ExpiresAt <= time.Now().UnixMilli() {
		return ArtifactHandle{}, missingTab()
	}
	f, err := os.OpenInRoot(base, rel)
	if err != nil {
		return ArtifactHandle{}, ArtifactOpenError(ctx, id, err)
	}
	return ArtifactHandle{
		Filename: row.Filename,
		MIMEType: row.MIMEType,
		Digest:   row.Digest,
		Bytes:    row.Bytes,
		Body:     f,
	}, nil
}

// ArtifactOpenError gives direct reads and journal exports the same missing artifact response.
func ArtifactOpenError(ctx context.Context, id string, err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, os.ErrNotExist) {
		return missingTab()
	}
	if pathErr, ok := errors.AsType[*os.PathError](err); ok {
		err = pathErr.Err
	}
	slog.ErrorContext(ctx, "Cannot open the Browser artifact.", "artifact_id", id, "error", err)
	return fmt.Errorf("open browser artifact: %w", err)
}

// RestorableTabs reports open tabs and distinguishes closed pending links (false)
// from links whose owner has not saved the tab yet (absent).
func (m *Manager) RestorableTabs(
	ctx context.Context,
	a Actor,
	liveRun func(string) (bool, error),
	pending ...string,
) (map[string]bool, error) {
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return nil, err
	}
	// A window can mount while its guest is attaching, before the first save.
	// Read these IDs first so a concurrent commit cannot fall between both sets.
	candidates := make(map[string]string)
	m.mu.Lock()
	for id, t := range m.tabs {
		if t.same(a) && (t.attaching != nil || t.profile.Ephemeral && t.ready) {
			candidates[id] = t.owner.LoopRunID
		}
	}
	m.mu.Unlock()
	rows, err := q.ListOpenBrowserTabs(ctx, a.ProfileID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		candidates[r.ID] = r.OwnerLoopRunID
	}
	ids := make(map[string]bool, len(candidates))
	for id, runID := range candidates {
		if runID != "" {
			live, err := liveRun(runID)
			if err != nil {
				return nil, err
			}
			if !live {
				continue
			}
		}
		ids[id] = true
	}
	for _, id := range pending {
		if ids[id] {
			continue
		}
		if _, known := candidates[id]; known || m.wasClosed(a, id) {
			ids[id] = false
			continue
		}
		closed, err := pendingTabClosed(ctx, q, a.ProfileID, id)
		if err != nil {
			return nil, err
		}
		if closed {
			ids[id] = false
		}
	}
	return ids, nil
}

func pendingTabClosed(ctx context.Context, q *workspacedb.DB, profile, id string) (bool, error) {
	row, err := q.GetBrowserTab(ctx, profile, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("resolve pending browser tab: %w", err)
	}
	return row.Closed, nil
}

func dormantFromRow(a Actor, r workspacedb.BrowserTab) (dormantTab, error) {
	var v Viewport
	if err := json.Unmarshal([]byte(r.ViewportJSON), &v); err != nil {
		return dormantTab{}, err
	}
	tab := dormantTab{
		publicURL: dormantPublicURL(r.LastURL, r.LastURLFailed),
		activity:  time.UnixMilli(r.UpdatedAt),
		title:     r.Title,
		tainted:   r.VaultTainted,
		loopRunID: r.OwnerLoopRunID,
		profile:   a.ProfileID,
		workspace: a.WorkspaceID,
		request: OpenRequest{
			position:       decodePosition(r.PositionJSON, r.LastURL),
			Runtime:        RuntimeKind(r.RequestedRuntime),
			origin:         originOf(r),
			BrowserProfile: r.BrowserProfile, URL: r.LastURL, Viewport: v,
			zoom: r.Zoom, colorScheme: r.ColorScheme,
		},
	}

	g := TabGroup{Key: cmp.Or(r.Group.CreatorKey, rowCreator(r)), Color: int(r.Group.Color), Order: int(r.Group.Seq)}
	tab.request.placement = placementFromRow(r, g)
	return tab, nil
}
