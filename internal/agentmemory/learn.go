package agentmemory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

var ErrInvalidLearning = errors.New("invalid memory proposal")

type Learning struct {
	Action  string `json:"action"`
	Text    string `json:"text"`
	Until   string `json:"until"`
	Replace string `json:"replace"`
	TurnID  string `json:"turn_id"`
	Quote   string `json:"quote"`
}

// MatchesEntryDigest compares a replay against its original Markdown entry, including the date.
func (proposal Learning) MatchesEntryDigest(id string, source Source) bool {
	created := time.UnixMilli(source.CreatedAt)
	for _, at := range []time.Time{created, created.UTC()} {
		entry, err := FormatEntry(at, "Global", strings.TrimSpace(proposal.Text), proposal.Until)
		if err == nil && digest(entry) == id {
			return true
		}
	}
	return false
}

var oneTimeDetail = regexp.MustCompile(
	`(?i)\b(otp|verification code|one[- ]time (code|password)|código de verificação|seat( number)? [0-9]{1,3}[a-z]|assento [0-9]{1,3}[a-z])\b`,
)

// Learn checks the original operator turn again after the model returns.
func (s *Store) Learn(key Key, now time.Time, sessionID, operator string, proposal Learning, enabled bool) error {
	if !enabled || proposal.Action == "none" {
		return nil
	}
	entry, err := learningEntry(now, sessionID, operator, proposal)
	if err != nil || entry == "" {
		return err
	}
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return err
	}
	if s.ledger == nil {
		return errors.New("memory provenance is unavailable")
	}
	source := Source{SessionID: sessionID, TurnID: proposal.TurnID, Quote: proposal.Quote, CreatedAt: now.UnixMilli()}
	removed, err := s.ledger.MemoryRemoved(key, source)
	if err != nil || removed {
		return err
	}
	old, err := readFile(filepath.Join(dir, activeFile))
	if err != nil {
		return err
	}
	all := lines(old)
	if slices.Contains(all, entry) {
		return s.attachSource(key, dir, old, entry, source)
	}
	switch proposal.Action {
	case kindAdd:
		if proposal.Replace != "" {
			return errors.Join(ErrInvalidLearning, ErrConflict)
		}
		all = append(all, entry)
	case "replace":
		if err := replaceLearnedEntry(all, proposal.Replace, entry); err != nil {
			return err
		}
	}
	kept, archived, err := Overflow(join(all))
	if err != nil {
		return err
	}
	sources, err := s.sources(key)
	if err != nil {
		return err
	}
	r := Record{Author: daemon, Kind: kindAdd, Sources: newSources()}
	id := digest(entry)
	r.Sources.set(sources, id, []Source{source})
	if proposal.Replace != "" {
		r.Kind = kindEdit
		r.Sources.move(sources, proposal.Replace, id)
	}
	return s.saveUpdate(key, dir, old, join(all), kept, archived, &r)
}

// Two operator turns can teach the same wording on the same date.
func (s *Store) attachSource(key Key, dir, content, entry string, source Source) error {
	all, err := s.sources(key)
	if err != nil {
		return err
	}
	id := digest(entry)
	prior := all[id]
	if len(prior) == 0 || slices.ContainsFunc(prior, func(v Source) bool {
		return v.SessionID == source.SessionID && v.TurnID == source.TurnID
	}) {
		return nil
	}
	r := Record{Author: daemon, Kind: kindMerge, Sources: newSources()}
	r.Sources.Survivors = []string{id}
	r.Sources.set(all, id, append(slices.Clone(prior), source))
	return s.saveUpdate(key, dir, content, content, content, "", &r)
}

// Recover a stop on either side of the atomic Markdown write. Never assign an
// unrelated existing note to a replay just because its wording matches.
func (s *Store) finishLearning(key Key, dir string) error {
	origins, err := s.origins(key)
	if err != nil {
		return err
	}
	for id, source := range origins {
		if source.PendingReplace == nil {
			continue
		}
		present, err := hasMemoryDigest(dir, id)
		if err != nil {
			return err
		}
		if !present {
			if err := s.ledger.CommitMemoryOrigin(key, id, "", Source{}); err != nil {
				return err
			}
			continue
		}
		old := *source.PendingReplace
		source.PendingReplace = nil
		if err := s.ledger.CommitMemoryOrigin(key, old, id, source); err != nil {
			return err
		}
	}
	return nil
}

