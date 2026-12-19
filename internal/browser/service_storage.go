package browser

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

func (m *Manager) storage(ctx context.Context, a Actor) (*workspacedb.DB, string, error) {
	if m.cfg.Database == nil {
		return nil, "", denied()
	}
	ws := a.WorkspaceID
	if ws == userWorkspace {
		ws = userWorkspacePrefix + a.ProfileID
	}
	db, err := m.cfg.Database(ctx, ws)
	if err != nil {
		return nil, "", err
	}
	return db, filepath.Dir(db.Path()), nil
}

func (m *Manager) persist(ctx context.Context, t *liveTab, create bool) error {
	if t.profile.Ephemeral {
		return nil
	}
	q, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	info, failed := t.restoreState()
	raw, err := json.Marshal(info.Viewport)
	if err != nil {
		return err
	}
	row := workspacedb.BrowserTab{
		ID:                    t.id,
		ProfileID:             t.owner.ProfileID,
		BrowserProfile:        info.BrowserProfile,
		CreatorKind:           string(t.owner.Kind),
		CreatorID:             t.owner.ID,
		OwnerLoopRunID:        t.owner.LoopRunID,
		TaintedSecretRefsJSON: "[]",
		LastURL:               info.URL,
		LastURLFailed:         failed,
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
	return q.SaveBrowserTab(ctx, row, create)
}

func (m *Manager) markClosed(ctx context.Context, a Actor, id string) error {
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	return q.CloseBrowserTab(ctx, a.ProfileID, id)
}

type dormantTab struct {
	tracked            bool
	activity           time.Time
	title              string
	publicURL          string
	tainted            bool
	closing            bool
	loopRunID          string
	profile, workspace string
	request            OpenRequest
}

// ReconcileWorkspace indexes persisted windows. It does not install or launch Chromium at startup.
func (m *Manager) ReconcileWorkspace(
	ctx context.Context,
	a Actor,
	windowIDs func() (map[string]bool, error),
	liveRun func(string) (bool, error),
) error {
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
	if readErr != nil && windows == nil {
		return readErr
	}
	for _, row := range rows {
		visible := windows[row.ID]
		// A partial layout cannot prove that a missing window was closed.
		if !visible && readErr != nil && !row.Background {
			continue
		}
		if err := m.reconcileTab(ctx, a, row, visible, liveRun); err != nil {
			return err
		}
	}
	return readErr
}

func (m *Manager) reconcileTab(
	ctx context.Context,
	a Actor,
	r workspacedb.BrowserTab,
	visible bool,
	liveRun func(string) (bool, error),
) error {
	live := visible || r.Background
	tracked := (r.Autonomous || r.Background) && r.OwnerLoopRunID != "" && liveRun != nil
	if tracked {
		var err error
		live, err = liveRun(r.OwnerLoopRunID)
		if err != nil {
			return err
		}
	}
	if !live {
		if err := m.markClosed(ctx, a, r.ID); err != nil {
			return err
		}
		m.mu.Lock()
		delete(m.dormant, r.ID)
		if tracked {
			m.rememberCloseLocked(a, r.ID, CloseLoopCanceled)
		}
		m.mu.Unlock()
		return nil
	}
	creator := ActorKind(r.CreatorKind)
	if creator == "" {
		creator = ActorHuman
	}
	var v Viewport
	if err := json.Unmarshal([]byte(r.ViewportJSON), &v); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tabs[r.ID] == nil && !m.dormant[r.ID].closing {
		m.dormant[r.ID] = dormantTab{
			publicURL: dormantPublicURL(r.LastURL, r.LastURLFailed),
			activity:  time.UnixMilli(r.UpdatedAt), title: r.Title, tainted: r.VaultTainted, tracked: tracked,
			loopRunID: r.OwnerLoopRunID, profile: a.ProfileID, workspace: a.WorkspaceID,
			request: OpenRequest{
				Reveal: visible, origin: TabOrigin{CreatorKind: creator, Background: r.Background},
				BrowserProfile: r.BrowserProfile, URL: r.LastURL, Viewport: v,
				zoom: r.Zoom, colorScheme: r.ColorScheme,
			},
		}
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

func (m *Manager) RestorableTabs(
	ctx context.Context,
	a Actor,
	liveRun func(string) (bool, error),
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
	return ids, nil
}

func (d dormantTab) listed(a Actor) bool {
	return !d.closing && d.request.origin.Background && d.workspace == a.WorkspaceID && d.profile == a.ProfileID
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
		Runtime: RuntimeAuto, LastActivityAt: d.activity, VaultTainted: d.tainted,
		Control: ControlState{Owner: Unclaimed}, Viewer: &TabViewer{CanClose: true},
		PendingFileChoosers: []FileChooser{},
	}
}

func (m *Manager) closeDormantRun(ctx context.Context, runID string) error {
	return m.retireDormant(ctx, CloseLoopCanceled, func(_ string, d dormantTab) bool { return d.loopRunID == runID })
}

func (m *Manager) sweepDormant(ctx context.Context, now time.Time, idle time.Duration) error {
	// A detached background tab has no viewer to renew it. The saved activity survives restarts.
	if idle <= 0 {
		idle = 24 * time.Hour
	}
	return m.retireDormant(ctx, CloseIdle, func(id string, d dormantTab) bool {
		return m.tabs[id] == nil && d.request.origin.Background && !d.request.Reveal &&
			!d.tracked && !d.activity.IsZero() && now.Sub(d.activity) >= idle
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
		result = errors.Join(result, m.closeDormant(ctx, id, tab, reason))
	}
	return result
}

// The caller reserves the row under Manager.mu. Never hold that lock across a database write.
func (m *Manager) closeDormant(ctx context.Context, id string, tab dormantTab, reason CloseReason) error {
	a := Actor{Kind: ActorSystem, ID: daemonID, WorkspaceID: tab.workspace, ProfileID: tab.profile}
	err := m.markClosed(ctx, a, id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.dormant[id]; ok && current.closing {
		if err == nil {
			delete(m.dormant, id)
			m.rememberCloseLocked(a, id, reason)
		} else {
			current.closing = false
			m.dormant[id] = current
		}
	}
	return err
}
