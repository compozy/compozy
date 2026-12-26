package config

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/compozy/compozy/internal/fileutil"
)

const agentMCPOriginalPrefix = ".compozy-agent-before-removal-"

func (f agentMCPFile) needsRecovery() bool {
	return f.committed != nil || f.original != ""
}

// Keep the old inode when a removal changes a file. A writer that already
// has it open can still save through its descriptor after publication.
func (f *agentMCPFile) publishRemoval(
	ctx context.Context, dir *fileutil.Directory, contents []byte, overwrite bool, write agentMCPWriter,
) error {
	if f.prior == nil || !overwrite {
		return f.publish(ctx, dir, contents, overwrite, write)
	}
	if err := f.verify(ctx, dir, f.name); err != nil {
		return err
	}
	if f.unchanged(contents) {
		return nil
	}
	if err := f.beginJournal(ctx, dir); err != nil {
		return err
	}
	if err := f.retainOriginal(ctx, dir); err != nil {
		return fmt.Errorf("config: preserve %q before removal: %w", f.name, err)
	}
	// An editor may have recreated the live path. Never replace its entry.
	var err error
	f.after = contents
	f.committed, err = write(ctx, dir, f.name, contents, privateFileMode, false)
	if errors.Is(err, os.ErrExist) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	if err != nil {
		return fmt.Errorf("config: publish %q: %w", f.name, err)
	}
	return nil
}

func (f agentMCPFile) unchanged(contents []byte) bool {
	if bytes.Equal(f.before, contents) {
		return true
	}
	if f.name == MCPJSONName {
		return false
	}
	// A sidecar-only removal must preserve comments and formatting in AGENT.md.
	current, err := ParseAgentDef(f.before)
	if err != nil {
		return false
	}
	previous, _, err := RenderAgentDefinition(AgentDefinitionDraftFromDef(current))
	return err == nil && bytes.Equal(previous, contents)
}

func (f *agentMCPFile) retainOriginal(ctx context.Context, dir *fileutil.Directory) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := dir.OpenRegularFile(f.name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	info, err := source.Stat()
	if err != nil || !os.SameFile(f.prior, info) || info.Mode().Perm() != f.prior.Mode().Perm() {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != privateFileMode {
		if err := source.Chmod(privateFileMode); err != nil {
			return err
		}
		defer func() {
			if f.original == "" {
				err = errors.Join(err, source.Chmod(info.Mode().Perm()))
			}
		}()
	}
	if err := fileutil.CheckPrivateFile(source); err != nil {
		return err
	}
	f.protected, err = source.Stat()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	backup := agentMCPOriginalPrefix + f.name + "-" + rand.Text()
	moved, err := dir.MoveRegularFileNoReplace(source, f.name, backup)
	if moved {
		f.original = backup
	}
	if err != nil {
		return err
	}
	return f.verifyOriginal(ctx, dir)
}

func (f agentMCPFile) verifyOriginal(ctx context.Context, dir *fileutil.Directory) error {
	original := agentMCPFile{before: f.before, prior: f.protected}
	return original.verify(ctx, dir, f.original)
}

func (u *AgentMCPUpdate) verifyPublication(ctx context.Context, dir *fileutil.Directory) error {
	if err := u.verify(ctx, dir); err != nil {
		return err
	}
	for _, file := range u.files {
		if file.original != "" {
			if err := file.verifyOriginal(ctx, dir); err != nil {
				return err
			}
		}
	}
	return nil
}

// Return the actual displaced inode on failure, including edits made by
// another writer. Do not overwrite a new save at the live name.
func (f *agentMCPFile) returnOriginal(ctx context.Context, dir *fileutil.Directory) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := dir.OpenRegularFile(f.original)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	info, err := source.Stat()
	if err != nil || !os.SameFile(info, f.prior) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	moved, err := dir.MoveRegularFileNoReplace(source, f.original, f.name)
	if moved {
		f.original = ""
		if runtime.GOOS != "windows" && info.Mode().Perm() != f.prior.Mode().Perm() &&
			info.Mode().Perm() == privateFileMode {
			err = errors.Join(err, source.Chmod(f.prior.Mode().Perm()))
		}
	}
	return err
}
