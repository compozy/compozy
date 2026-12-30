package agentmemory

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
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
			restored.Budget != reopened.Budget || !slices.Equal(restored.Entries, reopened.Entries) {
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

func (l interruptedEditLedger) CommitMemoryOrigin(key Key, old, next string, source Source) error {
	if source.PendingReplace == nil {
		return ErrConflict
	}
	if err := l.learningLedger.CommitMemoryOrigin(key, old, next, source); err != nil {
		return err
	}
	if !l.published {
		return ErrConflict
	}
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
				if len(ledger.origins) != 2 {
					t.Fatalf("staged origins = %v", ledger.origins)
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
				if err := s.beginRemoval(key, old.Content, next, next); err != nil {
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
					if _, err := s.save(dir, old.Content, next, ""); err != nil {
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
				if _, err := s.save(dir, old.Content, old.Content+entry+"\n", ""); err != nil {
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
