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

type Entry struct {
	EntryDigest string `json:"entry_digest"`
	Text        string `json:"text"`
	Learned     bool   `json:"learned"`
	SessionID   string `json:"session_id,omitempty"`
	TurnID      string `json:"turn_id,omitempty"`
}

type Source struct {
	SessionID, TurnID, Quote string
	CreatedAt                int64
	// A non-nil digest stages the origin until the note is durable. An addition replaces nothing.
	PendingReplace *string
}

// Ledger stores provenance and deletion intents. Only Markdown supplies note text.
type Ledger interface {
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
	origins, err := s.origins(key)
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
		source, learned := origins[id]
		doc.Entries = append(
			doc.Entries,
			Entry{
				EntryDigest: id,
				Text:        redact.String(line),
				Learned:     learned,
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
	if err == nil {
		err = s.finishImport(key, dir)
	}
	if err != nil || s.ledger == nil {
		return dir, err
	}
	if err := s.finishLearning(key, dir); err != nil {
		return "", err
	}
	intents, err := s.ledger.MemoryIntents(key)
	if err != nil || len(intents) == 0 {
		return dir, err
	}
	if err := s.discardUnpublishedEdits(key, dir, intents); err != nil || len(intents) == 0 {
		return dir, err
	}
	for _, file := range []string{activeFile, archiveFile} {
		path := filepath.Join(dir, file)
		content, err := readFile(path)
		if err != nil {
			return "", err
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
				return "", err
			}
		}
	}
	for id := range intents {
		if err := s.ledger.CommitMemoryOrigin(key, id, "", Source{}); err != nil {
			return "", err
		}
	}
	s.refreshIndex(key, dir)
	return dir, nil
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

func (s *Store) beginRemoval(key Key, before, after, kept string) error {
	if s.ledger == nil || before == after {
		return nil
	}
	remaining := map[string]bool{}
	for _, line := range lines(after) {
		remaining[line] = true
	}
	removed := map[string]Source{}
	original := map[string]bool{}
	for _, line := range lines(before) {
		original[line] = true
		if remaining[line] || IsRule(line) || strings.TrimSpace(line) == "" {
			continue
		}
		id := digest(line)
		removed[id] = Source{}
	}
	if len(removed) == 0 {
		return nil
	}
	origins, err := s.origins(key)
	if err != nil {
		return err
	}
	for id := range removed {
		removed[id] = origins[id]
	}
	target := ""
	for line := range remaining {
		if !original[line] {
			target = digest(kept)
			break
		}
	}
	return s.ledger.BeginMemoryRemoval(key, removed, target)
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
	for _, file := range []string{activeFile, archiveFile} {
		path := filepath.Join(dir, file)
		content, err := readFile(path)
		if err != nil {
			return Document{}, err
		}
		next, replacement, changed, err := changeNoteLines(content, id, text)
		if err != nil {
			return Document{}, err
		}
		if !changed {
			continue
		}
		updated := join(next)
		if file == activeFile && !fits(updated) && text != "" {
			return Document{}, ErrBudgetExceeded
		}
		origins, err := s.origins(key)
		if err != nil {
			return Document{}, err
		}
		if text == "" && s.ledger != nil {
			if err := s.ledger.BeginMemoryRemoval(key, map[string]Source{id: origins[id]}, ""); err != nil {
				return Document{}, err
			}
			return s.read(key, file)
		}
		nextID := digest(replacement)
		source, learned := origins[id]
		moveOrigin := learned && id != nextID
		if moveOrigin {
			if err := s.stageEntryEdit(key, dir, id, nextID, source); err != nil {
				return Document{}, err
			}
		}
		if err := s.writeEntryChange(dir, file, content, updated); err != nil {
			return Document{}, err
		}
		if moveOrigin {
			if err := s.ledger.CommitMemoryOrigin(key, id, nextID, source); err != nil {
				return Document{}, err
			}
		}
		s.refreshIndex(key, dir)
		return s.describe(key, updated)
	}
	return Document{}, ErrConflict
}

func (s *Store) writeEntryChange(dir, file, content, updated string) error {
	if file == activeFile {
		_, err := s.save(dir, content, updated, "")
		return err
	}
	return fileutil.AtomicWriteFile(filepath.Join(dir, file), []byte(updated), 0o600)
}

func (s *Store) stageEntryEdit(key Key, dir, oldID, nextID string, source Source) error {
	// Recovery uses the new digest as proof that the edit reached disk.
	present, err := hasMemoryDigest(dir, nextID)
	if err != nil {
		return err
	}
	if present {
		return ErrConflict
	}
	source.PendingReplace = &oldID
	return s.ledger.CommitMemoryOrigin(key, "", nextID, source)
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
		if _, err := s.save(dir, content, join(kept), join(expired)); err != nil {
			return err
		}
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
