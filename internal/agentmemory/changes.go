package agentmemory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/redact"
)

type Change struct {
	ID            string   `json:"id"`
	CreatedAt     int64    `json:"created_at"`
	Author        string   `json:"author"`
	Kind          string   `json:"kind"`
	Before        []string `json:"before"`
	After         []string `json:"after"`
	ArchiveBefore []string `json:"archive_before"`
	ArchiveAfter  []string `json:"archive_after"`
	CanUndo       bool     `json:"can_undo"`
	Undone        bool     `json:"undone"`
	UndoReason    string   `json:"undo_reason,omitempty"`
}

func publicLines(items []Fragment, hidden map[string]bool) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if len(hidden) > 0 && hidden[digest(item.Text)] {
			continue
		}
		result = append(result, redact.String(item.Text))
	}
	return result
}

func (s *Store) sources(key Key) (map[string][]Source, error) {
	all := map[string][]Source{}
	if s.ledger == nil {
		return all, nil
	}
	origins, err := s.origins(key)
	if err != nil {
		return nil, err
	}
	extra, err := s.ledger.ExtraMemorySources(key)
	if err != nil {
		return nil, err
	}
	for id, source := range origins {
		all[id] = append([]Source{source}, extra[id]...)
	}
	return all, nil
}

func (s *Store) historyState(key Key) (string, files, map[string][]Source, []Record, error) {
	dir, err := s.prepare(key)
	if err != nil || s.ledger == nil {
		return dir, files{}, nil, nil, err
	}
	current, err := readMemory(dir)
	if err != nil {
		return "", files{}, nil, nil, err
	}
	sources, err := s.sources(key)
	if err != nil {
		return "", files{}, nil, nil, err
	}
	records, err := s.ledger.MemoryChanges(key, false)
	return dir, current, sources, records, err
}

func (s *Store) Changes(key Key) ([]Change, error) {
	return s.changes(key, false)
}

func (w AgentWriter) Changes(key Key) ([]Change, error) {
	return w.store.changes(key, true)
}

func (s *Store) changes(key Key, asAgent bool) ([]Change, error) {
	defer s.lock(key)()
	_, current, sources, records, err := s.historyState(key)
	if err != nil {
		return nil, err
	}
	hidden := map[string]bool{}
	if asAgent && s.ledger != nil {
		removed, err := s.ledger.RemovedMemoryDigests(key)
		if err != nil {
			return nil, err
		}
		for _, id := range removed {
			hidden[id] = true
		}
		// The journal can outlive the file revisions and their removal marks.
		for i := range records {
			if !records[i].Undone {
				for id := range records[i].Sources.Mark {
					hidden[id] = true
				}
			}
		}
	}
	out := make([]Change, 0, len(records))
	for i := range records {
		r := &records[i]
		_, refusal := r.reverse(current, sources)
		item := Change{ID: r.ID, CreatedAt: r.CreatedAt, Author: r.Author, Kind: r.Kind,
			Before: publicLines(r.Lines.Before, hidden), After: publicLines(r.Lines.After, hidden),
			ArchiveBefore: publicLines(r.Archive.Before, hidden), ArchiveAfter: publicLines(r.Archive.After, hidden),
			Undone: r.Undone, CanUndo: refusal == nil}
		if refusal != nil {
			item.UndoReason = refusal.Error()
		}
		out = append(out, item)
	}
	return out, nil
}

func (r *Record) reverse(current files, sources map[string][]Source) (files, error) {
	if r.Undone || r.Kind == kindUndo {
		return files{}, ErrAlreadyBack
	}
	for _, items := range [][]Fragment{r.Lines.Before, r.Lines.After, r.Archive.Before, r.Archive.After} {
		if slices.ContainsFunc(items, func(item Fragment) bool { return IsRule(item.Text) }) {
			return files{}, ErrRuleProtected
		}
	}
	active, err := r.Lines.reverse(current.active)
	if err != nil {
		return files{}, err
	}
	archive, err := r.Archive.reverse(current.archive)
	if err != nil {
		return files{}, err
	}
	for _, id := range r.Sources.Survivors {
		if !slices.ContainsFunc(lines(current.active), func(line string) bool { return digest(line) == id }) {
			return files{}, ErrChangedAgain
		}
	}
	for id, want := range r.Sources.After {
		if !slices.Equal(want, sources[id]) {
			return files{}, ErrChangedAgain
		}
	}
	if active != current.active && !fits(active) {
		return files{}, ErrBudgetExceeded
	}
	return files{active, archive}, nil
}

