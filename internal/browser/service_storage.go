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

func (m *Manager) writeTab(ctx context.Context, t *liveTab, info *TabSnapshot, failed bool, reason tabSave) error {
	create := reason == saveNewTab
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
		LastURLFailed:         failed,
		RequestedRuntime:      string(t.requestedRuntime),
		Title:                 info.Title,
		ViewportJSON:          string(raw),
		Zoom:                  info.Zoom,
		ColorScheme:           info.ColorScheme,
	}
	if create {
		if info.Origin != nil {
			row.CreatorKind = string(info.Origin.CreatorKind)
			row.Background = info.Origin.Background
			row.Autonomous = t.owner.LoopRunID != ""
		}
		if t.owner.Kind == ActorAgent {
			row.OwnerSessionID = t.owner.ID
		}
		if err := t.loginInsert(&row); err != nil {
			return err
		}
	}
	visited := time.Now().UnixMilli()
	if err := q.SaveBrowserTab(ctx, row, create); err != nil {
		return err
	}
	catalog := m.cfg.Runtime.Catalog
	if catalog != nil && reason != saveDisplay && !failed && !info.VaultTainted && info.Control.LoginReqID == "" {
		url := journalLocation(info.URL, t.values)
		if url != "" && url != blankURL {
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
				slog.WarnContext(ctx, "Cannot save the recent browser visit.", "profile_id", row.ProfileID)
			}
		}
	}
	return nil
}

func (m *Manager) markClosed(ctx context.Context, a Actor, id string) error {
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	return q.CloseBrowserTab(ctx, a.ProfileID, id)
}

type dormantTab struct {
	relayLost          bool
	idleEligible       bool
	activity           time.Time
	title              string
	publicURL          string
	tainted            bool
	closing            bool
	loopRunID          string
	profile, workspace string
	request            OpenRequest
}

