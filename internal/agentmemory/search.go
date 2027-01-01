package agentmemory

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"

	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store/searchdb"
)

type SearchResult struct {
	SessionID string  `json:"session_id,omitempty"`
	Source    string  `json:"source"`
	File      string  `json:"file"`
	Line      int     `json:"line"`
	Text      string  `json:"text"`
	Score     float64 `json:"score"`
}

type IndexProvider func() *searchdb.Store

func (s *Store) currentIndex() *searchdb.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index == nil {
		return nil
	}
	return s.index()
}

func memoryNotes(dir string) ([]searchdb.MemoryNote, error) {
	var notes []searchdb.MemoryNote
	seen := map[string]bool{}
	for _, file := range []string{activeFile, archiveFile} {
		content, err := readFile(filepath.Join(dir, file))
		if err != nil {
			return nil, err
		}
		for i, line := range lines(content) {
			text := redact.String(line)
			id := digest(text)
			if seen[id] || strings.TrimSpace(text) == "" {
				continue
			}
			seen[id] = true
			notes = append(
				notes,
				searchdb.MemoryNote{
					Digest:   id,
					Line:     i + 1,
					Text:     text,
					Rule:     IsRule(line),
					Archived: file == archiveFile,
				},
			)
		}
	}
	return notes, nil
}

func (s *Store) refreshIndex(key Key, dir string) {
	index := s.currentIndex()
	if index == nil {
		return
	}
	notes, err := memoryNotes(dir)
	if err == nil {
		_, err = index.SyncMemory(context.Background(), searchdb.MemoryScope(key), notes)
	}
	if err != nil {
		slog.Warn("agent memory index needs a rebuild", "profile_id", key.ProfileID)
	}
}

// SearchReady reports whether the index matches the current notes and archive.
func (s *Store) SearchReady(ctx context.Context, key Key) bool {
	defer s.lock(key)()
	index := s.currentIndex()
	if index == nil {
		return false
	}
	dir, err := s.directory(key)
	if err != nil {
		return false
	}
	notes, err := memoryNotes(dir)
	if err != nil {
		return false
	}
	ready, err := index.MemoryReady(ctx, searchdb.MemoryScope(key), notes)
	return err == nil && ready
}

func (s *Store) Search(key Key, query string) ([]SearchResult, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return nil, err
	}
	notes, err := memoryNotes(dir)
	if err != nil {
		return nil, err
	}
	index := s.currentIndex()
	found, err := index.FindMemory(context.Background(), searchdb.MemoryScope(key), notes, query, false, nil)
	if err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0, len(found))
	for _, note := range found {
		file := activeFile
		if note.Archived {
			file = archiveFile
		}
		results = append(
			results,
			SearchResult{Source: "memory", File: file, Line: note.Line, Text: note.Text, Score: note.Score},
		)
	}
	return results, nil
}

// Recall excludes startup notes and never sends archived text or rules to the model.
func (s *Store) Recall(ctx context.Context, key Key, query, startup string, now time.Time) (string, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return "", err
	}
	index := s.currentIndex()
	if index == nil {
		return "", nil
	}
	notes, err := memoryNotes(dir)
	if err != nil {
		return "", err
	}
	excluded := map[string]bool{}
	for _, line := range lines(startup) {
		excluded[digest(line)] = true
	}
	for _, note := range notes {
		if expiredNote(note.Text, now) {
			excluded[note.Digest] = true
		}
	}
	found, err := index.FindMemory(ctx, searchdb.MemoryScope(key), notes, query, true, excluded)
	if err != nil {
		return "", err
	}
	result := make([]string, 0, len(found))
	for _, note := range found {
		result = append(result, note.Text)
	}
	return strings.Join(result, "\n"), nil
}

// Replace rewrites every matching line.
func (s *Store) Replace(key Key, match, text string) (Document, error) {
	return s.replace(key, match, text, false)
}

func (s *Store) replace(key Key, match, text string, guardRules bool) (Document, error) {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\r\n") {
		return Document{}, errors.New("invalid memory entry")
	}
	if utf8.RuneCountInString(text) > MaxEntryCharacters {
		return Document{}, ErrEntryTooLarge
	}
	return s.update(key, func(old string) (string, error) {
		if match == "" {
			return "", errors.New("memory match is required")
		}
		all := lines(old)
		for i, line := range all {
			if strings.Contains(line, match) {
				replacement := redact.String(strings.ReplaceAll(line, match, text))
				if entryCharacters(replacement) > MaxEntryCharacters {
					return "", ErrEntryTooLarge
				}
				all[i] = replacement
			}
		}
		return join(all), nil
	}, true, guardRules, "")
}

// Remove deletes every matching line.
func (s *Store) Remove(key Key, match string) (Document, int, error) {
	return s.remove(key, match, false)
}

func (s *Store) remove(key Key, match string, guardRules bool) (Document, int, error) {
	removed := 0
	doc, err := s.update(key, func(old string) (string, error) {
		if match == "" {
			return "", errors.New("memory match is required")
		}
		kept := make([]string, 0)
		for _, line := range lines(old) {
			if strings.Contains(line, match) {
				removed++
				continue
			}
			kept = append(kept, line)
		}
		return join(kept), nil
	}, true, guardRules, "")
	if err != nil {
		return Document{}, 0, err
	}
	return doc, removed, nil
}

// AgentWriter is the store as an agent may write it. Every method keeps the
// operator rules exactly as they are and fails with ErrRuleProtected otherwise.
type AgentWriter struct{ store *Store }

// AsAgent returns the write surface for a caller that acts as the agent itself.
func (s *Store) AsAgent() AgentWriter { return AgentWriter{store: s} }

func (w AgentWriter) Add(key Key, now time.Time, scope, text, until string) (Document, error) {
	return w.store.add(key, now, scope, text, until, true)
}

func (w AgentWriter) Replace(key Key, match, text string) (Document, error) {
	return w.store.replace(key, match, text, true)
}

func (w AgentWriter) Remove(key Key, match string) (Document, int, error) {
	return w.store.remove(key, match, true)
}

func (w AgentWriter) Write(key Key, content, expectedDigest string) (Document, error) {
	return w.store.write(key, content, expectedDigest, true)
}

func (w AgentWriter) Rollback(key Key, revision string) (Document, error) {
	return w.store.rollback(key, revision, true)
}
