package config

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const agentMCPRecoveryTimeout = 10 * time.Second

// AgentMCPUpdate retains the authored bytes until the catalog publishes a removal.
type AgentMCPUpdate struct {
	RecoveryTimeout time.Duration
	path            string
	directory       os.FileInfo
	files           [2]agentMCPFile
	writesComplete  bool
}

type agentMCPFile struct {
	name, retained, original string
	pending                  *agentMCPJournal
	protected                os.FileInfo
	before, after            []byte
	prior, committed         os.FileInfo
}

type agentMCPWriter func(context.Context, *fileutil.Directory, string, []byte, os.FileMode, bool) (os.FileInfo, error)

var errAgentMCPFilesChanged = errors.New(
	"config: agent files changed during publication. Reload the agent before another update",
)

// Write commits an attachment removal and records both published identities for recovery.
func (u *AgentMCPUpdate) Write(
	ctx context.Context,
	path string,
	draft AgentDefinitionDraft,
	additions []MCPServer,
	removals []string,
) (AgentDef, error) {
	return createAgentDefWithMCPServers(ctx, path, draft, true, additions, removals, writeAgentMCPFile, u)
}

func writeAgentMCPFile(
	ctx context.Context, dir *fileutil.Directory, name string, data []byte, mode os.FileMode, replace bool,
) (os.FileInfo, error) {
	return dir.AtomicWriteFileWithIdentity(ctx, name, data, mode, replace)
}

