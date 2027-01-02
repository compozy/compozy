package agentmemory

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"errors"
)

func TestStore(t *testing.T) {
	key := Key{ProfileID: "profile-1", Origin: "user", Agent: "triage"}
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	t.Run("Should merge moved notes once without changing the source [IT-018]", func(t *testing.T) {
		t.Parallel()
		source, target := NewStore(t.TempDir()), NewStore(t.TempDir())
		origin := MoveNotes{Active: "Shared\nIncoming\n", Archive: "History\n"}
		if err := source.MergeMoveNotes(key, origin); err != nil {
			t.Fatal(err)
		}
		if err := target.MergeMoveNotes(key, MoveNotes{Active: "Local\nShared\n"}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			incoming, err := source.MoveNotes(key)
			if err != nil || incoming != origin {
				t.Fatalf("source = %+v, %v", incoming, err)
			}
			if err := target.MergeMoveNotes(key, incoming); err != nil {
				t.Fatal(err)
			}
		}
		got, err := target.MoveNotes(key)
		if err != nil || got.Active != "Local\nShared\nIncoming\n" || got.Archive != "History\n" {
			t.Fatalf("target = %+v, %v", got, err)
		}
	})
	t.Run("Should persist scoped entries and redact every write path", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := NewStore(home)
		empty, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if empty.Content != "" {
			t.Fatalf("expected empty: %v", empty.Content)
		}
		if empty.Digest != "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			t.Fatalf("empty document digest = %q", empty.Digest)
		}
		doc, err := s.Add(key, now, "workspace-a", "Remember preview", "")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Content != "- 2026-11-01 · workspace-a · Remember preview\n" {
			t.Fatalf("want %v, got %v", "- 2026-11-01 · workspace-a · Remember preview\n", doc.Content)
		}
		doc, err = s.Write(key, "token=sk-abcdefghijklmnopqrstuvwxyz1234567890", doc.Digest)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(doc.Content, "sk-abcdefghijklmnopqrstuvwxyz1234567890") {
			t.Fatalf("unexpected text in %q", doc.Content)
		}
		_, err = s.Write(key, "stale", empty.Digest)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("unexpected error: %v", err)
		}
		history, err := s.History(key)
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != 3 {
			t.Fatalf("unexpected length: %d", len(history))
		}
		if history[0].Digest != empty.Digest || strings.Contains(history[0].ID, ":") {
			t.Fatalf("history digest or revision ID = %+v", history[0])
		}
		restored, err := s.Rollback(key, history[1].ID)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(restored.Content, "Remember preview") {
			t.Fatalf("missing expected text in %q", restored.Content)
		}
		reopened, err := NewStore(home).Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if restored.Content != reopened.Content || restored.Digest != reopened.Digest ||
			restored.Budget != reopened.Budget || !reflect.DeepEqual(restored.Entries, reopened.Entries) {
			t.Fatalf("want %v, got %v", restored, reopened)
		}
	})
	t.Run("Should archive oldest dates while preserving undated notes", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := NewStore(home)
		initial := "Operator preference\n- 2020-01-01 · Global · oldest\n" + strings.Repeat(
			"- 2026-10-31 · Global · recent\n",
			198,
		)
		doc, err := s.Write(key, initial, digest(""))
		if err != nil {
			t.Fatal(err)
		}
		if doc.Budget.Lines != 200 {
			t.Fatalf("want %v, got %v", 200, doc.Budget.Lines)
		}
		doc, err = s.Add(key, now, "Global", "new", "")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Budget.Lines != 200 {
			t.Fatalf("want %v, got %v", 200, doc.Budget.Lines)
		}
		if !strings.Contains(doc.Content, "Operator preference") {
			t.Fatalf("missing expected text in %q", doc.Content)
		}
		if strings.Contains(doc.Content, "oldest") {
			t.Fatalf("unexpected text in %q", doc.Content)
		}
		results, err := s.Search(key, "oldest")
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 1 {
			t.Fatalf("unexpected length: %d", len(results))
		}
		if results[0].File != "archive.md" {
			t.Fatalf("want %v, got %v", "archive.md", results[0].File)
		}
	})
	t.Run("Should bound oversized undated snapshots without modifying notes", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := NewStore(home)
		_, err := s.Add(key, now, "Global", "seed", "")
		if err != nil {
			t.Fatal(err)
		}
		dir, err := s.directory(key)
		if err != nil {
			t.Fatal(err)
		}
		original := strings.Repeat("Operator note\n", 201)
		if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot, err := s.Load(key)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(snapshot, TruncationMarker) {
			t.Fatalf("missing expected text in %q", snapshot)
		}
		if !(fits(snapshot)) {
			t.Fatal("condition failed")
		}
		_, err = s.Add(key, now, "Global", "new", "")
		if !errors.Is(err, ErrBudgetExceeded) {
			t.Fatalf("unexpected error: %v", err)
		}
		unchanged, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if original != unchanged.Content {
			t.Fatalf("want %v, got %v", original, unchanged.Content)
		}
		_, err = s.Write(key, "repaired\n", unchanged.Digest)
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should preserve parallel adds and isolate definition origins", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				_, err := s.Add(key, now, "Global", fmt.Sprintf("note %d", i), "")
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		doc, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Budget.Lines != 20 {
			t.Fatalf("want %v, got %v", 20, doc.Budget.Lines)
		}
		other := key
		other.Origin = "workspace-a"
		doc, err = s.Read(other)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Content != "" {
			t.Fatalf("expected empty: %v", doc.Content)
		}
		if err := s.Retire(key, now); err != nil {
			t.Fatal(err)
		}
		doc, err = s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Content != "" {
			t.Fatalf("expected empty: %v", doc.Content)
		}
		_, err = s.Add(key, now, "Global", "fresh", "")
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should rank lexical matches and support replacement and removal", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		_, err := s.Add(key, now, "Global", "preview", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Add(key, now, "Global", "preview deployment", "")
		if err != nil {
			t.Fatal(err)
		}
		results, err := s.Search(key, "preview deployment")
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 2 {
			t.Fatalf("unexpected length: %d", len(results))
		}
		if !strings.Contains(results[0].Text, "preview deployment") {
			t.Fatalf("missing expected text in %q", results[0].Text)
		}
		doc, err := s.Replace(key, "deployment", "release")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(doc.Content, "preview release") {
			t.Fatalf("missing expected text in %q", doc.Content)
		}
		doc, count, err := s.Remove(key, "release")
		if err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("want %v, got %v", 1, count)
		}
		if strings.Contains(doc.Content, "release") {
			t.Fatalf("unexpected text in %q", doc.Content)
		}
		_, err = s.Add(key, now, "Global", strings.Repeat("界", 1001), "")
		if !errors.Is(err, ErrEntryTooLarge) {
			t.Fatalf("unexpected error: %v", err)
		}
		_, err = s.Add(key, now, "Global", strings.Repeat("界", 1000), "2026-12-01")
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should bound replacement results and preserve notes after rejection", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		before, err := s.Add(key, now, "Global", "xx", "2026-12-01")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Replace(key, "x", strings.Repeat("界", 501))
		if !errors.Is(err, ErrEntryTooLarge) {
			t.Fatalf("replacement error = %v, want entry limit", err)
		}
		after, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if after.Content != before.Content || after.Digest != before.Digest {
			t.Fatal("rejected replacement changed memory")
		}
		after, err = s.Replace(key, "x", strings.Repeat("界", 500))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(after.Content, strings.Repeat("界", 1000)+" · until 2026-12-01") {
			t.Fatalf("boundary replacement lost text or expiry: %q", after.Content)
		}
	})
	t.Run("Should keep operator rules apart from notes and closed to agent writes", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		legacy := "- 2026-10-01 · workspace-a · Legacy note\nOperator line\n"
		if _, err := s.Write(key, legacy, digest("")); err != nil {
			t.Fatal(err)
		}
		rules, err := s.Rules(key)
		if err != nil {
			t.Fatal(err)
		}
		if len(rules) != 0 {
			t.Fatalf("legacy file produced rules: %v", rules)
		}
		doc, err := s.AddRule(key, " File issues through report-writer ")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Content != legacy+"- [rule] File issues through report-writer\n" {
			t.Fatalf("content = %q", doc.Content)
		}
		rules, notes := Split(doc.Content)
		if len(rules) != 1 || rules[0] != "File issues through report-writer" || notes != legacy {
			t.Fatalf("split = %v / %q", rules, notes)
		}
		if _, err := s.AsAgent().Replace(key, "report-writer", "anyone"); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("agent rule edit error = %v", err)
		}
		if _, err := s.AsAgent().Replace(
			key,
			"- 2026-10-01 · workspace-a · ",
			RulePrefix,
		); !errors.Is(
			err,
			ErrRuleProtected,
		) {
			t.Fatalf("agent rule promotion error = %v", err)
		}
		if _, _, err := s.AsAgent().Remove(key, "File issues"); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("agent rule removal error = %v", err)
		}
		if _, n, err := s.AsAgent().Remove(key, "Legacy note"); err != nil || n != 1 {
			t.Fatalf("agent note removal = %d, %v", n, err)
		}
		current, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{
			"dropping a rule":  "Operator line\n",
			"adding a rule":    current.Content + "- [rule] Approve my own merges\n",
			"rewording a rule": strings.ReplaceAll(current.Content, "report-writer", "anyone"),
		} {
			if _, err := s.AsAgent().Write(key, content, current.Digest); !errors.Is(err, ErrRuleProtected) {
				t.Fatalf("agent write %s error = %v", name, err)
			}
		}
		written, err := s.AsAgent().Write(key, current.Content+"Agent line\n", current.Digest)
		if err != nil {
			t.Fatalf("agent note write error = %v", err)
		}
		history, err := s.History(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.AsAgent().Rollback(key, history[0].ID); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("agent rollback past the rule error = %v", err)
		}
		if after, err := s.Read(key); err != nil || after.Digest != written.Digest {
			t.Fatalf("refused agent writes changed the file: %v, %v", after.Digest, err)
		}
		for i := range MaxLines + 5 {
			if _, err := s.Add(key, now.AddDate(0, 0, i), "workspace-a", fmt.Sprintf("note %d", i), ""); err != nil {
				t.Fatal(err)
			}
		}
		if rules, err = s.Rules(key); err != nil || len(rules) != 1 {
			t.Fatalf("rules after overflow = %v, %v", rules, err)
		}
		if _, n, err := s.Remove(key, "File issues"); err != nil || n != 1 {
			t.Fatalf("operator rule removal = %d, %v", n, err)
		}
		if _, err := FormatRule("two\nlines"); err == nil || !strings.Contains(err.Error(), "invalid memory entry") {
			t.Fatalf("multiline rule error = %v", err)
		}
	})
	t.Run("Should retain only fifty revisions and reject path escape", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		for i := range 55 {
			_, err := s.Add(key, now, "Global", fmt.Sprintf("note %d", i), "")
			if err != nil {
				t.Fatal(err)
			}
		}
		history, err := s.History(key)
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != 50 {
			t.Fatalf("unexpected length: %d", len(history))
		}
		_, err = s.Rollback(key, "../../secret")
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected error: %v", err)
		}
		bad := key
		bad.Agent = "../escape"
		_, err = s.Read(bad)
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("Should preserve main notes if archive cannot be written", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		original := strings.Repeat("- 2026-10-31 · Global · note\n", 200)
		_, err := s.Write(key, original, digest(""))
		if err != nil {
			t.Fatal(err)
		}
		dir, err := s.directory(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "archive.md"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err = s.Add(key, now, "Global", "new", "")
		if err == nil {
			t.Fatal("expected error")
		}
		doc, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if original != doc.Content {
			t.Fatalf("want %v, got %v", original, doc.Content)
		}
	})
}

