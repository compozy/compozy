package changes

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/projectfiles"
)

type untrackedRead struct {
	content projectfiles.Content
	state   fileState
	err     error
}

// addUntracked counts the lines of the untracked files. It returns the states of the files that it
// read and that a summary can list, so that their fingerprints need no second read.
func (e *GitEngine) addUntracked(
	ctx context.Context,
	root projectfiles.Root,
	untracked []string,
	files map[string]FileChange,
	totals *Totals,
) (map[string]fileState, error) {
	known := map[string]fileState{}
	budget := 64 << 20
	started := time.Now()
	counted := 0
	batch := make([]string, 0, fileReadConcurrency)
	process := func() {
		results := make([]untrackedRead, len(batch))
		canRead := budget > 0 && time.Since(started) < 3*time.Second
		if canRead {
			var work sync.WaitGroup
			for i, path := range batch {
				work.Go(func() {
					results[i].content, results[i].state, results[i].err = e.readFile(ctx, root, path)
				})
			}
			work.Wait()
		}
		for i, path := range batch {
			f := FileChange{Path: path, Status: untrackedStatus}
			c := results[i].content
			read := canRead && results[i].err == nil
			if read && len(known) < FileLimit {
				known[path] = results[i].state
			}
			if read && c.Kind == projectfiles.ContentKindText && !c.Truncated &&
				len(c.Text) <= budget {
				budget -= len(c.Text)
				f.Additions = countLines(c.Text)
			} else {
				totals.Partial = true
				f.Binary = c.Kind == projectfiles.ContentKindBinary || c.Kind == projectfiles.ContentKindImage
			}
			files[path] = f
		}
		batch = batch[:0]
	}
	for _, path := range untracked {
		if counted >= 100000 {
			totals.Partial = true
			break
		}
		counted++
		batch = append(batch, path)
		if len(batch) == cap(batch) {
			process()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if len(batch) > 0 {
		process()
	}
	return known, ctx.Err()
}

// countLines counts a last line without a line end, as Git does.
func countLines(text string) int {
	lines := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		lines++
	}
	return lines
}