func (s *Store) Undo(key Key, id string) (Document, error) {
	defer s.lock(key)()
	dir, current, sources, records, err := s.historyState(key)
	if err != nil {
		return Document{}, err
	}
	for i := range records {
		r := &records[i]
		if r.ID != id {
			continue
		}
		next, err := r.reverse(current, sources)
		if err != nil {
			return Document{}, err
		}
		inverse := Record{Author: operator, Kind: kindUndo, UndoOf: id, Sources: SourceDelta{
			Before: r.Sources.After, After: r.Sources.Before, Clear: r.Sources.Mark,
		}}
		if err := s.persist(key, dir, current, next, &inverse); err != nil {
			return Document{}, err
		}
		return s.describe(key, next.active)
	}
	return Document{}, os.ErrNotExist
}

func newSources() SourceDelta {
	return SourceDelta{Before: map[string][]Source{}, After: map[string][]Source{}, Mark: map[string][]Source{}}
}

func (d *SourceDelta) set(all map[string][]Source, id string, sources []Source) {
	if _, ok := d.Before[id]; !ok {
		d.Before[id] = all[id]
	}
	d.After[id] = sources
}

func (d *SourceDelta) move(all map[string][]Source, from, to string) {
	if from == to {
		return
	}
	moved := all[from]
	if len(moved) == 0 {
		return
	}
	previous, ok := d.After[to]
	if !ok {
		previous = all[to]
	}
	d.set(all, to, slices.Concat(previous, moved))
	d.set(all, from, nil)
}

func (d *SourceDelta) forget(all map[string][]Source, id string) {
	d.set(all, id, nil)
	d.Mark[id] = all[id]
	if len(d.Mark[id]) == 0 {
		d.Mark[id] = []Source{{}}
	}
}

func without(content string, remove map[string][]Source) string {
	rows := lines(content)
	kept := slices.DeleteFunc(
		rows,
		func(line string) bool { _, found := remove[digest(line)]; return found && !IsRule(line) },
	)
	if len(kept) == len(rows) {
		return content
	}
	return join(kept)
}

func (s *Store) saveUpdate(key Key, dir, old, content, kept, archived string, r *Record) error {
	archive, err := readFile(filepath.Join(dir, archiveFile))
	if err != nil {
		return err
	}
	next := files{kept, archive}
	if r.Kind == "" || r.Kind == kindRollback {
		if err := s.editedSources(key, old, content, r); err != nil {
			return err
		}
		if len(r.Sources.Mark) > 0 {
			next.archive = without(archive, r.Sources.Mark)
		}
	}
	if archived != "" {
		next.archive = join(append(lines(next.archive), lines(archived)...))
	}
	return s.persist(key, dir, files{old, archive}, next, r)
}

func (s *Store) editedSources(key Key, old, content string, r *Record) error {
	change := delta(old, content)
	if r.Kind == "" {
		switch {
		case len(change.Before) == 0:
			r.Kind = kindAdd
		case len(change.After) == 0:
			r.Kind = kindRemove
		default:
			r.Kind = kindEdit
		}
	}
	if len(change.Before) == 0 {
		return nil
	}
	all, err := s.sources(key)
	if err != nil {
		return err
	}
	r.Sources = newSources()
	for i, item := range change.Before {
		if IsRule(item.Text) || strings.TrimSpace(item.Text) == "" || item.Remaining > 0 {
			continue
		}
		id := digest(item.Text)
		if r.Kind != kindRollback && len(change.After) == len(change.Before) && !IsRule(change.After[i].Text) {
			r.Sources.move(all, id, digest(change.After[i].Text))
		} else if r.Author == operator {
			r.Sources.forget(all, id)
		} else {
			r.Sources.set(all, id, nil)
		}
	}
	return nil
}