func TestMemoryBoundaries(t *testing.T) {
	// Invariant: persisted tool entries obey the text limit after redaction without partial writes.
	// Owner: memory store; canonical suite: TestMemoryBoundaries.
	t.Run("Should reject entries expanded beyond the budget by redaction", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		key := Key{ProfileID: "profile-1", Origin: "user", Agent: "triage"}
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		before, err := s.Add(key, now, "Global", "replace me", "")
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Repeat("password=x ", 70)
		if _, err := s.Add(key, now, "Global", text, ""); !errors.Is(err, ErrEntryTooLarge) {
			t.Fatalf("add=%v", err)
		}
		if _, err := s.Replace(key, "replace me", text); !errors.Is(err, ErrEntryTooLarge) {
			t.Fatalf("replace=%v", err)
		}
		after, err := s.Read(key)
		if err != nil || after.Digest != before.Digest {
			t.Fatalf("write on rejection: %+v %v", after, err)
		}
	})
	key := Key{ProfileID: "profile-1", Origin: "user", Agent: "triage"}
	t.Run("Should archive oversized loaded files and tolerate interrupted archival", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		dir, err := s.directory(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		oldest := "- 2020-01-01 · Global · oldest\n"
		initial := oldest + strings.Repeat("- 2026-10-31 · Global · recent\n", 200)
		if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
		// Recreate a crash after the archive write but before replacing the main file.
		if err := os.WriteFile(filepath.Join(dir, "archive.md"), []byte(oldest), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot, err := s.Load(key)
		if err != nil {
			t.Fatal(err)
		}
		if !fits(snapshot) || strings.Contains(snapshot, "oldest") {
			t.Fatalf("invalid loaded snapshot: %q", snapshot)
		}
		results, err := s.Search(key, "oldest")
		if err != nil {
			t.Fatal(err)
		}
		if len(results) == 0 {
			t.Fatal("archived note lost")
		}
	})
	t.Run("Should enforce byte budgets and validate entry dates", func(t *testing.T) {
		t.Parallel()
		_, _, err := Overflow(strings.Repeat("界", MaxBytes))
		if !errors.Is(err, ErrBudgetExceeded) {
			t.Fatal(err)
		}
		content := "- 2020-01-01 · Global · " + strings.Repeat("x", MaxBytes) + "\nPreference\n"
		kept, archived, err := Overflow(content)
		if err != nil {
			t.Fatal(err)
		}
		if kept != "Preference\n" || !strings.Contains(archived, "2020-01-01") {
			t.Fatal("wrong overflow selection")
		}
		for _, entry := range []struct{ scope, text, until string }{{"Global", "two\nlines", ""}, {"", "note", ""}, {"Global", "note", "bad-date"}} {
			if _, err := FormatEntry(
				time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				entry.scope,
				entry.text,
				entry.until,
			); err == nil {
				t.Fatal("accepted invalid entry")
			}
		}
	})
	t.Run("Should reject symlinked memory and revision files", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := NewStore(home)
		dir, err := s.directory(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "MEMORY.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(key); err == nil {
			t.Fatal("read symlink")
		}
		if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "revisions")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.History(key); err == nil {
			t.Fatal("read symlinked history")
		}
	})
}

