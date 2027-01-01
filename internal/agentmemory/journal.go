package agentmemory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

const (
	operator     = "operator"
	daemon       = "daemon"
	agent        = "agent"
	kindAdd      = "add"
	kindEdit     = "edit"
	kindRemove   = "remove"
	kindMerge    = "merge"
	kindUndo     = "undo"
	kindArchive  = "archive"
	kindRollback = "rollback"
)

var (
	ErrChangedAgain = errors.New("memory_changed_again")
	ErrAlreadyBack  = errors.New("memory_already_back")
)

type Journal interface {
	ExtraMemorySources(Key) (map[string][]Source, error)
	StageMemoryChange(Key, *Record) error
	ApplyMemoryChange(Key, *Record) error
	DiscardMemoryChange(Key, string) error
	MemoryChanges(Key, bool) ([]Record, error)
	PendingMemoryKeys(context.Context) ([]Key, error)
	RetireMemory(Key) error
	LastMemoryTidy(Key) (string, error)
	SetMemoryTidy(Key, string, int64) error
}

// Record contains only the affected lines, archive entries and provenance.
type Record struct {
	ID, Author, Kind, UndoOf string
	CreatedAt                int64
	Undone                   bool
	Lines, Archive           Delta
	Sources                  SourceDelta
}

type SourceDelta struct {
	Before, After map[string][]Source
	Mark, Clear   map[string][]Source
	Survivors     []string
}

type Fragment struct {
	At        int
	Text      string
	Remaining int
}

type Delta struct {
	From, To      string
	Before, After []Fragment
	NoNewline     bool
}

func counts(rows []string) map[string]int {
	m := map[string]int{}
	for _, line := range rows {
		m[line]++
	}
	return m
}

func difference(rows, other []string) []Fragment {
	left := counts(other)
	var changed []Fragment
	for i, line := range rows {
		if left[line] > 0 {
			left[line]--
			continue
		}
		changed = append(changed, Fragment{At: i, Text: line})
	}
	return changed
}

func delta(old, next string) Delta {
	d := Delta{From: digest(old), To: digest(next), NoNewline: !strings.HasSuffix(old, "\n")}
	if old == next {
		return d
	}
	a, b := lines(old), lines(next)
	d.Before, d.After = difference(a, b), difference(b, a)
	if len(d.Before)+len(d.After) == 0 && !slices.Equal(a, b) {
		for i, line := range a {
			if line != b[i] {
				d.Before = append(d.Before, Fragment{At: i, Text: line})
				d.After = append(d.After, Fragment{At: i, Text: b[i]})
			}
		}
	}
	totals := counts(b)
	for i := range d.Before {
		d.Before[i].Remaining = totals[d.Before[i].Text]
	}
	for i := range d.After {
		d.After[i].Remaining = totals[d.After[i].Text]
	}
	return d
}

func (d *Delta) reverse(current string) (string, error) {
	if d.From == d.To {
		return current, nil
	}
	rows := lines(current)
	totals := counts(rows)
	for _, item := range d.After {
		if totals[item.Text] != item.Remaining {
			return "", ErrChangedAgain
		}
	}
	for _, item := range d.Before {
		if totals[item.Text] > item.Remaining {
			return "", ErrAlreadyBack
		}
		if totals[item.Text] < item.Remaining {
			return "", ErrChangedAgain
		}
	}
	for i := len(d.After) - 1; i >= 0; i-- {
		item := d.After[i]
		at := item.At
		if at >= len(rows) || rows[at] != item.Text {
			at = slices.Index(rows, item.Text)
		}
		if at < 0 {
			return "", ErrChangedAgain
		}
		rows = slices.Delete(rows, at, at+1)
	}
	for _, item := range d.Before {
		rows = slices.Insert(rows, min(item.At, len(rows)), item.Text)
	}
	result := join(rows)
	if d.NoNewline && digest(current) == d.To {
		result = strings.TrimSuffix(result, "\n")
	}
	return result, nil
}

type files struct{ active, archive string }

func readMemory(dir string) (files, error) {
	active, err := readFile(filepath.Join(dir, activeFile))
	if err != nil {
		return files{}, err
	}
	archive, err := readFile(filepath.Join(dir, archiveFile))
	return files{active, archive}, err
}

func (s *Store) persist(key Key, dir string, old, next files, r *Record) error {
	if old == next && len(r.Sources.After) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if old.active != next.active {
		if err := saveRevision(dir, redact.String(old.active)); err != nil {
			return err
		}
	}
	if s.ledger != nil {
		id, err := store.NewID("")
		if err != nil {
			return err
		}
		r.ID = "chg_" + id
		r.CreatedAt = time.Now().UnixMilli()
		r.Lines = delta(old.active, next.active)
		r.Archive = delta(old.archive, next.archive)
		if err := s.ledger.StageMemoryChange(key, r); err != nil {
			return err
		}
	}
	if err := writeChanged(dir, archiveFile, old.archive, next.archive); err != nil {
		return err
	}
	if err := writeChanged(dir, activeFile, old.active, next.active); err != nil {
		return err
	}
	if old.active != next.active {
		if err := saveRevision(dir, redact.String(next.active)); err != nil {
			return err
		}
	}
	if s.ledger != nil {
		if err := s.ledger.ApplyMemoryChange(key, r); err != nil {
			return err
		}
	}
	s.refreshIndex(key, dir)
	return nil
}

func writeChanged(dir, name, old, next string) error {
	if old == next {
		return nil
	}
	path := filepath.Join(dir, name)
	current, err := readFile(path)
	if err != nil {
		return err
	}
	if current != old {
		return ErrConflict
	}
	return fileutil.AtomicWriteFile(path, []byte(next), 0o600)
}

// Recover reconciles staged writes even if the affected agent never starts again.
func (s *Store) Recover(ctx context.Context) error {
	keys, err := s.ledger.PendingMemoryKeys(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		unlock := s.lock(key)
		_, err := s.prepare(key)
		unlock()
		if err != nil {
			failures = append(
				failures,
				fmt.Errorf("agent %q in profile %q, origin %q: %w", key.Agent, key.ProfileID, key.Origin, err),
			)
		}
	}
	return errors.Join(failures...)
}

func (s *Store) reconcile(key Key, dir string) error {
	pending, err := s.ledger.MemoryChanges(key, true)
	if err != nil || len(pending) == 0 {
		return err
	}
	r := &pending[0]
	current, err := readMemory(dir)
	if err != nil {
		return err
	}
	active, archive := digest(current.active), digest(current.archive)
	// The archive is first. A partial write can only have changed that file.
	if active == r.Lines.To && archive == r.Archive.To {
		if r.Lines.From != active {
			if err := saveRevision(dir, redact.String(current.active)); err != nil {
				return err
			}
		}
		if err := s.ledger.ApplyMemoryChange(key, r); err != nil {
			return err
		}
	} else {
		// Preserve external edits. Only reverse our own exact archive write.
		if archive == r.Archive.To && archive != r.Archive.From && active != r.Lines.To {
			previous, err := r.Archive.reverse(current.archive)
			if err != nil {
				return err
			}
			if digest(previous) != r.Archive.From {
				return ErrConflict
			}
			if err := writeChanged(dir, archiveFile, current.archive, previous); err != nil {
				return err
			}
		}
		if err := s.ledger.DiscardMemoryChange(key, r.ID); err != nil {
			return err
		}
	}
	s.refreshIndex(key, dir)
	return nil
}
