package agentmemory

import (
	"encoding/json/v2"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const pendingImport = ".pending-import"
const userOrigin = "user"

type memoryImport struct {
	Generation string `json:"generation"`
	Before     string `json:"before"`
	Content    string `json:"content"`
}

// PublishImport reserves the document under its usual lock. The atomic
// publication of import.json commits the notes as well as the agent. A
// restart can finish the write without guessing which side of the rename won.
func (s *Store) PublishImport(key Key, before, after, generation string, publish func() error) error {
	defer s.lock(key)()
	if key.Origin != userOrigin || generation == "" || !appendsLines(before, after) {
		return ErrConflict
	}
	dir, err := s.prepare(key)
	if err != nil {
		return err
	}
	old, err := readFile(filepath.Join(dir, activeFile))
	if err != nil || old != before {
		return ErrConflict
	}
	if before == after {
		return publish()
	}
	if !fits(after) {
		return ErrBudgetExceeded
	}
	if !slices.Equal(rawRules(before), rawRules(after)) {
		return ErrRuleProtected
	}
	data, err := json.Marshal(memoryImport{Generation: generation, Before: digest(before), Content: after})
	if err != nil {
		return err
	}
	root, err := fileutil.OpenOrCreateDirectory(dir, 0700)
	if err != nil {
		return err
	}
	defer func() {
		if err := root.Close(); err != nil {
			slog.Warn("Could not close the agent memory directory.", "agent", key.Agent)
		}
	}()
	if err := root.AtomicWriteFile(pendingImport, data, 0600, false); err != nil {
		return err
	}
	if err := publish(); err != nil {
		// A failed rollback can leave the new receipt live. The next read checks its generation.
		return err
	}
	// Once the agent is visible, a failed projection stays recoverable on read.
	if err := s.finishImport(key, dir); err != nil {
		slog.Warn("The next memory access will retry the import.", "agent", key.Agent, "profile_id", key.ProfileID)
	}
	return nil
}

func (s *Store) finishImport(key Key, dir string) error {
	if key.Origin != userOrigin {
		return nil
	}
	data, _, err := fileutil.ReadRegularFile(filepath.Join(dir, pendingImport), MaxBytes*8)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var pending memoryImport
	if json.Unmarshal(data, &pending) != nil || pending.Generation == "" || !fits(pending.Content) {
		return ErrConflict
	}
	var marker struct {
		Generation string    `json:"generation"`
		Profile    string    `json:"profile"`
		Date       time.Time `json:"date"`
	}
	path := filepath.Join(s.home, "agents", key.Agent, "import.json")
	raw, _, err := fileutil.ReadRegularFile(path, 8<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && json.Unmarshal(raw, &marker) != nil {
		return ErrConflict
	}
	if marker.Generation == pending.Generation {
		if marker.Profile != key.ProfileID {
			return ErrConflict
		}
		if err := s.applyImport(key, dir, pending, marker.Date); err != nil {
			return err
		}
	}
	return fileutil.AtomicRemoveFile(filepath.Join(dir, pendingImport))
}

func (s *Store) applyImport(key Key, dir string, pending memoryImport, date time.Time) error {
	old, err := readFile(filepath.Join(dir, activeFile))
	if err != nil || old == pending.Content {
		return err
	}
	if digest(old) != pending.Before || !slices.Equal(rawRules(old), rawRules(pending.Content)) ||
		!appendsLines(old, pending.Content) {
		return ErrConflict
	}
	all, err := s.sources(key)
	if err != nil {
		return err
	}
	r := Record{Author: operator, Kind: kindAdd, Sources: newSources()}
	source := Source{ImportID: pending.Generation, CreatedAt: date.UnixMilli()}
	for _, added := range difference(lines(pending.Content), lines(old)) {
		id := digest(added.Text)
		if _, seen := r.Sources.After[id]; !seen {
			r.Sources.set(all, id, append(slices.Clone(all[id]), source))
		}
	}
	return s.saveUpdate(key, dir, old, pending.Content, pending.Content, "", &r)
}

func appendsLines(before, after string) bool {
	if before == "" || before == after {
		return true
	}
	return strings.HasPrefix(after, strings.TrimSuffix(before, "\n")+"\n")
}
