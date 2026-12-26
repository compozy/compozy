package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

// A journal covers only the interval in which an existing active name can be
// absent. Historical originals and recovery files are never recovery inputs.
const agentMCPJournalPrefix = ".compozy-agent-pending-"

type agentMCPJournal struct {
	name string
	file *os.File
}

type agentMCPJournalEntry struct {
	Version int    `json:"version"`
	Target  string `json:"target"`
	Before  []byte `json:"before"`
}

func (f *agentMCPFile) beginJournal(ctx context.Context, dir *fileutil.Directory) error {
	if f.prior == nil || f.pending != nil {
		return nil
	}
	if f.name != AgentDefinitionFileName && f.name != MCPJSONName {
		return errAgentMCPFilesChanged
	}
	if err := dir.CheckPrivatePermissions(); err != nil {
		return err
	}
	data, err := json.Marshal(agentMCPJournalEntry{Version: 1, Target: f.name, Before: f.before})
	if err != nil {
		return fmt.Errorf("config: encode agent recovery data: %w", err)
	}
	name := agentMCPJournalPrefix + f.name + ".txn"
	published, err := dir.AtomicWriteFileWithIdentity(ctx, name, data, privateFileMode, false)
	if err != nil {
		return fmt.Errorf("config: prepare %q recovery: %w", f.name, err)
	}
	pending, err := lockAgentMCPJournal(dir, name, published)
	if err != nil {
		return err
	}
	f.pending = pending
	return nil
}

// Only a process holding the lock on the same directory entry may mutate a
// live name. A process exit releases the lock, including after a power loss.
func lockAgentMCPJournal(
	dir *fileutil.Directory, name string, published os.FileInfo,
) (_ *agentMCPJournal, err error) {
	file, err := dir.OpenRegularFile(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, file.Close())
		}
	}()
	if err := fileutil.CheckPrivateFile(file); err != nil {
		return nil, err
	}
	locked, err := fileutil.TryLockFile(file)
	if err != nil || !locked {
		return nil, errors.Join(errAgentMCPFilesChanged, err)
	}
	info, err := file.Stat()
	if err != nil || published != nil && !os.SameFile(published, info) {
		return nil, errors.Join(errAgentMCPFilesChanged, err)
	}
	current, err := dir.OpenRegularFile(name)
	if err != nil {
		return nil, err
	}
	atName, statErr := current.Stat()
	if err := errors.Join(statErr, current.Close()); err != nil || !os.SameFile(info, atName) {
		return nil, errors.Join(errAgentMCPFilesChanged, err)
	}
	return &agentMCPJournal{name: name, file: file}, nil
}

func (j *agentMCPJournal) close() error {
	return errors.Join(fileutil.UnlockFile(j.file), j.file.Close())
}

func (u *AgentMCPUpdate) finishJournals(dir *fileutil.Directory) error {
	var result error
	for i := range u.files {
		file := &u.files[i]
		if file.pending == nil {
			continue
		}
		if err := file.pending.retire(dir, file.name); err != nil {
			result = errors.Join(result, fmt.Errorf("config: finish %q recovery: %w", file.name, err))
		}
		result = errors.Join(result, file.pending.close())
		file.pending = nil
	}
	return result
}

// Keep the durable record if the active name is absent or its publication is uncertain.
func (j *agentMCPJournal) retire(dir *fileutil.Directory, target string) error {
	active, err := dir.OpenRegularFile(target)
	if err != nil {
		return err
	}
	if err := errors.Join(active.Close(), dir.Sync()); err != nil {
		return err
	}
	return dir.RemoveBoundRegularFile(j.file, j.name)
}

func readAgentFileWithRecovery(
	dir *fileutil.Directory, name, path string, authored bool,
) ([]byte, os.FileInfo, error) {
	if authored && name == AgentDefinitionFileName {
		if err := recoverAgentMCPJournals(dir, filepath.Dir(path)); err != nil {
			return nil, nil, err
		}
	}
	return dir.ReadRegularFile(name)
}

func recoverAgentMCPJournals(dir *fileutil.Directory, path string) error {
	for _, target := range []string{AgentDefinitionFileName, MCPJSONName} {
		name := agentMCPJournalPrefix + target + ".txn"
		journal, err := lockAgentMCPJournal(dir, name, nil)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := errors.Join(journal.recover(dir, path, target), journal.close()); err != nil {
			return fmt.Errorf("config: recover %q: %w", target, err)
		}
	}
	return nil
}

func (j *agentMCPJournal) recover(dir *fileutil.Directory, path, target string) (err error) {
	data, err := io.ReadAll(j.file)
	if err != nil {
		return err
	}
	var entry agentMCPJournalEntry
	if err := json.Unmarshal(
		data,
		&entry,
	); err != nil || entry.Version != 1 || entry.Target != target ||
		entry.Before == nil {
		return errAgentMCPFilesChanged
	}
	writable, err := dir.ReopenForMutation(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, writable.Close()) }()
	if err := writable.CheckPrivatePermissions(); err != nil {
		return err
	}
	active, err := writable.OpenRegularFile(target)
	switch {
	case err == nil:
		if err := active.Close(); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
		// Exclusive creation also protects a save made during startup recovery.
		err := writable.AtomicWriteFile(target, entry.Before, privateFileMode, false)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	default:
		return err
	}
	return j.retire(writable, target)
}