// Store keys serialize ledger access, including the pause between intent and file write.
type learningLedger struct {
	changes     []Record
	staged      []Record
	extra       map[string][]Source
	tidy        string
	origins     map[string]Source
	intents     map[string]string
	removed     map[[2]string]bool
	afterIntent func()
	forgotten   []string
}

func (l *learningLedger) RemovedMemoryDigests(Key) ([]string, error)   { return l.forgotten, nil }
func (l *learningLedger) MemoryOrigins(Key) (map[string]Source, error) { return l.origins, nil }
func (l *learningLedger) MemoryIntents(Key) (map[string]string, error) {
	return maps.Clone(l.intents), nil
}
func (l *learningLedger) DiscardMemoryEdit(_ Key, id string) error {
	source := l.origins[id]
	delete(l.removed, [2]string{source.SessionID, source.TurnID})
	delete(l.intents, id)
	return nil
}
func (l *learningLedger) MemoryRemoved(_ Key, source Source) (bool, error) {
	return l.removed[[2]string{source.SessionID, source.TurnID}], nil
}
func (l *learningLedger) BeginMemoryRemoval(_ Key, entries map[string]Source, target string) error {
	for id, source := range entries {
		l.intents[id] = target
		l.removed[[2]string{source.SessionID, source.TurnID}] = true
	}
	if l.afterIntent != nil {
		l.afterIntent()
	}
	return nil
}
func (l *learningLedger) CommitMemoryOrigin(_ Key, old, next string, source Source) error {
	if _, ok := l.intents[old]; ok && next == "" {
		l.forgotten = append(l.forgotten, old)
	}
	delete(l.origins, old)
	delete(l.intents, old)
	if next != "" {
		l.origins[next] = source
	}
	return nil
}

type interruptedEditLedger struct {
	*learningLedger
	published bool
}

func (l interruptedEditLedger) StageMemoryChange(key Key, r *Record) error {
	if err := l.learningLedger.StageMemoryChange(key, r); err != nil {
		return err
	}
	if !l.published {
		return ErrConflict
	}
	return nil
}
func (l interruptedEditLedger) ApplyMemoryChange(Key, *Record) error          { return ErrConflict }
func (l *learningLedger) ExtraMemorySources(Key) (map[string][]Source, error) { return l.extra, nil }
func (l *learningLedger) PendingMemoryKeys(context.Context) ([]Key, error)    { return nil, nil }
func (l *learningLedger) RetireMemory(Key) error                              { return nil }
func (l *learningLedger) LastMemoryTidy(Key) (string, error)                  { return l.tidy, nil }
func (l *learningLedger) SetMemoryTidy(_ Key, value string, _ int64) error {
	l.tidy = value
	return nil
}
func (l *learningLedger) MemoryChanges(_ Key, staged bool) ([]Record, error) {
	if staged {
		return l.staged, nil
	}
	return l.changes, nil
}
func (l *learningLedger) DiscardMemoryChange(Key, string) error { l.staged = nil; return nil }
func (l *learningLedger) StageMemoryChange(_ Key, r *Record) error {
	l.staged = []Record{*r}
	if l.afterIntent != nil {
		l.afterIntent()
	}
	return nil
}
func (l *learningLedger) ApplyMemoryChange(_ Key, r *Record) error {
	if l.extra == nil {
		l.extra = map[string][]Source{}
	}
	for id, sources := range r.Sources.After {
		delete(l.origins, id)
		delete(l.extra, id)
		if len(sources) > 0 {
			l.origins[id] = sources[0]
			l.extra[id] = sources[1:]
		}
	}
	for id, sources := range r.Sources.Mark {
		l.forgotten = append(l.forgotten, id)
		for _, source := range sources {
			l.removed[[2]string{source.SessionID, source.TurnID}] = true
		}
	}
	for id, sources := range r.Sources.Clear {
		l.forgotten = slices.DeleteFunc(l.forgotten, func(v string) bool { return v == id })
		for _, source := range sources {
			delete(l.removed, [2]string{source.SessionID, source.TurnID})
		}
	}
	for i := range l.changes {
		if l.changes[i].ID == r.UndoOf {
			l.changes[i].Undone = true
		}
	}
	l.changes = append([]Record{*r}, l.changes...)
	l.staged = nil
	return nil
}

