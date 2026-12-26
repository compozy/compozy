package browser

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// A daemon owns one workspace store and one Manager. Each transfer reserves
// bytes before writing, including when the server sends no content length.
type downloadBudget struct {
	mu          sync.Mutex
	limit, used int64
	active      map[string]int64
}

type downloadWriter struct {
	ctx              context.Context
	file             *os.File
	budget           *downloadBudget
	workspaces, path string
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	if err := w.reserve(int64(len(p))); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

func (w *downloadWriter) reserve(size int64) error {
	b := w.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if size > maxDownloadBytes-b.active[w.path] {
		return failure(ErrorCodeResultTooLarge, "Select a download of 1 GiB or less.")
	}
	// A prune, expiry or failed transfer can only reduce the cached total.
	// Recount on the first write after boot and before refusing a transfer.
	if b.active == nil || size > b.limit-b.used {
		used, err := b.retained(w.ctx, w.workspaces)
		if err != nil {
			return err
		}
		if size > b.limit-used {
			return errDownloadStorageFull
		}
		b.used = used
		if b.active == nil {
			b.active = make(map[string]int64)
		}
	}
	b.active[w.path] += size
	b.used += size
	return nil
}

func (w *downloadWriter) finish() {
	w.budget.mu.Lock()
	defer w.budget.mu.Unlock()
	delete(w.budget.active, w.path)
}

// Count only browser downloads, including incomplete files from an earlier
// process. No workspace database or file content is opened. Active downloads
// count by reservation because the file can still be smaller than the reservation.
func (b *downloadBudget) retained(ctx context.Context, workspaces string) (used int64, err error) {
	root, err := os.OpenRoot(workspaces)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for _, size := range b.active {
		used += size
	}
	store := root.FS()
	projects, err := fs.ReadDir(store, ".")
	if err != nil {
		return 0, err
	}
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(project.Name(), "artifacts", "browser")
		tabs, err := downloadEntries(store, dir)
		if err != nil {
			return 0, err
		}
		for _, tab := range tabs {
			if !tab.IsDir() {
				continue
			}
			tabDir := filepath.Join(dir, tab.Name(), downloadsDirectory)
			n, err := b.directoryBytes(ctx, root, tabDir, b.limit-used)
			if err != nil {
				return 0, err
			}
			used += n
			if used >= b.limit {
				return b.limit, nil
			}
		}
	}
	return used, nil
}

func downloadEntries(store fs.FS, dir string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(store, filepath.ToSlash(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func (b *downloadBudget) directoryBytes(
	ctx context.Context,
	root *os.Root,
	dir string,
	remaining int64,
) (int64, error) {
	files, err := downloadEntries(root.FS(), dir)
	if err != nil {
		return 0, err
	}
	var used int64
	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if !strings.HasPrefix(entry.Name(), "bart_") || !entry.Type().IsRegular() {
			continue
		}
		rel := filepath.Join(dir, entry.Name())
		if _, writing := b.active[filepath.Join(root.Name(), rel)]; writing {
			continue
		}
		info, err := root.Lstat(rel)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if info.Mode().IsRegular() {
			used += min(info.Size(), remaining-used)
		}
		if used == remaining {
			break
		}
	}
	return used, nil
}
