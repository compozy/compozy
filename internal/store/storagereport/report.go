// Package storagereport measures live SQLite files without opening a writable store.
package storagereport

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

const (
	directoryLimit = 8192
	sampleLimit    = 8
	reportTimeout  = 8 * time.Second
	fileTimeout    = 750 * time.Millisecond
	sessionKind    = "session"
)

type Report struct {
	Sampled   bool       `json:"sampled"`
	Databases []Database `json:"databases"`
}

type Database struct {
	Kind             string   `json:"kind"`
	Files            int      `json:"files"`
	FileBytes        int64    `json:"file_bytes"`
	WALBytes         int64    `json:"wal_bytes"`
	InventoryPartial bool     `json:"inventory_partial"`
	Unreadable       int      `json:"unreadable"`
	Samples          []Sample `json:"samples"`
}

type Sample struct {
	FileBytes      int64     `json:"file_bytes"`
	WALBytes       int64     `json:"wal_bytes"`
	PageSize       int64     `json:"page_size"`
	FreePages      int64     `json:"free_pages"`
	Objects        []Object  `json:"objects"`
	Content        []Content `json:"content,omitempty"`
	ContentSampled bool      `json:"content_sampled"`
	ObjectsSampled bool      `json:"objects_sampled"`
}

type Object struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	LowerBound bool   `json:"lower_bound"`
}

type Content struct {
	Type  string `json:"type"`
	Rows  int64  `json:"rows"`
	Bytes int64  `json:"bytes"`
}

type candidate struct {
	path      string
	size, wal int64
}

type inventory struct {
	Database
	largest []candidate
}

func Read(ctx context.Context, home string) (Report, error) {
	if !filepath.IsAbs(home) {
		return Report{}, errors.New("storage: an absolute home directory is required")
	}
	budget, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	core := filepath.Join(home, store.GlobalDatabaseName)
	groups := []inventory{
		{Database: Database{Kind: "core"}}, {Database: Database{Kind: "telemetry"}},
		{Database: Database{Kind: "search"}}, {Database: Database{Kind: sessionKind}},
		{Database: Database{Kind: "workspace"}},
	}
	groups[0].add(core)
	groups[1].add(telemetrydb.Path(core))
	groups[2].add(searchdb.Path(core))
	groups[3].scan(budget, filepath.Join(home, "sessions"), store.SessionDatabaseName)
	groups[4].scan(budget, filepath.Join(home, "workspaces"), store.GlobalDatabaseName)
	var report Report
	for i := range groups {
		g := &groups[i]
		for _, file := range g.largest {
			if budget.Err() != nil {
				break
			}
			sample, err := inspect(budget, file, g.Kind)
			if err != nil {
				g.Unreadable++
				continue
			}
			report.Sampled = report.Sampled || sample.ContentSampled || sample.ObjectsSampled
			g.Samples = append(g.Samples, sample)
		}
		report.Sampled = report.Sampled || g.InventoryPartial || g.Files != len(g.Samples)
		report.Databases = append(report.Databases, g.Database)
	}
	return report, ctx.Err()
}

func (g *inventory) scan(ctx context.Context, dir, filename string) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil || !info.IsDir() {
		g.InventoryPartial = true
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		g.InventoryPartial = true
		return
	}
	entries, readErr := f.ReadDir(directoryLimit + 1)
	closeErr := f.Close()
	g.InventoryPartial = closeErr != nil || (readErr != nil && !errors.Is(readErr, io.EOF)) ||
		len(entries) > directoryLimit
	for _, entry := range entries[:min(len(entries), directoryLimit)] {
		if ctx.Err() != nil {
			g.InventoryPartial = true
			return
		}
		if entry.IsDir() {
			g.add(filepath.Join(dir, entry.Name(), filename))
		}
	}
}

func (g *inventory) add(path string) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil || !info.Mode().IsRegular() {
		g.InventoryPartial = true
		return
	}
	file := candidate{path: path, size: info.Size()}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		side, err := os.Lstat(path + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !side.Mode().IsRegular() {
			g.InventoryPartial = true
			return
		}
		if suffix == "-wal" {
			file.wal = side.Size()
		}
	}
	g.Files++
	g.FileBytes += file.size
	g.WALBytes += file.wal
	// Keep only the largest files, with deterministic tie breaks, without retaining all paths.
	index, _ := slices.BinarySearchFunc(g.largest, file, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.size+b.wal, a.size+a.wal), cmp.Compare(a.path, b.path))
	})
	if index < sampleLimit {
		g.largest = slices.Insert(g.largest, index, file)
		g.largest = g.largest[:min(len(g.largest), sampleLimit)]
	}
}