// ReconcileWorkspace indexes open tabs without starting Chromium. A CLI tab may never have had a window.
func (m *Manager) ReconcileWorkspace(
	ctx context.Context,
	a Actor,
	windowIDs func() (map[string]bool, error),
	liveRun func(string) (bool, error),
) error {
	gate := &m.cfg.Runtime.state.gate
	gate.RLock()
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
		if err := m.reconcileTab(ctx, a, row, windows[row.ID], readErr == nil, liveRun); err != nil {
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
		if err := m.storeTabRuntime(ctx, a, r.ID, r.BrowserProfile, r.RequestedRuntime); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (m *Manager) reconcileTab(
	ctx context.Context,
	a Actor,
	r workspacedb.BrowserTab,
	visible, layoutComplete bool,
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
	creator := ActorKind(r.CreatorKind)
	if creator == "" {
		creator = ActorHuman
	}
	var v Viewport
	if err := json.Unmarshal([]byte(r.ViewportJSON), &v); err != nil {
		return err
	}
	tab := dormantTab{
		// A partial layout cannot establish that a tab has no window.
		idleEligible: layoutComplete && !visible && !tracked,
		closing:      stopped,
		publicURL:    dormantPublicURL(r.LastURL, r.LastURLFailed),
		activity:     time.UnixMilli(r.UpdatedAt),
		title:        r.Title,
		tainted:      r.VaultTainted,
		loopRunID:    r.OwnerLoopRunID,
		profile:      a.ProfileID,
		workspace:    a.WorkspaceID,
		request: OpenRequest{
			Runtime: RuntimeKind(r.RequestedRuntime),
			Reveal:  visible, origin: TabOrigin{CreatorKind: creator, Background: r.Background},
			BrowserProfile: r.BrowserProfile, URL: r.LastURL, Viewport: v,
			zoom: r.Zoom, colorScheme: r.ColorScheme,
		},
	}
	m.mu.Lock()
	if m.tabs[r.ID] != nil || m.dormant[r.ID].closing {
		m.mu.Unlock()
		return nil
	}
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
	var out SaveScreenshotResult
	err = t.control.Mutate(ctx, a, func(ctx context.Context, _ uint64) error {
		data, err := t.capture(ctx, 0)
		if err != nil {
			return err
		}
		out, err = m.storeMedia(ctx, a, id, "screenshot", "", "image/png", bytes.NewReader(data))
		return err
	})
	return out, err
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
	if errors.Is(err, sql.ErrNoRows) {
		return ArtifactHandle{}, missingTab()
	}
	if err != nil {
		return ArtifactHandle{}, err
	}
	rel, err := filepath.Rel(base, row.Path)
	if err != nil || !filepath.IsLocal(rel) || row.ExpiresAt <= time.Now().UnixMilli() {
		return ArtifactHandle{}, missingTab()
	}
	f, err := os.OpenInRoot(base, rel)
	if err != nil {
		return ArtifactHandle{}, err
	}
	return ArtifactHandle{
		Filename: row.Filename,
		MIMEType: row.MIMEType,
		Digest:   row.Digest,
		Bytes:    row.Bytes,
		Body:     f,
	}, nil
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

func (d dormantTab) listed(a Actor) bool {
	return !d.closing && d.workspace == a.WorkspaceID && d.profile == a.ProfileID
}

func dormantPublicURL(address string, failed bool) string {
	if failed {
		return journalLocation(address, nil)
	}
	return address
}

func (d dormantTab) snapshot(id string, localOperator bool) TabSnapshot {
	r := d.request
	address := d.publicURL
	if d.tainted {
		address, d.title = "", ""
	} else if localOperator && address != "" {
		address = r.URL
	}
	return TabSnapshot{
		TabID: id, State: "dormant", Origin: &r.origin, BrowserProfile: r.BrowserProfile,
		URL: address, Title: d.title, Viewport: r.Viewport, Zoom: r.zoom, ColorScheme: r.colorScheme,
		Runtime: cmp.Or(r.Runtime, RuntimeAuto), LastActivityAt: d.activity, VaultTainted: d.tainted,
		Control: ControlState{Owner: Unclaimed}, Viewer: &TabViewer{CanClose: true},
		PendingFileChoosers: []FileChooser{},
	}
}

func (m *Manager) closeDormantRun(ctx context.Context, runID string, reason CloseReason) error {
	return m.retireDormant(ctx, reason, func(_ string, d dormantTab) bool { return d.loopRunID == runID })
}

func (m *Manager) sweepDormant(ctx context.Context, now time.Time, idle time.Duration) error {
	// A detached tab has no viewer to renew it. The saved activity survives restarts.
	if idle <= 0 {
		idle = 24 * time.Hour
	}
	return m.retireDormant(ctx, CloseIdle, func(id string, d dormantTab) bool {
		return m.tabs[id] == nil && d.idleEligible && !d.activity.IsZero() && now.Sub(d.activity) >= idle
	})
}

func (m *Manager) retireDormant(ctx context.Context, reason CloseReason, match func(string, dormantTab) bool) error {
	m.mu.Lock()
	pending := make(map[string]dormantTab)
	for id, tab := range m.dormant {
		if !tab.closing && match(id, tab) {
			tab.closing = true
			m.dormant[id] = tab
			pending[id] = tab
		}
	}
	m.mu.Unlock()
	var result error
	for id, tab := range pending {
		result = errors.Join(result, m.closeDormant(ctx, tab.systemActor(), id, tab, reason))
	}
	return result
}

func (d dormantTab) systemActor() Actor {
	return Actor{Kind: ActorSystem, ID: daemonID, WorkspaceID: d.workspace, ProfileID: d.profile}
}

// The caller reserves the row under Manager.mu. Never hold that lock across a database write.
func (m *Manager) closeDormant(ctx context.Context, a Actor, id string, tab dormantTab, reason CloseReason) error {
	var err error
	if !tab.request.Ephemeral {
		err = m.markClosed(ctx, a, id)
	}
	m.mu.Lock()
	if current, ok := m.dormant[id]; ok && current.closing {
		switch {
		case err == nil:
			delete(m.dormant, id)
			m.rememberCloseLocked(a, id, reason)
		case reason == CloseLoopCanceled || reason == CloseLoopEnded || reason == CloseProfileCleared:
			// Reconciliation retries a retired tab. It must not resume.
			delete(m.dormant, id)
		default:
			current.closing = false
			m.dormant[id] = current
		}
	}
	m.mu.Unlock()
	if err != nil || tab.request.Ephemeral || m.cfg.Journal == nil {
		return err
	}
	a.LoopRunID = tab.loopRunID
	return m.recordClose(ctx, a, tab.snapshot(id, false), nil, reason)
}
