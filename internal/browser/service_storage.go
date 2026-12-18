package browser

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

func (m *Manager) storage(ctx context.Context, a Actor) (*sqlcgen.Queries, string, error) {
	if m.cfg.Database == nil {
		return nil, "", denied()
	}
	ws := a.WorkspaceID
	if ws == "@user" {
		ws = "user-" + a.ProfileID
	}
	db, err := m.cfg.Database(ctx, ws)
	if err != nil {
		return nil, "", err
	}
	return sqlcgen.New(db.DB()), filepath.Dir(db.Path()), nil
}

func (m *Manager) persist(ctx context.Context, t *liveTab, create bool) error {
	if t.profile.Ephemeral {
		return nil
	}
	q, _, err := m.storage(ctx, t.owner)
	if err != nil {
		return err
	}
	info := t.snapshot()
	raw, err := json.Marshal(info.Viewport)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	profile := t.owner.ProfileID
	if create {
		row := sqlcgen.InsertBrowserTabParams{
			ID:                    t.id,
			ProfileID:             profile,
			BrowserProfile:        info.BrowserProfile,
			CreatorKind:           string(t.owner.Kind),
			CreatorID:             t.owner.ID,
			OwnerLoopRunID:        t.owner.LoopRunID,
			TaintedSecretRefsJson: "[]",
			LastUrl:               info.URL,
			Title:                 info.Title,
			ViewportJson:          string(raw),
			Zoom:                  1,
			ColorScheme:           "system",
			CreatedAt:             now,
			UpdatedAt:             now,
		}
		if t.owner.Kind == ActorAgent {
			row.OwnerSessionID = t.owner.ID
			row.Autonomous = 1
		}
		if err := t.loginInsert(&row); err != nil {
			return err
		}
		err = q.InsertBrowserTab(ctx, row)
	} else {
		_, err = q.UpdateBrowserTab(
			ctx,
			sqlcgen.UpdateBrowserTabParams{
				ID:           t.id,
				ProfileID:    profile,
				LastUrl:      info.URL,
				Title:        info.Title,
				ViewportJson: string(raw),
				Zoom:         1,
				ColorScheme:  "system",
				UpdatedAt:    now,
			},
		)
	}
	if err != nil || info.URL == "about:blank" {
		return err
	}
	err = q.UpsertBrowserRecentURL(
		ctx,
		sqlcgen.UpsertBrowserRecentURLParams{ProfileID: profile, Url: info.URL, Title: info.Title, VisitedAt: now},
	)
	if create && err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, delErr := q.DeleteBrowserTab(clean, sqlcgen.DeleteBrowserTabParams{ID: t.id, ProfileID: profile})
		return errors.Join(err, delErr)
	}
	return err
}

func (m *Manager) markClosed(ctx context.Context, a Actor, id string) error {
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	_, err = q.CloseBrowserTab(
		ctx,
		sqlcgen.CloseBrowserTabParams{
			ID:        id,
			ProfileID: a.ProfileID,
			ClosedAt:  sql.NullInt64{Valid: true, Int64: time.Now().UnixMilli()},
		},
	)
	return err
}

type dormantTab struct {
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
		return err
	}
	rows, err := q.ListOpenBrowserTabs(ctx, a.ProfileID)
	if err != nil || len(rows) == 0 {
		return err
	}
	windows, err := windowIDs()
	if err != nil {
		return err
	}
	for _, r := range rows {
		live := windows[r.ID]
		if live && r.Autonomous != 0 && r.OwnerLoopRunID != "" {
			live, err = liveRun(r.OwnerLoopRunID)
			if err != nil {
				return err
			}
		}
		if !live && r.Autonomous != 0 {
			if err := m.markClosed(ctx, a, r.ID); err != nil {
				return err
			}
			continue
		}
		if !live {
			continue
		}
		var v Viewport
		if err := json.Unmarshal([]byte(r.ViewportJson), &v); err != nil {
			return err
		}
		m.mu.Lock()
		m.dormant[r.ID] = dormantTab{
			loopRunID: r.OwnerLoopRunID,
			profile:   a.ProfileID,
			workspace: a.WorkspaceID,
			request:   OpenRequest{BrowserProfile: r.BrowserProfile, URL: r.LastUrl, Viewport: v},
		}
		m.mu.Unlock()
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
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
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
	row, err := q.GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: a.ProfileID, ID: id})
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
		MIMEType: row.MimeType,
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
	rows, err := q.ListOpenBrowserTabs(ctx, a.ProfileID)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Autonomous != 0 && r.OwnerLoopRunID != "" {
			live, err := liveRun(r.OwnerLoopRunID)
			if err != nil {
				return nil, err
			}
			if !live {
				continue
			}
		}
		ids[r.ID] = true
	}
	return ids, nil
}
func (m *Manager) closeDormantRun(ctx context.Context, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result error
	for id, tab := range m.dormant {
		if tab.loopRunID != runID {
			continue
		}
		a := Actor{Kind: ActorSystem, ID: "daemon", WorkspaceID: tab.workspace, ProfileID: tab.profile}
		if err := m.markClosed(ctx, a, id); err != nil {
			result = errors.Join(result, err)
			continue
		}
		delete(m.dormant, id)
	}
	return result
}
