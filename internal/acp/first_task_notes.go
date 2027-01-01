package acp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/redact"
)

// CaptureNotes keeps only the numbered excerpts that callbacks can read after consent.
func (s *FirstTaskScope) CaptureNotes(
	ctx context.Context,
	tracked []string,
	limit int,
) (map[string]string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.Paths = []string{}
	s.captured = make(map[string]firstTaskFile)
	files := make(map[string]string)
	count := 0
	for _, path := range tracked {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if !filepath.IsLocal(path) {
			continue
		}
		file, err := fileutil.OpenRegularFile(filepath.Join(s.Root, filepath.FromSlash(path)))
		if err != nil {
			continue
		}
		snapshot, err := noteExcerpt(ctx, file)
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		if err != nil || snapshot.text == "" {
			continue
		}
		count++
		if count <= limit {
			s.Paths = append(s.Paths, path)
			s.captured[path] = snapshot
			files[path] = snapshot.text
		}
	}
	return files, count, nil
}

func noteExcerpt(ctx context.Context, f *os.File) (snapshot firstTaskFile, err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	snapshot.info, err = f.Stat()
	if err != nil {
		return snapshot, err
	}
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 8<<20)
	var out strings.Builder
	var previous string
	last := 0
	for n := 1; lines.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		line := lines.Text()
		hit := strings.Contains(line, "TODO") || strings.Contains(line, "FIXME")
		if hit || (last > 0 && n == last+1) {
			if hit && n > 1 && last < n-1 && previous != "" && len(previous) < 256 {
				fmt.Fprintf(&out, "%d: %s\n", n-1, previous)
			}
			fmt.Fprintf(&out, "%d: %s\n", n, line)
			if hit {
				last = n
			} else {
				last = 0
			}
			if out.Len() >= FirstTaskFileLimit {
				break
			}
		}
		previous = line
	}
	if err := lines.Err(); err != nil {
		return snapshot, err
	}
	text := redact.String(out.String())
	snapshot.text = strings.ToValidUTF8(text[:min(len(text), FirstTaskFileLimit)], "")
	return snapshot, nil
}
