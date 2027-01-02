package agentmemory

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/redact"
)

const (
	activeFile  = "MEMORY.md"
	archiveFile = "archive.md"
)

type SourceLink struct {
	SessionID string `json:"session_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
	ImportID  string `json:"import_id,omitempty"`
}
type Entry struct {
	Sources     []SourceLink `json:"sources,omitempty"`
	EntryDigest string       `json:"entry_digest"`
	Text        string       `json:"text"`
	Learned     bool         `json:"learned"`
	SessionID   string       `json:"session_id,omitempty"`
	TurnID      string       `json:"turn_id,omitempty"`
}

type Source struct {
	SessionID, TurnID, Quote, ImportID string
	CreatedAt                          int64
	// A non-nil digest stages the origin until the note is durable. An addition replaces nothing.
	PendingReplace *string
}

// Ledger stores provenance and deletion intents. Only Markdown supplies note text.
type Ledger interface {
	Journal
	MemoryOrigins(Key) (map[string]Source, error)
	RemovedMemoryDigests(Key) ([]string, error)
	MemoryIntents(Key) (map[string]string, error)
	DiscardMemoryEdit(Key, string) error
	MemoryRemoved(Key, Source) (bool, error)
	BeginMemoryRemoval(Key, map[string]Source, string) error
	CommitMemoryOrigin(Key, string, string, Source) error
}

func (s *Store) origins(key Key) (map[string]Source, error) {
	if s.ledger == nil {
		return nil, nil
	}
	return s.ledger.MemoryOrigins(key)
}

func (s *Store) describe(key Key, content string) (Document, error) {
	origins, err := s.sources(key)
	if err != nil {
		return Document{}, err
	}
	doc := document(content)
	doc.Entries = []Entry{}
	for _, line := range lines(content) {
		if IsRule(line) || strings.TrimSpace(line) == "" {
			continue
		}
		id := digest(line)
		var source Source
		var links []SourceLink
		for _, item := range origins[id] {
			if source.SessionID == "" && item.SessionID != "" {
				source = item
			}
			links = append(links, SourceLink{SessionID: item.SessionID, TurnID: item.TurnID, ImportID: item.ImportID})
		}
		doc.Entries = append(
			doc.Entries,
			Entry{
				EntryDigest: id,
				Text:        redact.String(line),
				Learned:     source.SessionID != "",
				Sources:     links,
				SessionID:   source.SessionID,
				TurnID:      source.TurnID,
			},
		)
	}
	return doc, nil
}

// prepare runs under the document lock. Both files can contain the same note after interrupted archival.
func (s *Store) prepare(key Key) (string, error) {
	dir, err := s.directory(key)
	if err != nil {
		return "", err
	}
	// A committed import can have a staged change, even after the file write.
	if s.ledger != nil {
		if err := s.reconcile(key, dir); err != nil {
			return "", err
		}
	}
	if err := s.finishImport(key, dir); err != nil || s.ledger == nil {
		return dir, err
	}
	if err := s.finishLearning(key, dir); err != nil {
		return "", err
	}
	return dir, s.finishRemovals(key, dir)
}

func (s *Store) finishRemovals(key Key, dir string) error {
	intents, err := s.ledger.MemoryIntents(key)
	if err != nil || len(intents) == 0 {
		return err
	}
	if err := s.discardUnpublishedEdits(key, dir, intents); err != nil || len(intents) == 0 {
		return err
	}
	for _, file := range []string{activeFile, archiveFile} {
		path := filepath.Join(dir, file)
		content, err := readFile(path)
		if err != nil {
			return err
		}
		all := lines(content)
		kept := all[:0]
		for _, line := range all {
			if _, remove := intents[digest(line)]; IsRule(line) || !remove {
				kept = append(kept, line)
			}
		}
		if len(kept) != len(all) {
			if err := fileutil.AtomicWriteFile(path, []byte(join(kept)), 0o600); err != nil {
				return err
			}
		}
	}
	for id := range intents {
		if err := s.ledger.CommitMemoryOrigin(key, id, "", Source{}); err != nil {
			return err
		}
	}
	s.refreshIndex(key, dir)
	return nil
}

func (s *Store) discardUnpublishedEdits(key Key, dir string, intents map[string]string) error {
	// Pure deletions survive a crash. An edit removes the old note only after
	// the atomic write published its replacement.
	active, err := readFile(filepath.Join(dir, activeFile))
	if err != nil {
		return err
	}
	current := digest(active)
	for id, target := range intents {
		if target != "" && target != current {
			if err := s.ledger.DiscardMemoryEdit(key, id); err != nil {
				return err
			}
			delete(intents, id)
		}
	}
	return nil
}

func (s *Store) Archive(key Key) (Document, error) {
	defer s.lock(key)()
	return s.read(key, archiveFile)
}

func (s *Store) EditEntry(key Key, entryDigest, text string) (Document, error) {
	text = redact.String(strings.TrimSpace(text))
	if text == "" || strings.ContainsAny(text, "\r\n") {
		return Document{}, errors.New("invalid memory entry")
	}
	if utf8.RuneCountInString(text) > MaxEntryCharacters {
		return Document{}, ErrEntryTooLarge
	}
	if IsRule(text) || strings.HasPrefix(text, "[rule]") {
		return Document{}, ErrRuleProtected
	}
	return s.changeEntry(key, entryDigest, text)
}

func (s *Store) ForgetEntry(key Key, entryDigest string) (Document, error) {
	return s.changeEntry(key, entryDigest, "")
}

func changeNoteLines(content, id, text string) ([]string, string, bool, error) {
	all := lines(content)
	next := make([]string, 0, len(all))
	var changed bool
	var replacement string
	for _, line := range all {
		if digest(line) != id || strings.TrimSpace(line) == "" {
			next = append(next, line)
			continue
		}
		if IsRule(line) {
			return nil, "", false, ErrRuleProtected
		}
		changed = true
		if text != "" {
			replacement = editNote(line, text)
			next = append(next, replacement)
		}
	}
	return next, replacement, changed, nil
}

func (s *Store) changeEntry(key Key, id, text string) (Document, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return Document{}, err
	}
	old, err := readMemory(dir)
	if err != nil {
		return Document{}, err
	}
	for i, content := range []string{old.active, old.archive} {
		next, replacement, changed, err := changeNoteLines(content, id, text)
		if err != nil {
			return Document{}, err
		}
		if !changed {
			continue
		}
		updated := join(next)
		inActive := i == 0
		if inActive && !fits(updated) && text != "" {
			return Document{}, ErrBudgetExceeded
		}
		all, err := s.sources(key)
		if err != nil {
			return Document{}, err
		}
		nextFiles := old
		r := Record{Author: operator, Kind: kindEdit, Sources: newSources()}
		switch {
		case text == "":
			r.Kind = kindRemove
			r.Sources.forget(all, id)
			nextFiles = files{without(old.active, r.Sources.Mark), without(old.archive, r.Sources.Mark)}
		case inActive:
			nextFiles.active = updated
		default:
			nextFiles.archive = updated
		}
		if text != "" {
			nextID := digest(replacement)
			if nextID != id && len(all[id]) > 0 && old.containsDigest(nextID) {
				return Document{}, ErrConflict
			}
			r.Sources.move(all, id, nextID)
		}
		if err := s.persist(key, dir, old, nextFiles, &r); err != nil {
			return Document{}, err
		}
		return s.describe(key, updated)
	}
	return Document{}, ErrConflict
}

func editNote(line, text string) string {
	parts := strings.SplitN(line, " · ", 3)
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "- ") {
		return text
	}
	if _, err := time.Parse(time.DateOnly, strings.TrimPrefix(parts[0], "- ")); err != nil {
		return text
	}
	if _, date, ok := strings.Cut(parts[2], " · until "); ok {
		text += " · until " + date
	}
	return parts[0] + " · " + parts[1] + " · " + text
}

// ArchiveExpired preserves the existing overflow archive and all operator rules.
func (s *Store) ArchiveExpired(key Key, now time.Time) error {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return err
	}
	content, err := readFile(filepath.Join(dir, activeFile))
	if err != nil {
		return err
	}
	var kept, expired []string
	for _, line := range lines(content) {
		if expiredNote(line, now) {
			expired = append(expired, line)
		} else {
			kept = append(kept, line)
		}
	}
	if len(expired) > 0 {
		return s.saveUpdate(
			key,
			dir,
			content,
			join(kept),
			join(kept),
			join(expired),
			&Record{Author: daemon, Kind: kindArchive},
		)
	}
	s.refreshIndex(key, dir)
	return nil
}

func expiredNote(line string, now time.Time) bool {
	if IsRule(line) {
		return false
	}
	_, until, ok := strings.Cut(line, " · until ")
	if !ok {
		return false
	}
	_, err := time.Parse(time.DateOnly, until)
	return err == nil && until < now.Format(time.DateOnly)
}
