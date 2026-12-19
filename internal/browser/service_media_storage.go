package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

const (
	downloadsDirectory = "downloads"
	maxDownloadBytes   = 1 << 30
	maxTabDownloads    = 20
)

// storeMedia writes only caller-authorized persistent tab artifacts.
func (m *Manager) storeMedia(
	ctx context.Context,
	a Actor,
	tab, kind, name, mimeType string,
	src io.Reader,
) (result SaveScreenshotResult, err error) {
	q, base, err := m.storage(ctx, a)
	if err != nil {
		return result, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	id := "bart_" + rand.Text()
	dir := filepath.Join("artifacts", "browser", tab)
	file := id + pngExtension
	if kind == mediaDownload {
		dir = filepath.Join(dir, downloadsDirectory)
		file = id
	}
	if name == "" {
		name = file
	}
	if err := root.MkdirAll(dir, 0700); err != nil {
		return result, err
	}
	rel := filepath.Join(dir, file)
	f, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, maxDownloadBytes+1))
	if n > maxDownloadBytes {
		copyErr = failure(ErrorCodeResultTooLarge, "Select a download of 1 GiB or less.")
	}
	if err = errors.Join(copyErr, f.Close(), ctx.Err()); err != nil {
		return result, errors.Join(err, root.Remove(rel))
	}
	now := time.Now()
	path := filepath.Join(base, rel)
	row := workspacedb.BrowserArtifact{
		ID:        id,
		ProfileID: a.ProfileID,
		TabID:     tab,
		Kind:      kind,
		Path:      path,
		Filename:  name,
		MIMEType:  mimeType,
		Bytes:     n,
		Digest:    fmt.Sprintf("%x", h.Sum(nil)),
		CreatedAt: now.UnixMilli(),
		ExpiresAt: now.Add(30 * 24 * time.Hour).UnixMilli(),
	}
	if err = q.InsertBrowserArtifact(ctx, row); err != nil {
		return result, errors.Join(err, root.Remove(rel))
	}
	if kind == mediaDownload {
		if err = pruneTabDownloads(ctx, root, q, dir, row); err != nil {
			clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			delErr := q.DeleteBrowserArtifact(clean, a.ProfileID, id)
			return result, errors.Join(err, delErr, root.Remove(rel))
		}
	}
	return SaveScreenshotResult{
		TabID:          tab,
		ArtifactID:     id,
		ScreenshotPath: path,
		ArtifactURL:    "/api/workspaces/" + url.PathEscape(a.WorkspaceID) + "/browser-artifacts/" + id,
	}, nil
}

// The tab event worker serializes downloads. Enumerate only this tab's download directory.
func pruneTabDownloads(
	ctx context.Context,
	root *os.Root,
	q *workspacedb.DB,
	dir string,
	current workspacedb.BrowserArtifact,
) error {
	older, err := tabDownloads(ctx, root, q, dir, current.ProfileID, current.TabID, current.ID)
	if err != nil {
		return err
	}
	for _, row := range older[min(len(older), maxTabDownloads-1):] {
		if err := q.DeleteBrowserArtifact(ctx, current.ProfileID, row.ID); err != nil {
			return err
		}
		if err := root.Remove(filepath.Join(dir, row.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func tabDownloads(
	ctx context.Context,
	root *os.Root,
	q *workspacedb.DB,
	dir, profile, tab, exclude string,
) ([]workspacedb.BrowserArtifact, error) {
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	names, err := f.Readdirnames(-1)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	var older []workspacedb.BrowserArtifact
	for _, name := range names {
		if name == exclude || !strings.HasPrefix(name, "bart_") {
			continue
		}
		row, err := q.GetBrowserArtifact(ctx, profile, name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if row.TabID == tab && row.Kind == mediaDownload &&
			row.Path == filepath.Join(root.Name(), dir, name) {
			older = append(older, row)
		}
	}
	slices.SortFunc(older, func(a, b workspacedb.BrowserArtifact) int {
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})

	return older, nil
}

func (t *liveTab) downloadNotices(ctx context.Context) ([]mediaNotice, error) {
	if t.profile.Ephemeral {
		t.mu.Lock()
		defer t.mu.Unlock()
		latest := t.media.latest
		if latest.DownloadID == "" || latest.DownloadID != t.media.downloadID || t.media.download == nil ||
			t.media.dismissed[latest.DownloadID] {
			return nil, nil
		}
		return []mediaNotice{latest}, nil
	}
	q, base, err := t.manager.storage(ctx, t.owner)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join("artifacts", "browser", t.id, downloadsDirectory)
	rows, err := tabDownloads(ctx, root, q, dir, t.owner.ProfileID, t.id, "")
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err := errors.Join(err, root.Close()); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var notices []mediaNotice
	now := time.Now().UnixMilli()
	for id := range t.media.dismissed {
		if !slices.ContainsFunc(
			rows,
			func(row workspacedb.BrowserArtifact) bool { return row.ID == id && row.ExpiresAt > now },
		) {
			delete(t.media.dismissed, id)
		}
	}
	for _, row := range rows {
		if row.ExpiresAt <= now || t.media.dismissed[row.ID] {
			continue
		}
		notices = append(
			notices,
			mediaNotice{
				Type:       mediaDownload,
				Name:       row.Filename,
				DownloadID: row.ID,
				Size:       row.Bytes,
				State:      downloadReady,
			},
		)
	}
	return notices, nil
}

func (m *Manager) manageDownloads(ctx context.Context, a Actor, id, op string, raw []byte) (any, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	var r struct {
		ID string `json:"download_id"`
	}
	if err := decodeInput(raw, &r); err != nil {
		return nil, err
	}
	if op == opDownloadDismiss && r.ID == "" || op == opDownloads && r.ID != "" {
		return nil, invalidAction()
	}
	notices, err := t.downloadNotices(ctx)
	if err != nil {
		return nil, err
	}
	if op == opDownloads {
		list := DownloadList{Downloads: make([]DownloadInfo, 0, len(notices))}
		for _, n := range notices {
			list.Downloads = append(
				list.Downloads,
				DownloadInfo{DownloadID: n.DownloadID, Filename: n.Name, Size: n.Size, State: n.State},
			)
		}
		return list, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.media.dismissed[r.ID] &&
		!slices.ContainsFunc(notices, func(n mediaNotice) bool { return n.DownloadID == r.ID }) {
		return nil, missingTab()
	}
	if t.media.dismissed == nil {
		t.media.dismissed = map[string]bool{}
	}
	t.media.dismissed[r.ID] = true
	return map[string]bool{"ok": true}, nil
}

// A navigation or a Vault fill can invalidate the response while the store commits it.
func (t *liveTab) discardTransfer(ctx context.Context, event mediaNotice) error {
	if event.DocumentID != "" {
		t.media.pdf.Invalidate()
		return nil
	}
	if t.profile.Ephemeral {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.media.downloadID != event.DownloadID || t.media.download == nil {
			return nil
		}
		buf := t.media.download
		t.media.latest = mediaNotice{}
		t.media.download = nil
		t.media.downloadID, t.media.downloadName = "", ""
		return buf.Close()
	}
	if event.DownloadID == "" {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	q, base, err := t.manager.storage(cleanup, t.owner)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	rel := filepath.Join("artifacts", "browser", t.id, downloadsDirectory, event.DownloadID)
	return errors.Join(
		q.DeleteBrowserArtifact(cleanup, t.owner.ProfileID, event.DownloadID),
		root.Remove(rel),
		root.Close(),
	)
}