func (u *AgentMCPUpdate) prepare(ctx context.Context, dir *fileutil.Directory, path, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := dir.Stat()
	if err != nil {
		return err
	}
	*u = AgentMCPUpdate{
		RecoveryTimeout: u.RecoveryTimeout,
		path:            filepath.Dir(path),
		directory:       info,
		files:           [2]agentMCPFile{{name: name}, {name: MCPJSONName}},
	}
	if err := recoverAgentMCPJournals(dir, u.path); err != nil {
		return err
	}
	labels := [...]string{"agent definition", "agent MCP sidecar"}
	for i := range u.files {
		file := &u.files[i]
		file.before, file.prior, err = readOptionalRegularFileInfoFromDirectory(
			ctx, dir, file.name, filepath.Join(u.path, file.name), labels[i],
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *agentMCPFile) publish(
	ctx context.Context, dir *fileutil.Directory, contents []byte, overwrite bool, write agentMCPWriter,
) error {
	if err := f.verify(ctx, dir, f.name); err != nil {
		return err
	}
	var err error
	f.after = contents
	f.committed, err = write(ctx, dir, f.name, contents, privateFileMode, overwrite && f.prior != nil)
	if err != nil {
		return fmt.Errorf("config: publish %q: %w", f.name, err)
	}
	return nil
}

// RecoveryContext gives a failed publication a bounded lifetime after the caller disconnects.
func (u *AgentMCPUpdate) RecoveryContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := u.RecoveryTimeout
	if timeout <= 0 {
		timeout = agentMCPRecoveryTimeout
	}
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

// Restore checks both targets before moving either one. A later author owns a
// changed file, even if its parsed agent digest is unchanged.
func (u *AgentMCPUpdate) Restore(ctx context.Context) error {
	return u.withDirectory(ctx, func(dir *fileutil.Directory) error {
		err := u.restore(ctx, dir, writeAgentMCPFile)
		return errors.Join(err, u.finishJournals(dir))
	})
}

// WithRecoveryFiles identifies displaced files without changing the original failure.
func (u *AgentMCPUpdate) WithRecoveryFiles(cause error) error {
	for _, file := range u.files {
		if file.original != "" {
			cause = fmt.Errorf("%w\nconfig: inspect %q for earlier edits to %q", cause, file.original, file.name)
		}
		if file.retained != "" {
			cause = fmt.Errorf("%w\nconfig: inspect %q for later edits to %q", cause, file.retained, file.name)
		}
	}
	return cause
}

// Verify checks the files again after catalog reconciliation and before Vault cleanup.
func (u *AgentMCPUpdate) Verify(ctx context.Context) error {
	return u.withDirectory(ctx, func(dir *fileutil.Directory) error {
		return u.verify(ctx, dir)
	})
}

func (u *AgentMCPUpdate) withDirectory(ctx context.Context, run func(*fileutil.Directory) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := fileutil.OpenDirectoryForMutation(u.path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	info, err := dir.Stat()
	if err != nil || !os.SameFile(u.directory, info) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	return run(dir)
}

func (u *AgentMCPUpdate) verify(ctx context.Context, dir *fileutil.Directory) error {
	for _, file := range u.files {
		if err := file.verify(ctx, dir, file.name); err != nil {
			return err
		}
	}
	return nil
}

func (f agentMCPFile) verify(ctx context.Context, dir *fileutil.Directory, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	want, data := f.committed, f.after
	if want == nil {
		want, data = f.prior, f.before
	}
	content, info, err := dir.ReadRegularFile(name)
	if want == nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || want == nil || !os.SameFile(info, want) || info.Mode().Perm() != want.Mode().Perm() ||
		!bytes.Equal(content, data) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	return nil
}

func (u *AgentMCPUpdate) restore(ctx context.Context, dir *fileutil.Directory, write agentMCPWriter) error {
	var recoveryErr error
	for i := range u.files {
		file := &u.files[i]
		if file.committed == nil && file.original != "" {
			recoveryErr = errors.Join(recoveryErr, file.returnOriginal(ctx, dir))
		}
	}
	for _, file := range u.files {
		// A rejected write never owned its target. After publication, both
		// paths describe the update, including an unchanged or absent peer.
		if !u.writesComplete && file.committed == nil {
			continue
		}
		if err := file.verify(ctx, dir, file.name); err != nil {
			return errors.Join(recoveryErr, err)
		}
	}
	for i := range u.files {
		file := &u.files[i]
		if file.committed == nil || file.prior != nil && file.prior.Mode().Perm() == file.committed.Mode().Perm() &&
			bytes.Equal(file.before, file.after) {
			continue
		}
		if err := file.beginJournal(ctx, dir); err != nil {
			recoveryErr = errors.Join(recoveryErr, err)
			continue
		}
		if err := file.revert(ctx, dir, write); err != nil {
			recoveryErr = errors.Join(recoveryErr, fmt.Errorf("config: recover %q: %w", file.name, err))
		}
	}
	return errors.Join(recoveryErr, u.verify(ctx, dir))
}

// Move the candidate aside and inspect the displaced bytes. A check before a
// rename alone cannot protect another editor. Only create into a vacant name.
func (f *agentMCPFile) revert(ctx context.Context, dir *fileutil.Directory, write agentMCPWriter) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := dir.OpenRegularFile(f.name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	backup := ".compozy-agent-recovery-" + rand.Text()
	moved, err := dir.MoveRegularFileNoReplace(source, f.name, backup)
	if !moved {
		return err
	}
	// Return the displaced file on failure. A competing save keeps its name.
	// In that case report where the second version remains available.
	defer func() {
		if err == nil {
			return
		}
		recovered, moveErr := dir.MoveRegularFileNoReplace(source, backup, f.name)
		if !recovered {
			moveErr = fmt.Errorf("config: inspect retained agent file %q: %w", backup, moveErr)
		}
		err = errors.Join(err, moveErr)
	}()
	if err != nil {
		return err
	}
	if err := f.verify(ctx, dir, backup); err != nil {
		return err
	}
	restored := agentMCPFile{name: f.name, before: f.before, pending: f.pending}
	if f.original != "" {
		if err := f.returnOriginal(ctx, dir); err != nil {
			return err
		}
		restored.prior = f.prior
	} else if f.prior != nil {
		restored.prior, err = write(ctx, dir, f.name, f.before, f.prior.Mode().Perm(), false)
		if err != nil {
			return err
		}
	}
	if err := restored.verify(ctx, dir, f.name); err != nil {
		return err
	}
	if err := f.verify(ctx, dir, backup); err != nil {
		return err
	}
	// An editor can still write through a descriptor opened before the move.
	// Keep that inode reachable even after the final check and a successful recovery.
	restored.retained = backup
	*f = restored
	return nil
}
