package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

// AgentMCPUpdate retains the authored bytes until the catalog publishes a removal.
type AgentMCPUpdate struct {
	path      string
	directory os.FileInfo
	files     [2]agentMCPFile
}

type agentMCPFile struct {
	name             string
	before, after    []byte
	existed, written bool
	mode             os.FileMode
	committed        os.FileInfo
}

var errAgentMCPFilesChanged = errors.New(
	"config: agent files changed during publication. Reload the agent before another update",
)

func (u *AgentMCPUpdate) Write(
	path string,
	draft AgentDefinitionDraft,
	additions []MCPServer,
	removals []string,
) (AgentDef, error) {
	return createAgentDefWithMCPServers(
		path,
		draft,
		true,
		additions,
		removals,
		CreateAgentDefFile,
		writePersistedFileInDirectory,
		u,
	)
}

func readAgentMCPFiles(dir *fileutil.Directory, path, name string) ([2]agentMCPFile, error) {
	files := [2]agentMCPFile{{name: name, written: true}, {name: MCPJSONName}}
	labels := [...]string{"agent definition", "agent MCP sidecar"}
	for i := range files {
		file := &files[i]
		content, info, err := readOptionalRegularFileInfoFromDirectory(
			dir, file.name, filepath.Join(filepath.Dir(path), file.name), labels[i],
		)
		if err != nil {
			return files, err
		}
		if info != nil {
			file.before, file.existed, file.mode = content, true, info.Mode().Perm()
		}
	}
	return files, nil
}

func (f agentMCPFile) definitionWriteError(
	err error,
	dir *fileutil.Directory,
	path string,
	write func(*fileutil.Directory, string, string, []byte, bool) error,
) error {
	if !errors.Is(err, fileutil.ErrPublishedNotDurable) {
		return err
	}
	return errors.Join(err, f.revert(dir, path, write))
}

func (f agentMCPFile) revert(
	dir *fileutil.Directory, path string, write func(*fileutil.Directory, string, string, []byte, bool) error,
) error {
	if f.existed {
		return write(dir, f.name, path, f.before, true)
	}
	if err := dir.RemoveRegularFile(f.name); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (u *AgentMCPUpdate) prepare(
	dir *fileutil.Directory,
	path string,
	draft AgentDefinitionDraft,
	files [2]agentMCPFile,
) error {
	if !files[0].existed {
		return errAgentMCPFilesChanged
	}
	markdown, _, err := RenderAgentDefinition(draft)
	if err != nil {
		return err
	}
	u.path = filepath.Dir(path)
	u.files = files
	u.files[0].after = markdown
	u.directory, err = dir.Stat()
	return err
}

func (u *AgentMCPUpdate) bind(dir *fileutil.Directory) error {
	for i := range u.files {
		file := &u.files[i]
		if !file.written {
			continue
		}
		content, info, err := dir.ReadRegularFile(file.name)
		if err != nil || !bytes.Equal(content, file.after) {
			return errors.Join(errAgentMCPFilesChanged, err)
		}
		file.committed = info
	}
	return nil
}

// Restore checks both targets before replacing either one. A later author
// owns a changed file, even if its parsed agent digest is unchanged.
func (u *AgentMCPUpdate) Restore() (err error) {
	dir, err := fileutil.OpenDirectoryForMutation(u.path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	info, err := dir.Stat()
	if err != nil || !os.SameFile(u.directory, info) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	for _, file := range u.files {
		if err := file.verify(dir); err != nil {
			return err
		}
	}
	for _, file := range u.files {
		if !file.written ||
			file.existed && file.mode == file.committed.Mode().Perm() && bytes.Equal(file.before, file.after) {
			continue
		}
		if !file.existed {
			return file.removeNew(dir)
		}
		if err := dir.AtomicWriteFileIf(
			file.name,
			file.before,
			file.mode,
			func() error { return file.verify(dir) },
		); err != nil {
			return err
		}
	}
	return nil
}

func (f agentMCPFile) verify(dir *fileutil.Directory) error {
	content, info, err := dir.ReadRegularFile(f.name)
	if !f.written && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !f.written || f.committed == nil || !os.SameFile(info, f.committed) ||
		info.Mode().Perm() != f.committed.Mode().Perm() ||
		!bytes.Equal(content, f.after) {
		return errors.Join(errAgentMCPFilesChanged, err)
	}
	return nil
}

func (f agentMCPFile) removeNew(dir *fileutil.Directory) (err error) {
	source, err := dir.OpenRegularFile(f.name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if err := f.verify(dir); err != nil {
		return err
	}
	return dir.RemoveBoundRegularFile(source, f.name)
}
