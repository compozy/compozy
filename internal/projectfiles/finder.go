package projectfiles

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/workspacefiles"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/junegunn/fzf/src/algo"
	"github.com/junegunn/fzf/src/util"
)

const FindIndexLimit = 200000

var initFuzzy = sync.OnceFunc(func() { algo.Init("path") })

type FileSearch struct {
	runner worktree.StreamingGitRunner
	index  workspacefiles.Index
	reader *FileReader
}

var _ Finder = (*FileSearch)(nil)
var _ Searcher = (*FileSearch)(nil)

type collectorGit struct{ runner worktree.StreamingGitRunner }

var _ workspacefiles.StreamingGitRunner = collectorGit{}

func (g collectorGit) Run(ctx context.Context, root string, args ...string) ([]byte, []byte, error) {
	var output bytes.Buffer
	stderr, err := g.RunStreaming(ctx, root, func(chunk []byte) { output.Write(chunk) }, args...)
	return output.Bytes(), stderr, err
}

func (g collectorGit) RunStreaming(
	ctx context.Context,
	root string,
	visit func([]byte),
	args ...string,
) ([]byte, error) {
	argv, err := GitReadArgs(ctx, g.runner, root, args[0], args[1:]...)
	if err != nil {
		return nil, err
	}
	_, stderr, err := g.runner.RunStreaming(ctx, root, func(out worktree.GitOutput) {
		if out.Stream == worktree.GitOutputStdout {
			visit(out.Chunk)
		}
	}, argv...)
	return stderr, err
}
func NewSearch(runner worktree.StreamingGitRunner, opts ...workspacefiles.Option) *FileSearch {
	if runner == nil {
		reader := NewReader()
		runner = reader.gitRunner
	}
	options := []workspacefiles.Option{
		workspacefiles.WithMaxFiles(FindIndexLimit),
		workspacefiles.WithMaxWalkEntries(4 * FindIndexLimit),
		workspacefiles.WithGitTimeout(10 * time.Second),
	}
	options = append(options, opts...)
	return &FileSearch{
		runner: runner,
		index:  workspacefiles.New(collectorGit{runner}, options...),
		reader: NewReader(WithGitRunner(runner)),
	}
}
func (s *FileSearch) Find(ctx context.Context, root Root, query string, limit int) (FindResult, error) {
	if strings.TrimSpace(query) == "" {
		return FindResult{}, ErrInvalidQuery
	}
	root, err := CanonicalRoot(root)
	if err != nil {
		return FindResult{}, err
	}
	entries, truncated, err := s.index.Paths(ctx, root.AbsPath)
	if err != nil {
		return FindResult{}, err
	}
	initFuzzy()
	result := FindResult{IndexTruncated: truncated}
	pattern := []rune(strings.ToLower(query))
	slab := util.MakeSlab(100*1024, 2048)
	// Score without backtracking. The scratch buffer only backs chars during this call.
	var scratch []byte
	var ranked findCandidates
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return FindResult{}, err
		}
		entry := &entries[i]
		path := strings.TrimSuffix(entry.Path, "/")
		if entry.Kind == workspacefiles.KindFile {
			result.IndexedFiles++
		}
		scratch = append(scratch[:0], path...)
		chars := util.ToChars(scratch)
		match, _ := algo.FuzzyMatchV2(false, true, true, &chars, pattern, false, slab)
		if match.Start >= 0 && match.Score >= 0 {
			// Double large heaps only up to the number of entries still available to match.
			if n := len(ranked); n == cap(ranked) && n >= 256 {
				grown := make(findCandidates, n, n+min(n, len(entries)-i))
				copy(grown, ranked)
				ranked = grown
			}
			ranked = append(ranked, findCandidate{entry: entry, score: match.Score})
		}
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	// A stale or unsafe path can drop out at resolution time. Heapify all scores
	// so we can pull replacements in rank order without sorting every match.
	for i := len(ranked)/2 - 1; i >= 0; i-- {
		ranked.siftDown(i)
	}
	result.Results = make([]FindMatch, 0, min(limit, len(ranked)))
	for len(ranked) > 0 && len(result.Results) < limit {
		if err := ctx.Err(); err != nil {
			return FindResult{}, err
		}
		candidate := ranked[0]
		ranked[0] = ranked[len(ranked)-1]
		ranked = ranked[:len(ranked)-1]
		ranked.siftDown(0)
		path := candidate.path()
		_, sensitive, err := resolvePath(root, path)
		if err != nil {
			continue
		}
		chars := util.ToChars([]byte(path))
		_, positions := algo.FuzzyMatchV2(false, true, true, &chars, pattern, true, slab)
		if positions == nil {
			continue
		}
		kind := EntryKindFile
		if candidate.entry.Kind == workspacefiles.KindFolder {
			kind = EntryKindDirectory
		}
		result.Results = append(result.Results, FindMatch{
			Path: path, Kind: kind, Score: candidate.score, Sensitive: sensitive,
			MatchRanges: findMatchRanges(path, *positions),
		})
	}
	return result, nil
}

type findCandidate struct {
	entry *workspacefiles.Entry
	score int
}

func (c findCandidate) path() string {
	return strings.TrimSuffix(c.entry.Path, "/")
}

func (c findCandidate) aheadOf(other findCandidate) bool {
	if c.score != other.score {
		return c.score > other.score
	}
	return c.path() < other.path()
}

type findCandidates []findCandidate

// Both bottom-up heap construction and removing the best remaining path
// need only this operation. Keep the index entries in their original order.
func (h findCandidates) siftDown(parent int) {
	for {
		child := 2*parent + 1
		if child >= len(h) {
			return
		}
		if child+1 < len(h) && h[child+1].aheadOf(h[child]) {
			child++
		}
		if !h[child].aheadOf(h[parent]) {
			return
		}
		h[parent], h[child] = h[child], h[parent]
		parent = child
	}
}

func findMatchRanges(path string, positions []int) [][2]int {
	offsets := make([]int, 0, len(path)+1)
	for offset := range path {
		offsets = append(offsets, offset)
	}
	offsets = append(offsets, len(path))
	slices.Sort(positions)
	ranges := make([][2]int, 0, len(positions))
	for _, pos := range positions {
		start, end := offsets[pos], offsets[pos+1]
		if len(ranges) > 0 && ranges[len(ranges)-1][1] == start {
			ranges[len(ranges)-1][1] = end
		} else {
			ranges = append(ranges, [2]int{start, end})
		}
	}
	return ranges
}
