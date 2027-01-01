package agentmemory

import (
	"encoding/json/v2"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	pendingImport = ".pending-import"
	importOrigin  = "user"
)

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
	if key.Origin != importOrigin || generation == "" || !strings.HasPrefix(after, before) {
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
	for _, line := range lines(strings.TrimPrefix(after, before)) {
		if IsRule(line) {
			return ErrRuleProtected
		}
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
			slog.Warn("Could not close the memory directory after an agent import.")
		}
	}()
	if err := root.AtomicWriteFile(pendingImport, data, 0600, false); err != nil {
		return err
	}
	if err := publish(); err != nil {
		return errors.Join(err, root.RemoveRegularFile(pendingImport))
	}
	// Once the agent is visible, a failed projection stays recoverable on read.
	if err := s.finishImport(key, dir); err == nil {
		s.refreshIndex(key, dir)
	}
	return nil
}

func (s *Store) finishImport(key Key, dir string) error {
	if key.Origin != importOrigin {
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
		Generation string `json:"generation"`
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
		old, err := readFile(filepath.Join(dir, activeFile))
		if err != nil {
			return err
		}
		if old != pending.Content {
			if digest(old) != pending.Before {
				return ErrConflict
			}
			if _, err := s.save(dir, old, pending.Content, ""); err != nil {
				return err
			}
		}
	}
	return fileutil.AtomicRemoveFile(filepath.Join(dir, pendingImport))
}
