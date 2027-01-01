package agentmemory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

type Revision struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

func revisions(dir string) ([]Revision, error) {
	path := filepath.Join(dir, "revisions")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Revision{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid revisions directory")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	result := make([]Revision, 0, len(entries))
	for _, entry := range entries {
		seq, hash, ok := strings.Cut(strings.TrimSuffix(entry.Name(), ".md"), "-")
		if !ok || len(hash) != 64 || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		if _, err := strconv.ParseUint(seq, 10, 64); err != nil {
			continue
		}
		result = append(result, Revision{ID: entry.Name(), Digest: "sha256:" + hash})
	}
	slices.SortFunc(result, func(a, b Revision) int { return strings.Compare(a.ID, b.ID) })
	return result, nil
}

func saveRevision(dir, content string) error {
	history, err := revisions(dir)
	if err != nil {
		return err
	}
	hash := digest(content)
	var sequence uint64
	if len(history) > 0 {
		last := history[len(history)-1]
		if last.Digest == hash {
			return nil
		}
		seq, _, _ := strings.Cut(last.ID, "-")
		sequence, err = strconv.ParseUint(seq, 10, 64)
		if err != nil {
			return err
		}
	}
	path := filepath.Join(dir, "revisions")
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	id := fmt.Sprintf("%020d-%s.md", sequence+1, strings.TrimPrefix(hash, "sha256:"))
	if err := fileutil.AtomicWriteFile(filepath.Join(path, id), []byte(content), 0o600); err != nil {
		return err
	}
	for len(history) >= 50 {
		if err := fileutil.AtomicRemoveFile(filepath.Join(path, history[0].ID)); err != nil {
			return err
		}
		history = history[1:]
	}
	return nil
}

func (s *Store) History(key Key) ([]Revision, error) {
	defer s.lock(key)()
	dir, err := s.directory(key)
	if err != nil {
		return nil, err
	}
	return revisions(dir)
}

// PruneOutsideHistory keeps deletion records while an agent can still select the old revision.
// Read each revision once before the database transaction. Hold the document lock through pruning.
func (s *Store) PruneOutsideHistory(
	ctx context.Context, key Key, candidates map[string]bool, prune func(map[string]bool) error,
) error {
	defer s.lock(key)()
	dir, err := s.directory(key)
	if err != nil {
		return err
	}
	history, err := revisions(dir)
	if err != nil {
		return err
	}
	for _, revision := range history {
		if err := ctx.Err(); err != nil {
			return err
		}
		content, err := readFile(filepath.Join(dir, "revisions", revision.ID))
		if err != nil {
			return err
		}
		for _, line := range lines(content) {
			delete(candidates, digest(line))
		}
		if len(candidates) == 0 {
			return nil
		}
	}
	return prune(candidates)
}

func (s *Store) Rollback(key Key, revision string) (Document, error) {
	return s.rollback(key, revision, false)
}

func (s *Store) rollback(key Key, revision string, guardRules bool) (Document, error) {
	return s.update(key, func(string) (string, error) {
		dir, err := s.directory(key)
		if err != nil {
			return "", err
		}
		history, err := revisions(dir)
		if err != nil {
			return "", err
		}
		for _, item := range history {
			if item.ID == revision {
				content, err := readFile(filepath.Join(dir, "revisions", revision))
				if err != nil || !guardRules || s.ledger == nil {
					return content, err
				}
				removed, err := s.ledger.RemovedMemoryDigests(key)
				if err != nil {
					return "", err
				}
				return join(
					slices.DeleteFunc(
						lines(content),
						func(line string) bool { return !IsRule(line) && slices.Contains(removed, digest(line)) },
					),
				), nil
			}
		}
		return "", os.ErrNotExist
	}, false, guardRules, kindRollback)
}

func (s *Store) Retire(key Key, now time.Time) error {
	defer s.lock(key)()
	dir, err := s.directory(key)
	if err != nil {
		return err
	}
	target := dir + ".retired-" + now.UTC().Format("20060102T150405.000000000Z")
	if _, err := os.Lstat(target); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	moveErr := os.Rename(dir, target)
	if moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
		return moveErr
	}
	if s.ledger != nil {
		if err := s.ledger.RetireMemory(key); err != nil {
			if moveErr == nil {
				return errors.Join(err, os.Rename(target, dir))
			}
			return err
		}
	}
	if moveErr != nil {
		return nil
	}
	s.refreshIndex(key, dir)
	return fileutil.SyncDir(filepath.Dir(dir))
}