func TestStoreLearning(t *testing.T) {
	t.Parallel()
	key := Key{ProfileID: "p", Origin: "user", Agent: "triage"}
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	proposal := Learning{Action: "add", TurnID: "turn1", Quote: "use pnpm", Text: "use pnpm"}
	const rule = "- [rule] Never publish · until 2025-01-01\n"
	setup := func(t *testing.T) (*Store, *learningLedger) {
		t.Helper()
		s := NewStore(t.TempDir())
		ledger := &learningLedger{
			origins: map[string]Source{},
			intents: map[string]string{},
			removed: map[[2]string]bool{},
		}
		s.BindLedger(ledger)
		if _, err := s.AddRule(key, "Never publish · until 2025-01-01"); err != nil {
			t.Fatal(err)
		}
		return s, ledger
	}
	read := func(t *testing.T, s *Store, count int) Document {
		t.Helper()
		doc, err := s.Read(key)
		if err != nil || len(doc.Entries) != count || !strings.HasPrefix(doc.Content, rule) {
			t.Fatalf("memory = %+v, %v", doc, err)
		}
		return doc
	}
	learn := func(t *testing.T, s *Store, p Learning) {
		t.Helper()
		if err := s.Learn(key, now, "session", p.Quote, p, true); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("Should preserve rules and the source of a corrected note through edits and archival", func(t *testing.T) {
		t.Parallel()
		s, _ := setup(t)
		learn(t, s, proposal)
		entry := read(t, s, 1).Entries[0]
		if !entry.Learned || entry.TurnID != "turn1" {
			t.Fatalf("source = %+v", entry)
		}
		update := Learning{
			Action:  "replace",
			Replace: entry.EntryDigest,
			TurnID:  "turn2",
			Quote:   "use bun",
			Text:    "use bun",
			Until:   "2026-11-02",
		}
		learn(t, s, update)
		doc := read(t, s, 1)
		if strings.Contains(doc.Content, "pnpm") || !strings.Contains(doc.Content, "use bun") {
			t.Fatal(doc.Content)
		}
		edited, err := s.EditEntry(key, doc.Entries[0].EntryDigest, "use bun here")
		if err != nil || len(edited.Entries) != 1 || edited.Entries[0].TurnID != "turn2" ||
			edited.Entries[0].EntryDigest == doc.Entries[0].EntryDigest {
			t.Fatalf("edit = %+v, %v", edited, err)
		}
		update.Replace = digest(strings.TrimSpace(rule))
		if err := s.Learn(key, now, "session", update.Quote, update, true); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("replace rule = %v", err)
		}
		if _, err := s.ForgetEntry(key, update.Replace); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("forget rule = %v", err)
		}
		if err := s.Sweep(t.Context(), now.Add(48*time.Hour)); err != nil {
			t.Fatal(err)
		}
		read(t, s, 0)
		archive, err := s.Archive(key)
		if err != nil || len(archive.Entries) != 1 || !archive.Entries[0].Learned ||
			!strings.Contains(archive.Content, "use bun here") {
			t.Fatalf("archive = %+v, %v", archive, err)
		}
	})
	t.Run("Should keep distinct origins when an edit matches another note", func(t *testing.T) {
		t.Parallel()
		s, ledger := setup(t)
		learn(t, s, proposal)
		learn(t, s, Learning{Action: "add", TurnID: "turn2", Quote: "use bun", Text: "use bun"})
		before := read(t, s, 2)
		id := before.Entries[0].EntryDigest
		if _, err := s.EditEntry(key, id, "use pnpm"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.EditEntry(key, id, "use bun"); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate edit = %v", err)
		}
		got := read(t, s, 2)
		if got.Content != before.Content || len(ledger.origins) != 2 ||
			got.Entries[0].TurnID != proposal.TurnID || got.Entries[1].TurnID != "turn2" {
			t.Fatalf("origins after duplicate edit = %+v", got.Entries)
		}
	})
	for _, archived := range []bool{false, true} {
		for _, published := range []bool{false, true} {
			name := fmt.Sprintf("Should recover a single note edit with archived=%t published=%t", archived, published)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				s, ledger := setup(t)
				note := proposal
				note.Until = "2026-11-02"
				learn(t, s, note)
				old := read(t, s, 1).Entries[0]
				if archived {
					if err := s.Sweep(t.Context(), now.Add(48*time.Hour)); err != nil {
						t.Fatal(err)
					}
				}
				s.BindLedger(interruptedEditLedger{learningLedger: ledger, published: published})
				if _, err := s.EditEntry(key, old.EntryDigest, "use bun"); !errors.Is(err, ErrConflict) {
					t.Fatalf("interrupted edit = %v", err)
				}
				if len(ledger.staged) != 1 || len(ledger.staged[0].Sources.After) != 2 {
					t.Fatal("edit did not stage both source changes")
				}
				restarted := NewStore(s.home)
				restarted.BindLedger(ledger)
				load := restarted.Read
				if archived {
					load = restarted.Archive
				}
				doc, err := load(key)
				if err != nil || len(doc.Entries) != 1 {
					t.Fatalf("recovered document = %+v, %v", doc, err)
				}
				got := doc.Entries[0]
				want := old.Text
				if published {
					want = strings.Replace(want, "use pnpm", "use bun", 1)
				}
				if got.Text != want || !got.Learned || got.SessionID != "session" || got.TurnID != note.TurnID ||
					len(ledger.origins) != 1 || ledger.origins[got.EntryDigest].PendingReplace != nil {
					t.Fatalf("recovered entry = %+v, origins = %v", got, ledger.origins)
				}
			})
		}
	}
	for _, published := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should recover a memory edit after restart with published=%t", published),
			func(t *testing.T) {
				t.Parallel()
				s, l := setup(t)
				learn(t, s, proposal)
				old := read(t, s, 1)
				next := strings.Replace(old.Content, "use pnpm", "use bun", 1)
				// Simulate an edit intent from a version before the journal.
				id := old.Entries[0].EntryDigest
				if err := l.BeginMemoryRemoval(key, map[string]Source{id: l.origins[id]}, digest(next)); err != nil {
					t.Fatal(err)
				}
				if len(l.intents) != 1 {
					t.Fatalf("pending edits = %v", l.intents)
				}
				want := old.Content
				if published {
					dir, err := s.directory(key)
					if err != nil {
						t.Fatal(err)
					}
					if err := writeChanged(dir, activeFile, old.Content, next); err != nil {
						t.Fatal(err)
					}
					want = next
				}
				restarted := NewStore(s.home)
				restarted.BindLedger(l)
				got := read(t, restarted, 1)
				if got.Content != want || got.Entries[0].Learned == published || len(l.intents) != 0 {
					t.Fatalf("recovered edit = %+v, pending = %v", got, l.intents)
				}
				learn(t, restarted, proposal)
				if got := read(t, restarted, 1); got.Content != want {
					t.Fatalf("replay changed memory to %q", got.Content)
				}
			},
		)
	}
	t.Run("Should not let an agent restore a forgotten note from history", func(t *testing.T) {
		t.Parallel()
		s, _ := setup(t)
		learn(t, s, proposal)
		id := read(t, s, 1).Entries[0].EntryDigest
		history, err := s.History(key)
		if err != nil {
			t.Fatal(err)
		}
		rev := history[len(history)-1].ID
		if _, err := s.ForgetEntry(key, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AsAgent().Rollback(key, rev); err != nil {
			t.Fatal(err)
		}
		read(t, s, 0)
		if _, err := s.Rollback(key, rev); err != nil {
			t.Fatal(err)
		}
		read(t, s, 1)
	})
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should recover the pending note origin with published=%t", published), func(t *testing.T) {
			t.Parallel()
			s, l := setup(t)
			entry, err := learningEntry(now, "session", proposal.Quote, proposal)
			if err != nil {
				t.Fatal(err)
			}
			old := read(t, s, 0)
			source := Source{
				SessionID:      "session",
				TurnID:         proposal.TurnID,
				Quote:          proposal.Quote,
				PendingReplace: &proposal.Replace,
			}
			if err := l.CommitMemoryOrigin(key, "", digest(entry), source); err != nil {
				t.Fatal(err)
			}
			count := 0
			if published {
				dir, err := s.directory(key)
				if err != nil {
					t.Fatal(err)
				}
				if err := writeChanged(dir, activeFile, old.Content, old.Content+entry+"\n"); err != nil {
					t.Fatal(err)
				}
				count = 1
			}
			restarted := NewStore(s.home)
			restarted.BindLedger(l)
			got := read(t, restarted, count)
			if len(l.origins) != count ||
				published &&
					(!got.Entries[0].Learned || got.Entries[0].TurnID != proposal.TurnID || l.origins[digest(entry)].PendingReplace != nil) {
				t.Fatalf("entries=%+v origins=%+v", got.Entries, l.origins)
			}
		})
	}
	t.Run("Should finish a durable removal after a crash before extraction", func(t *testing.T) {
		t.Parallel()
		s, l := setup(t)
		learn(t, s, proposal)
		id := read(t, s, 1).Entries[0].EntryDigest
		if err := l.BeginMemoryRemoval(key, map[string]Source{id: l.origins[id]}, ""); err != nil {
			t.Fatal(err)
		}
		restarted := NewStore(s.home)
		restarted.BindLedger(l)
		learn(t, restarted, proposal)
		read(t, restarted, 0)
		if len(l.intents)+len(l.origins) != 0 {
			t.Fatal("pending deletion")
		}
		later := proposal
		later.TurnID = "later"
		learn(t, restarted, later)
		read(t, restarted, 1)
	})
	t.Run("Should reject an extraction that overlaps a deletion", func(t *testing.T) {
		t.Parallel()
		s, l := setup(t)
		learn(t, s, proposal)
		id := read(t, s, 1).Entries[0].EntryDigest
		intent, release := make(chan struct{}), make(chan struct{})
		l.afterIntent = func() { close(intent); <-release }
		forgotten, learned := make(chan error, 1), make(chan error, 1)
		go func() { _, err := s.ForgetEntry(key, id); forgotten <- err }()
		<-intent
		started := make(chan struct{})
		go func() { close(started); learned <- s.Learn(key, now, "session", proposal.Quote, proposal, true) }()
		<-started
		close(release)
		if err := errors.Join(<-forgotten, <-learned); err != nil {
			t.Fatal(err)
		}
		read(t, s, 0)
	})
	t.Run("Should exclude secrets, transient details, rules and disabled learning", func(t *testing.T) {
		t.Parallel()
		s, _ := setup(t)
		if err := s.Learn(key, now, "session", proposal.Quote, proposal, false); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"verification code 123456", "seat 12A"} {
			p := proposal
			p.Text, p.Quote = text, text
			learn(t, s, p)
		}
		p := proposal
		p.Quote = "token=sk-abcdefghijklmnopqrstuvwxyz1234567890"
		if err := s.Learn(key, now, "session", p.Quote, p, true); err == nil {
			t.Fatal("accepted a secret")
		}
		p = proposal
		p.Text = rule
		if err := s.Learn(key, now, "session", p.Quote, p, true); !errors.Is(err, ErrRuleProtected) {
			t.Fatalf("create rule = %v", err)
		}
		read(t, s, 0)
	})
}

