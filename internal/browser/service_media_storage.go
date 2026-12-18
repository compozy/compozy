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

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

const (
	maxDownloadBytes = 1 << 30
	maxTabDownloads  = 20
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
	file := id + ".png"
	if kind == "download" {
		dir = filepath.Join(dir, "downloads")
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
	row := sqlcgen.InsertBrowserArtifactParams{
		ID:        id,
		ProfileID: a.ProfileID,
		TabID:     sql.NullString{String: tab, Valid: true},
		Kind:      kind,
		Path:      path,
		Filename:  name,
		MimeType:  mimeType,
		Bytes:     n,
		Digest:    fmt.Sprintf("%x", h.Sum(nil)),
		CreatedAt: now.UnixMilli(),
		ExpiresAt: now.Add(30 * 24 * time.Hour).UnixMilli(),
	}
	if err = q.InsertBrowserArtifact(ctx, row); err != nil {
		return result, errors.Join(err, root.Remove(rel))
	}
	if kind == "download" {
		if err = pruneTabDownloads(ctx, root, q, dir, row); err != nil {
			clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_, delErr := q.DeleteBrowserArtifact(
				clean,
				sqlcgen.DeleteBrowserArtifactParams{ProfileID: a.ProfileID, ID: id},
			)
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
	q *sqlcgen.Queries,
	dir string,
	current sqlcgen.InsertBrowserArtifactParams,
) error {
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	names, err := f.Readdirnames(-1)
	if err = errors.Join(err, f.Close()); err != nil || len(names) <= maxTabDownloads {
		return err
	}
	var older []sqlcgen.BrowserArtifact
	for _, name := range names {
		if name == current.ID || !strings.HasPrefix(name, "bart_") {
			continue
		}
		row, err := q.GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: current.ProfileID, ID: name})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if row.TabID == current.TabID && row.Kind == "download" &&
			row.Path == filepath.Join(filepath.Dir(current.Path), name) {
			older = append(older, row)
		}
	}
	slices.SortFunc(older, func(a, b sqlcgen.BrowserArtifact) int {
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	for _, row := range older[min(len(older), maxTabDownloads-1):] {
		if _, err := q.DeleteBrowserArtifact(
			ctx,
			sqlcgen.DeleteBrowserArtifactParams{ProfileID: current.ProfileID, ID: row.ID},
		); err != nil {
			return err
		}
		if err := root.Remove(filepath.Join(dir, row.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