func hasMemoryDigest(dir, id string) (bool, error) {
	current, err := readMemory(dir)
	if err != nil {
		return false, err
	}
	return current.containsDigest(id), nil
}

func (f files) containsDigest(id string) bool {
	for _, content := range []string{f.active, f.archive} {
		for _, line := range lines(content) {
			if digest(line) == id {
				return true
			}
		}
	}
	return false
}

func learningEntry(now time.Time, sessionID, operator string, proposal Learning) (string, error) {
	if proposal.Action != kindAdd && proposal.Action != "replace" || sessionID == "" || proposal.TurnID == "" ||
		strings.TrimSpace(proposal.Quote) == "" || !strings.Contains(redact.String(operator), proposal.Quote) {
		return "", errors.Join(ErrInvalidLearning, errors.New("invalid source for a memory note"))
	}
	if oneTimeDetail.MatchString(proposal.Text + " " + proposal.Quote) {
		return "", nil
	}
	if strings.Contains(proposal.Text+proposal.Quote, redact.Marker) ||
		proposal.Quote != redact.String(proposal.Quote) ||
		proposal.Text != redact.String(proposal.Text) {
		return "", errors.Join(ErrInvalidLearning, errors.New("the memory note contains a secret"))
	}
	text := strings.TrimSpace(proposal.Text)
	if strings.Contains(strings.ToLower(text), "[rule]") {
		return "", errors.Join(ErrInvalidLearning, ErrRuleProtected)
	}
	entry, err := FormatEntry(now, "Global", text, proposal.Until)
	if err != nil {
		return "", errors.Join(ErrInvalidLearning, err)
	}
	if expiredNote(entry, now) {
		return "", errors.Join(ErrInvalidLearning, ErrConflict)
	}
	return entry, nil
}

func replaceLearnedEntry(all []string, id, entry string) error {
	found := false
	for i, line := range all {
		if digest(line) != id {
			continue
		}
		if IsRule(line) {
			return errors.Join(ErrInvalidLearning, ErrRuleProtected)
		}
		found = true
		all[i] = entry
	}
	if !found {
		return errors.Join(ErrInvalidLearning, ErrConflict)
	}
	return nil
}

// Profile deletion can finish while the derived database is unavailable.
func (s *Store) pruneIndex(ctx context.Context, root string) error {
	index := s.currentIndex()
	if index == nil {
		return nil
	}
	profiles, err := index.IndexedMemoryProfiles(ctx)
	if err != nil {
		return err
	}
	for _, id := range profiles {
		if id == "" || id == "." || id == ".." || filepath.Base(id) != id {
			continue
		}
		_, err := os.Lstat(filepath.Join(root, id))
		if errors.Is(err, os.ErrNotExist) {
			if err := index.DeleteProfileMemoryNotes(ctx, id); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// Sweep visits existing memory directories only. It never follows a symlink or visits revisions.
func (s *Store) Sweep(ctx context.Context, now time.Time) error {
	return s.sweep(ctx, now, nil, false)
}
func (s *Store) Daily(ctx context.Context, now time.Time, propose Propose) error {
	return s.sweep(ctx, now, propose, true)
}
func (s *Store) sweep(ctx context.Context, now time.Time, propose Propose, tidy bool) error {
	root := filepath.Join(s.home, "agent-memory")
	failures := []error{s.pruneIndex(ctx, root)}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, err)
			}
			return nil
		}
		if !entry.IsDir() || path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(relative, string(filepath.Separator))
		if len(parts) < 3 {
			return nil
		}
		if !strings.Contains(parts[2], ".retired-") {
			key := Key{ProfileID: parts[0], Origin: parts[1], Agent: parts[2]}
			if err := s.ArchiveExpired(key, now); err != nil {
				failures = append(failures, err)
			} else if tidy {
				if err := s.Tidy(ctx, key, now, propose); err != nil {
					failures = append(failures, err)
				}
			}
		}
		return filepath.SkipDir
	})
	return errors.Join(err, errors.Join(failures...))
}