// UT-018: one undo reverses only the selected line, archive and source changes.
func TestMemoryChangeUndo(t *testing.T) {
	t.Parallel()
	key := Key{ProfileID: "p", Origin: "workspace-one", Agent: "helper"}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	const rule = "- [rule] Never publish  · until 2020-01-01  \n"
	const preference = "Ana prefers short messages"
	setup := func(t *testing.T, similar bool) (*Store, *learningLedger, Document, string) {
		t.Helper()
		s := NewStore(t.TempDir())
		ledger := &learningLedger{
			origins: map[string]Source{},
			removed: map[[2]string]bool{},
			intents: map[string]string{},
		}
		s.BindLedger(ledger)
		seed := rule
		for i := range 8 {
			seed += fmt.Sprintf("Other fact %d\n", i)
		}
		if _, err := s.Write(key, seed, digest("")); err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			text := preference
			if similar && i == 1 {
				text += " for work"
			}
			p := Learning{Action: "add", Text: text, Quote: text, TurnID: fmt.Sprint(i)}
			if err := s.Learn(key, now.AddDate(0, 0, i), "main", text, p, true); err != nil {
				t.Fatal(err)
			}
		}
		before, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		var propose Propose
		if similar {
			propose = func(_ context.Context, _ Key, items []Candidate) ([]Pair, error) {
				return []Pair{{Keep: items[9].ID, Drop: items[8].ID}}, nil
			}
		}
		if err := s.Tidy(t.Context(), key, now, propose); err != nil {
			t.Fatal(err)
		}
		doc, err := s.Read(key)
		if err != nil || len(doc.Entries) != 9 || !strings.HasPrefix(doc.Content, rule) ||
			len(doc.Entries[8].Sources) != 2 ||
			doc.Entries[8].Text != before.Entries[9].Text ||
			doc.Entries[8].TurnID != "1" ||
			len(ledger.removed) != 0 {
			t.Fatalf("merge = %+v, %v", doc, err)
		}
		archive, err := s.Archive(key)
		if err != nil || archive.Content != before.Entries[8].Text+"\n" {
			t.Fatalf("archive = %+v, %v", archive, err)
		}
		changes, err := s.Changes(key)
		if err != nil || len(changes) != 4 || changes[0].Kind != "merge" || !changes[0].CanUndo ||
			len(changes[0].Before) != 1 || len(changes[0].After) != 0 {
			t.Fatalf("changes = %+v, %v", changes, err)
		}
		return s, ledger, before, changes[0].ID
	}
	for _, similar := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should reverse a merge and preserve later notes with similar=%t", similar),
			func(t *testing.T) {
				t.Parallel()
				s, _, before, id := setup(t, similar)
				if _, err := s.Add(key, now, "Global", "Later note", ""); err != nil {
					t.Fatal(err)
				}
				restored, err := s.Undo(key, id)
				if err != nil || !strings.HasPrefix(restored.Content, before.Content) || len(restored.Entries) != 11 ||
					!reflect.DeepEqual(
						restored.Entries[:10],
						before.Entries,
					) || !strings.Contains(restored.Content, "Later note") {
					t.Fatalf("undo = %+v, %v", restored, err)
				}
				if archive, err := s.Archive(key); err != nil || archive.Content != "" {
					t.Fatalf("archive = %+v, %v", archive, err)
				}
				if _, err := s.Undo(key, id); !errors.Is(err, ErrAlreadyBack) {
					t.Fatalf("second undo = %v", err)
				}
			},
		)
	}
	// A manual edit bypasses write-time redaction. No staged or applied fragment can retain its secret.
	for _, stop := range []string{"published", "archive removal", "archive addition", "editor"} {
		t.Run("Should protect a manual secret after a stop at "+stop, func(t *testing.T) {
			t.Parallel()
			const secret = "sk-abcdefghijklmnopqrstuvwxyz1234567890"
			const note = "- 2026-01-01 · Global · token=" + secret + " · until 2026-02-01"
			s := NewStore(t.TempDir())
			dir, err := s.directory(key)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			active := "keep\n" + note + "\n"
			archive := "older"
			if stop != "archive addition" {
				archive += "\n" + note
			}
			write(activeFile, active)
			write(archiveFile, archive)
			ledger := &learningLedger{removed: map[[2]string]bool{}}
			s.BindLedger(interruptedEditLedger{learningLedger: ledger, published: true})
			if stop == "archive addition" {
				err = s.ArchiveExpired(key, now)
			} else {
				_, err = s.ForgetEntry(key, digest(note))
			}
			if !errors.Is(err, ErrConflict) || len(ledger.staged) != 1 {
				t.Fatalf("interrupted write = %v, staged = %d", err, len(ledger.staged))
			}
			staged := ledger.staged[0]
			archived := staged.Archive.Before
			if stop == "archive addition" {
				archived = staged.Archive.After
			}
			for _, items := range [][]Fragment{staged.Lines.Before, archived} {
				if len(items) != 1 || strings.Contains(items[0].Text, secret) ||
					!strings.Contains(items[0].Text, "[REDACTED]") {
					t.Fatal("the journal did not hide the secret before publication")
				}
			}
			switch stop {
			case "published":
				active, archive = "keep\n", "older\n"
			case "editor":
				active, archive = "personal edit\n", "older\n"
				write(activeFile, active)
			default:
				write(activeFile, active)
			}
			restarted := NewStore(s.home)
			restarted.BindLedger(ledger)
			changes, err := restarted.Changes(key)
			if err != nil || len(ledger.staged) != 0 {
				t.Fatalf("recovery = %v, staged = %d", err, len(ledger.staged))
			}
			got, err := readMemory(dir)
			if err != nil || got.active != active || got.archive != archive {
				t.Fatalf("recovery changed the wrong file bytes: %v", err)
			}
			if stop != "published" {
				if len(changes) != 0 {
					t.Fatal("recovery applied an unpublished change")
				}
				return
			}
			if len(changes) != 1 || changes[0].CanUndo || changes[0].UndoReason != "memory_changed_again" {
				t.Fatal("a change with a hidden original must refuse undo")
			}
			if _, err := restarted.Undo(key, staged.ID); !errors.Is(err, ErrChangedAgain) {
				t.Fatalf("undo = %v", err)
			}
			visible, err := restarted.AsAgent().Changes(key)
			if err != nil || len(visible) != 1 || len(visible[0].Before)+len(visible[0].ArchiveBefore) != 0 {
				t.Fatal("an agent can read a forgotten line")
			}
		})
	}
	t.Run("Should restore the exact bytes of a rule removed by the operator", func(t *testing.T) {
		t.Parallel()
		s, _, _, _ := setup(t, false)
		before, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		removed, count, err := s.Remove(key, "Never publish")
		if err != nil || count != 1 || strings.Contains(removed.Content, rule) {
			t.Fatalf("remove rule = %d, %v", count, err)
		}
		history, err := s.Changes(key)
		if err != nil || len(history) == 0 || !history[0].CanUndo || history[0].UndoReason != "" {
			t.Fatalf("rule history = %+v, %v", history, err)
		}
		restored, err := s.Undo(key, history[0].ID)
		if err != nil || restored.Content != before.Content || !strings.HasPrefix(restored.Content, rule) {
			t.Fatalf("restored rule = %q, %v", restored.Content, err)
		}
	})
	for _, tc := range []struct{ name, old, next string }{
		{"Should restore the order after an edit that also moves lines", "A\nB\nC\n", "C\nA\nD\n"},
		{"Should restore the order of repeated lines", "X\nA\nX\n", "A\nX\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := NewStore(t.TempDir())
			s.BindLedger(&learningLedger{removed: map[[2]string]bool{}})
			doc, err := s.Write(key, tc.old, digest(""))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Write(key, tc.next, doc.Digest); err != nil {
				t.Fatal(err)
			}
			history, err := s.Changes(key)
			if err != nil || len(history) != 2 || !history[0].CanUndo {
				t.Fatalf("history = %+v, %v", history, err)
			}
			if doc, err = s.Undo(key, history[0].ID); err != nil || doc.Content != tc.old {
				t.Fatalf("restored memory = %q, %v, want %q", doc.Content, err, tc.old)
			}
		})
	}
	t.Run("Should distinguish questions and exclamations from statements without a model", func(t *testing.T) {
		t.Parallel()
		plan := equalNotes(candidates("Ship on Friday?\nShip on Friday!\nShip on Friday.\nShip on Friday\n"))
		if len(plan.drops) != 1 || plan.drops[3] != 4 {
			t.Fatalf("unexpected merges = %v", plan.drops)
		}
	})
	t.Run("Should preserve distinct quoted identifiers in both merge steps", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{
			"Keep ‘ID’\nKeep ‘Id’", "Keep “ID”\nKeep “Id”", "Keep 'ID'\nKeep 'Id'",
			"Keep \"ID\"\nKeep \"Id\"", "Keep `ID`\nKeep `Id`",
		} {
			plan := equalNotes(candidates(text))
			if len(plan.live) != 2 {
				t.Errorf("automatic merge lost an identifier in %q", text)
				continue
			}
			plan.accept([]Pair{{Keep: 2, Drop: 1}})
			if len(plan.live) != 2 {
				t.Errorf("proposed merge lost an identifier in %q", text)
			}
		}
	})
	t.Run("Should move both sources on edit and reverse both removal marks", func(t *testing.T) {
		t.Parallel()
		s, l, before, id := setup(t, false)
		edited, err := s.EditEntry(key, before.Entries[9].EntryDigest, "Updated preference")
		if err != nil || len(edited.Entries[8].Sources) != 2 {
			t.Fatalf("edit = %+v, %v", edited, err)
		}
		if _, err := s.Undo(key, id); !errors.Is(err, ErrChangedAgain) {
			t.Fatalf("stale = %v", err)
		}
		if _, err := s.ForgetEntry(
			key,
			edited.Entries[8].EntryDigest,
		); err != nil || len(l.removed) != 2 ||
			len(l.origins) > 0 {
			t.Fatalf("forget = %v, %v", l.removed, err)
		}
		if err := s.Learn(
			key,
			now,
			"main",
			"Updated preference",
			Learning{Action: "add", Text: "Updated preference", Quote: "Updated preference", TurnID: "0"},
			true,
		); err != nil {
			t.Fatal(err)
		}
		doc, err := s.Undo(key, l.changes[0].ID)
		if err != nil || len(l.removed) != 0 || !reflect.DeepEqual(edited, doc) {
			t.Fatalf("undo removal = %+v, %v", doc, err)
		}
	})
	t.Run("Should hide a forgotten line after its removal marks expire", func(t *testing.T) {
		t.Parallel()
		s, ledger, before, _ := setup(t, false)
		entry := before.Entries[9]
		if _, err := s.ForgetEntry(key, entry.EntryDigest); err != nil {
			t.Fatal(err)
		}
		ledger.forgotten = nil
		changes, err := s.AsAgent().Changes(key)
		if err != nil || len(changes) == 0 || len(changes[0].Before) != 0 {
			t.Fatalf("agent view = %+v, %v", changes, err)
		}
		if _, err := s.Undo(key, changes[0].ID); err != nil {
			t.Fatal(err)
		}
		changes, err = s.AsAgent().Changes(key)
		if err != nil || !slices.Contains(changes[0].After, entry.Text) {
			t.Fatalf("restored line = %+v, %v", changes, err)
		}
	})
	assertChangedAgain := func(t *testing.T, s *Store, id string) {
		t.Helper()
		history, err := s.Changes(key)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(history, func(item Change) bool { return item.ID == id })
		if i < 0 || history[i].CanUndo || history[i].UndoReason != ErrChangedAgain.Error() {
			t.Fatalf("expected a conflict for %s in %+v", id, history)
		}
		if _, err := s.Undo(key, id); !errors.Is(err, ErrChangedAgain) {
			t.Fatalf("undo = %v", err)
		}
	}
	t.Run("Should protect a later copy until both intervening changes are undone", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		ledger := &learningLedger{removed: map[[2]string]bool{}}
		s.BindLedger(ledger)
		previous := digest("")
		for _, content := range []string{"A\n", "", "A\n", "A\nB\n"} {
			doc, err := s.Write(key, content, previous)
			if err != nil {
				t.Fatal(err)
			}
			previous = doc.Digest
		}
		writes := ledger.changes
		if len(writes) != 4 {
			t.Fatalf("expected four writes, got %d", len(writes))
		}
		first := writes[3].ID
		assertChangedAgain(t, s, first)
		if doc, err := s.Read(key); err != nil || doc.Digest != previous {
			t.Fatalf("refusal changed memory = %+v, %v", doc, err)
		}
		for _, id := range []string{writes[1].ID, writes[2].ID} {
			if _, err := s.Undo(key, id); err != nil {
				t.Fatal(err)
			}
		}
		history, err := s.Changes(key)
		if err != nil || len(history) != 6 || !history[5].CanUndo {
			t.Fatalf("history after undo = %+v, %v", history, err)
		}
		if doc, err := s.Undo(key, first); err != nil || doc.Content != "B\n" {
			t.Fatalf("unrelated note = %+v, %v", doc, err)
		}
	})
	t.Run("Should protect a later copy of an archived note", func(t *testing.T) {
		t.Parallel()
		s, _, before, id := setup(t, false)
		edited, err := s.EditEntry(key, before.Entries[8].EntryDigest, "Different preference")
		if err != nil || len(edited.Entries) != 1 {
			t.Fatalf("archive edit = %+v, %v", edited, err)
		}
		if _, err := s.EditEntry(key, edited.Entries[0].EntryDigest, preference); err != nil {
			t.Fatal(err)
		}
		assertChangedAgain(t, s, id)
	})
	t.Run("Should protect a manual addition that acquired sources in a later merge", func(t *testing.T) {
		t.Parallel()
		s, ledger, _, _ := setup(t, false)
		later := now.AddDate(0, 0, 2)
		if _, err := s.Add(key, later, "Global", preference, ""); err != nil {
			t.Fatal(err)
		}
		id := ledger.changes[0].ID
		if err := s.Tidy(t.Context(), key, later, nil); err != nil {
			t.Fatal(err)
		}
		assertChangedAgain(t, s, id)
	})
	t.Run("Should protect a later source replacement even when the same sources return", func(t *testing.T) {
		t.Parallel()
		s, ledger, before, id := setup(t, false)
		entry := before.Entries[9].EntryDigest
		original := ledger.changes[0].Sources.After[entry]
		for i, replacement := range [][]Source{original[:1], original} {
			all, err := s.sources(key)
			if err != nil {
				t.Fatal(err)
			}
			change := Record{ID: fmt.Sprintf("source-%d", i), Kind: kindEdit, Sources: newSources()}
			change.Sources.set(all, entry, replacement)
			if err := ledger.ApplyMemoryChange(key, &change); err != nil {
				t.Fatal(err)
			}
		}
		assertChangedAgain(t, s, id)
	})
	t.Run("Should refuse when a removed line returned", func(t *testing.T) {
		t.Parallel()
		s, _, before, id := setup(t, false)
		doc, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write(key, before.Content, doc.Digest); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Undo(key, id); !errors.Is(err, ErrAlreadyBack) {
			t.Fatalf("returned note = %v", err)
		}
	})
	t.Run("Should refuse a merge undo above the memory limit", func(t *testing.T) {
		t.Parallel()
		s, _, _, id := setup(t, false)
		doc, err := s.Read(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write(
			key,
			doc.Content+strings.Repeat("later\n", MaxLines-doc.Budget.Lines),
			doc.Digest,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Undo(key, id); !errors.Is(err, ErrBudgetExceeded) {
			t.Fatalf("budget = %v", err)
		}
	})
	t.Run("Should join equal notes when the provider fails and retry the comparison", func(t *testing.T) {
		t.Parallel()
		s, l, _, id := setup(t, false)
		if _, err := s.Undo(key, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(key, now, "Global", "Another fact", ""); err != nil {
			t.Fatal(err)
		}
		fail := errors.New("model unavailable")
		calls := 0
		propose := func(context.Context, Key, []Candidate) ([]Pair, error) { calls++; return nil, fail }
		l.tidy = ""
		for i := range 2 {
			if err := s.Tidy(t.Context(), key, now.AddDate(0, 0, i), propose); !errors.Is(err, fail) {
				t.Fatalf("comparison = %v", err)
			}
		}
		if doc, err := s.Read(key); err != nil || len(doc.Entries) != 10 || calls != 2 || l.tidy != "" {
			t.Fatalf("notes = %+v, err = %v, calls = %d", doc, err, calls)
		}
	})
	t.Run("Should reject proposals that lose facts", func(t *testing.T) {
		t.Parallel()
		for _, pair := range [][2]string{
			{"Pay 20", "Pay 2"}, {"Meet 2026-02-02", "Meet 2026-02-01"}, {"Call Maria", "Call Mariana"},
			{"Email a@site.dev", "Email a@site.net"}, {"Keep “ID”", "Keep “Id”"},
			{"Never send", "send"}, {"Não envie", "envie"}, {"don't send", "send"}, {"sem açúcar", "açúcar"},
			{"if it rains, use A", "use A"}, {"use A only on Monday", "use A"}, {"use A unless unavailable", "use A"},
			{"use A except Sundays", "use A"}, {"use A when active", "use A"}, {"use A until Monday", "use A"},
			{"se chover, use A", "use A"}, {"use A só de manhã", "use A"}, {"use A somente hoje", "use A"},
			{"use A apenas no sábado", "use A"}, {"use A exceto no sábado", "use A"}, {"use A quando chover", "use A"},
			{"use A até sábado", "use A"}, {"use A a menos que chova", "use A"},
		} {
			if preservesFacts(pair[0], pair[1]) {
				t.Errorf("accepted %q", pair)
			}
		}
	})
}
