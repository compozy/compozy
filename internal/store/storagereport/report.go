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

type Options struct {
	Full     bool
	Kind     string
	Progress func(kind string, current, total int)
}

type Report struct {
	Full      bool       `json:"full"`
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
	SampleBytes      int64    `json:"sample_bytes"`
	SampleFraction   float64  `json:"sample_fraction"`
	Totals           Totals   `json:"totals"`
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
	selected []candidate
	full     bool
}

func Read(ctx context.Context, home string, options Options) (Report, error) {
	if !filepath.IsAbs(home) {
		return Report{}, errors.New("storage: an absolute home directory is required")
	}
	budget := ctx
	if !options.Full {
		var cancel context.CancelFunc
		budget, cancel = context.WithTimeout(ctx, reportTimeout)
		defer cancel()
	}
	core := filepath.Join(home, store.GlobalDatabaseName)
	report := Report{Full: options.Full}
	for _, kind := range []string{"core", "telemetry", "search", sessionKind, "workspace"} {
		if options.Kind != "" && kind != options.Kind {
			continue
		}
		group := inventory{Database: Database{Kind: kind, Samples: []Sample{}}, full: options.Full}
		switch kind {
		case "core":
			group.add(core)
		case "telemetry":
			group.add(telemetrydb.Path(core))
		case "search":
			group.add(searchdb.Path(core))
		case sessionKind:
			group.scan(budget, filepath.Join(home, "sessions"), store.SessionDatabaseName)
		case "workspace":
			group.scan(budget, filepath.Join(home, "workspaces"), store.GlobalDatabaseName)
		}
		report.Sampled = group.measure(budget, options) || report.Sampled
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		report.Databases = append(report.Databases, group.Database)
	}
	if len(report.Databases) == 0 {
		return Report{}, errors.New("storage: invalid database kind")
	}
	return report, nil
}

func (g *inventory) measure(ctx context.Context, options Options) bool {
	partial := g.InventoryPartial
	for i, file := range g.selected {
		if ctx.Err() != nil {
			break
		}
		if options.Progress != nil {
			options.Progress(g.Kind, i+1, len(g.selected))
		}
		sample, err := inspect(ctx, file, g.Kind, options.Full)
		if err != nil {
			g.Unreadable++
			continue
		}
		partial = partial || sample.ContentSampled || sample.ObjectsSampled
		g.Samples = append(g.Samples, sample)
		g.SampleBytes += file.size + file.wal
	}
	if total := g.FileBytes + g.WALBytes; total > 0 {
		g.SampleFraction = float64(g.SampleBytes) / float64(total)
	}
	g.Totals = combine(g.Samples, partial || g.Files != len(g.Samples))
	slices.SortStableFunc(
		g.Samples,
		func(a, b Sample) int { return cmp.Compare(b.FileBytes+b.WALBytes, a.FileBytes+a.WALBytes) },
	)
	return g.Totals.Partial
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
	defer func() {
		if err := f.Close(); err != nil {
			g.InventoryPartial = true
		}
	}()
	count := 0
	for ctx.Err() == nil {
		entries, err := f.ReadDir(256)
		for _, entry := range entries {
			if (!g.full && count == directoryLimit) || ctx.Err() != nil {
				g.InventoryPartial = true
				return
			}
			count++
			if entry.IsDir() {
				g.add(filepath.Join(dir, entry.Name(), filename))
			}
		}
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			g.InventoryPartial = true
			return
		}
	}
	g.InventoryPartial = true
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
	if g.full {
		g.selected = append(g.selected, file)
		return
	}
	// Keep only the largest files, with deterministic tie breaks, without retaining all paths.
	index, _ := slices.BinarySearchFunc(g.selected, file, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.size+b.wal, a.size+a.wal), cmp.Compare(a.path, b.path))
	})
	if index < sampleLimit {
		g.selected = slices.Insert(g.selected, index, file)
		g.selected = g.selected[:min(len(g.selected), sampleLimit)]
	}
}
