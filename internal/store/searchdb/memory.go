package searchdb

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

type MemoryScope struct{ ProfileID, Origin, Agent string }

type MemoryNote struct {
	Digest, Text   string
	Archived, Rule bool
	Line           int
	Score          float64
}

// OpenWithMemoryScrub schedules WAL cleanup on the index worker after a memory deletion.
func OpenWithMemoryScrub(ctx context.Context, path string, request func()) (*Store, error) {
	s, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	s.requestMemoryScrub = request
	return s, nil
}

// DeleteProfileMemoryNotes removes the profile from the content and full-text tables.
func (s *Store) DeleteProfileMemoryNotes(ctx context.Context, profileID string) error {
	err := s.write(ctx, "remove profile memory index", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.DeleteProfileMemoryNotes(ctx, profileID)
	})
	if err == nil && s.requestMemoryScrub != nil {
		s.requestMemoryScrub()
	}
	return err
}

func (s *Store) IndexedMemoryProfiles(ctx context.Context) ([]string, error) {
	return sqlcgen.New(s.readDB).IndexedMemoryProfiles(ctx)
}

func (s *Store) replaceMemory(ctx context.Context, k MemoryScope, notes []MemoryNote) error {
	return s.write(ctx, "replace memory index", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.ClearMemoryNotes(ctx, sqlcgen.ClearMemoryNotesParams{
			ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
		}); err != nil {
			return err
		}
		for _, note := range notes {
			var archived int64
			if note.Archived {
				archived = 1
			}
			if err := q.AddMemoryNote(ctx, sqlcgen.AddMemoryNoteParams{
				ProfileID:   k.ProfileID,
				Origin:      k.Origin,
				AgentName:   k.Agent,
				EntryDigest: note.Digest,
				Archived:    archived,
				Content:     note.Text,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// SyncMemory compares the index with the ordered Markdown entries. A repaired index serves recall on the next turn.
func (s *Store) SyncMemory(ctx context.Context, k MemoryScope, notes []MemoryNote) (bool, error) {
	rows, err := s.memoryDigests(ctx, k)
	if err != nil {
		return false, err
	}
	if memoryMatches(rows, notes) {
		return true, nil
	}
	if err := s.replaceMemory(ctx, k, notes); err != nil {
		return false, err
	}
	if s.requestMemoryScrub != nil && removedNote(rows, notes) {
		s.requestMemoryScrub()
	}
	return false, nil
}

func removedNote(rows []sqlcgen.ListMemoryDigestsRow, notes []MemoryNote) bool {
	if len(rows) > len(notes) {
		return true
	}
	if memoryMatches(rows, notes[:len(rows)]) {
		return false
	}
	current := make(map[string]bool, len(notes))
	for _, note := range notes {
		current[note.Digest] = true
	}
	return slices.ContainsFunc(rows, func(row sqlcgen.ListMemoryDigestsRow) bool {
		return !current[row.EntryDigest]
	})
}

// MemoryReady compares both files without changing the index.
func (s *Store) MemoryReady(ctx context.Context, k MemoryScope, notes []MemoryNote) (bool, error) {
	rows, err := s.memoryDigests(ctx, k)
	return err == nil && memoryMatches(rows, notes), err
}

func (s *Store) memoryDigests(ctx context.Context, k MemoryScope) ([]sqlcgen.ListMemoryDigestsRow, error) {
	return sqlcgen.New(s.readDB).ListMemoryDigests(ctx, sqlcgen.ListMemoryDigestsParams{
		ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
	})
}

func memoryMatches(rows []sqlcgen.ListMemoryDigestsRow, notes []MemoryNote) bool {
	return slices.EqualFunc(rows, notes, func(row sqlcgen.ListMemoryDigestsRow, note MemoryNote) bool {
		return row.EntryDigest == note.Digest && (row.Archived != 0) == note.Archived
	})
}

const findMemoryNotes = `SELECT n.entry_digest
FROM memory_notes_fts JOIN memory_notes n ON memory_notes_fts.rowid=n.id
WHERE memory_notes_fts MATCH ? AND n.profile_id=? AND n.origin=? AND n.agent_name=?
AND (? OR n.archived=0) ORDER BY rank,n.id`

// FindMemory returns text from the files only. The index supplies scoped candidates.
func (s *Store) FindMemory(
	ctx context.Context,
	k MemoryScope,
	notes []MemoryNote,
	query string,
	recall bool,
	startup map[string]bool,
) ([]MemoryNote, error) {
	terms := memoryTerms(query, recall)
	if len(terms) == 0 {
		return nil, nil
	}
	var hits map[string]bool
	if s != nil {
		fresh, err := s.SyncMemory(ctx, k, notes)
		if err != nil || (!fresh && recall) {
			return nil, err
		}
		// Short terms have no trigrams. Explicit search still accepts them.
		if !slices.ContainsFunc(terms, func(term string) bool { return utf8.RuneCountInString(term) < 3 }) {
			hits = make(map[string]bool)
			err = s.snapshot(ctx, func(tx *sql.Tx) error {
				// dynamic-sql: sqlc cannot parse MATCH on a virtual table.
				return readRows(
					ctx,
					tx,
					findMemoryNotes,
					[]any{matchExpression(terms, " OR "), k.ProfileID, k.Origin, k.Agent, !recall},
					func(rows *sql.Rows) error {
						var id string
						if err := rows.Scan(&id); err != nil {
							return err
						}
						hits[id] = true
						return nil
					},
				)
			})
			if err != nil {
				return nil, err
			}
		}
	} else if recall {
		return nil, nil
	}
	results := rankMemoryNotes(notes, terms, hits, startup, recall)
	if !recall {
		return results, nil
	}
	selected := results[:0]
	remaining := 1500
	for _, note := range results {
		if len(selected) == 3 {
			break
		}
		size := utf8.RuneCountInString(note.Text)
		if size > remaining {
			continue
		}
		selected = append(selected, note)
		remaining -= size + 1
	}
	return selected, nil
}

func memoryWords(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// Recall considers the body only. Explicit search also accepts substrings and metadata.
func memoryBody(text string) string {
	parts := strings.SplitN(text, " · ", 3)
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "- ") {
		return text
	}
	if _, err := time.Parse(time.DateOnly, strings.TrimPrefix(parts[0], "- ")); err != nil {
		return text
	}
	body := parts[2]
	if before, after, ok := strings.Cut(body, " · until "); ok {
		if _, err := time.Parse(time.DateOnly, after); err == nil {
			return before
		}
	}
	return body
}

func memoryTerms(query string, recall bool) []string {
	query = searchtext.MatchKey(query)
	if !recall {
		return strings.Fields(query)
	}
	var terms []string
	words := memoryWords(query)
	for _, term := range words {
		if utf8.RuneCountInString(term) < 3 || slices.Contains(terms, term) {
			continue
		}
		switch term {
		case "not", "are", "all", "new", "why", "nao", "mais", "sem", "use",
			"the",
			"and",
			"for",
			"from",
			"that",
			"this",
			"with",
			"what",
			"how",
			"can",
			"you",
			"please",
			"when",
			"where",
			"which",
			"who",
			"will",
			"would",
			"should",
			"could",
			"was",
			"were",
			"have",
			"has",
			"had",
			"did",
			"does",
			"need",
			"make",
			"your",
			"our",
			"their",
			"they",
			"she",
			"vou",
			"vai",
			"foi",
			"quando",
			"onde",
			"quem",
			"tem",
			"seu",
			"sua",
			"voce",
			"que",
			"uma",
			"para",
			"com",
			"por",
			"como",
			"qual",
			"dos",
			"das":
			continue
		}
		terms = append(terms, term)
		if len(terms) == 32 {
			break
		}
	}
	return terms
}

func rankMemoryNotes(
	notes []MemoryNote, terms []string, hits, startup map[string]bool, recall bool,
) []MemoryNote {
	results := make([]MemoryNote, 0)
	for _, note := range notes {
		if hits != nil && !hits[note.Digest] || recall && (note.Archived || note.Rule || startup[note.Digest]) {
			continue
		}
		text := note.Text
		if recall {
			text = memoryBody(text)
		}
		text = searchtext.MatchKey(text)
		var words []string
		if recall {
			words = memoryWords(text)
		}
		count := 0
		for _, term := range terms {
			if recall && slices.Contains(words, term) || !recall && strings.Contains(text, term) {
				count++
			}
		}
		if count == 0 {
			continue
		}
		note.Score = float64(count) / float64(len(terms))
		results = append(results, note)
	}
	slices.SortStableFunc(results, func(a, b MemoryNote) int { return cmp.Compare(b.Score, a.Score) })
	return results
}
