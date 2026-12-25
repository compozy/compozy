package projectfiles

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspacefiles"
)

// Every path matches with the same score. Only the first page needs to exist
// on disk, so resolving candidates before ranking is visible in this workload.
func BenchmarkRuntimeFileFinderBroad100k(b *testing.B) {
	root := Root{AbsPath: b.TempDir()}
	entries := make([]workspacefiles.Entry, 100_000)
	for i := range entries {
		name := fmt.Sprintf("item%06d.go", i)
		entries[len(entries)-1-i] = workspacefiles.Entry{Path: name, Kind: workspacefiles.KindFile}
		if i < 50 {
			if err := os.WriteFile(filepath.Join(root.AbsPath, name), nil, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	search := NewSearch(nil)
	search.index = searchPathsFixture{entries: entries}
	b.ReportAllocs()
	for b.Loop() {
		got, err := search.Find(b.Context(), root, "item", 50)
		if err != nil || len(got.Results) != 50 || got.Results[0].Path != "item000000.go" ||
			got.Results[49].Path != "item000049.go" || got.IndexedFiles != len(entries) {
			b.Fatalf("results=%d indexed=%d err=%v", len(got.Results), got.IndexedFiles, err)
		}
	}
}

// Warm Git status once to isolate repeated folder reads and ignore filtering.
func BenchmarkRuntimeFileListIgnored(b *testing.B) {
	root, err := CanonicalRoot(Root{AbsPath: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	cmd := exec.CommandContext(b.Context(), "git", "init", "-q")
	cmd.Dir = root.AbsPath
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root.AbsPath, ".gitignore"), []byte("*.tmp\n"), 0600); err != nil {
		b.Fatal(err)
	}
	for i := range 1000 {
		name := fmt.Sprintf("entry%d.tmp", i)
		if err := os.WriteFile(filepath.Join(root.AbsPath, name), nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	reader := NewReader(WithStatusTTL(time.Hour))
	list := func() {
		got, err := reader.List(b.Context(), root, "", ListOptions{})
		if err != nil || got.StatusUnavailable || len(got.Entries) != 1 || got.Entries[0].Name != ".gitignore" {
			b.Fatalf("entries=%d status unavailable=%v err=%v", len(got.Entries), got.StatusUnavailable, err)
		}
	}
	list()
	b.ReportAllocs()
	for b.Loop() {
		list()
	}
}

// One file has the text. The other entries are ordinary files, so the workload shows the cost of the
// checks that run before Git reads any content.
func BenchmarkRuntimeContentSearchIndexed25k(b *testing.B) {
	root, err := CanonicalRoot(Root{AbsPath: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	cmd := exec.CommandContext(b.Context(), "git", "init", "-q")
	cmd.Dir = root.AbsPath
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root.AbsPath, "match.go"), []byte("needle\n"), 0600); err != nil {
		b.Fatal(err)
	}
	entries := make([]workspacefiles.Entry, 25_000)
	for i := range entries {
		name := fmt.Sprintf("web/src/module%03d/item%05d.go", i%250, i)
		entries[i] = workspacefiles.Entry{Path: name, Kind: workspacefiles.KindFile}
	}
	search := NewSearch(nil)
	search.index = searchPathsFixture{entries: entries}
	b.ReportAllocs()
	for b.Loop() {
		got, err := search.Search(b.Context(), root, SearchQuery{Pattern: "needle"})
		if err != nil || got.TimedOut || got.TotalMatches != 1 {
			b.Fatalf("matches=%d timed out=%v err=%v", got.TotalMatches, got.TimedOut, err)
		}
	}
}
