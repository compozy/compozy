package worktree

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

type delegationSetupKey struct{}
type delegationSetup struct {
	fullAccess bool
	pack       *FilePack
}

func (s *Service) RunDelegationSetup(ctx context.Context, workspace, id string, fullAccess bool, pack *FilePack) error {
	ctx = context.WithValue(ctx, delegationSetupKey{}, delegationSetup{fullAccess, pack})
	state, detail, err := s.RunDeferredSetup(ctx, workspace, id)
	if err != nil {
		return err
	}
	if state == SetupFailed {
		return fmt.Errorf("worktree: setup failed: %s", detail)
	}
	return nil
}

func (s *Service) DelegationWorkspace(ctx context.Context, workspace, profile string) (Workspace, error) {
	return s.resolveProfileWorkspace(ctx, workspace, profile)
}

// The signed manifest supplies all names and lengths. The stream contains only file bytes.
func PackSize(pack *FilePack) (int64, error) {
	if err := validateFilePack(pack); err != nil {
		return 0, err
	}
	if len(pack.ReturnFiles) > MaxPackPaths {
		return 0, fileLimit(int64(len(pack.ReturnFiles)), MaxPackPaths, packPathUnit)
	}
	for _, name := range pack.ReturnFiles {
		if !safePackName(name) {
			return 0, fileDenied(name, packOutside)
		}
	}
	var size int64
	for _, entry := range pack.Files {
		if entry.Size < 0 || entry.Size > MaxPackBytes-size {
			return 0, fileLimit(size+entry.Size, MaxPackBytes, packByteUnit)
		}
		size += entry.Size
	}
	return size, nil
}

func WritePack(ctx context.Context, out io.Writer, pack *FilePack) error {
	return visitPack(ctx, pack, func(data []byte) error {
		_, err := out.Write(data)
		return err
	})
}

// PublishCollectedPack verifies the retained bytes without reading the child worktree again.
func PublishCollectedPack(ctx context.Context, pack FilePack, destination string) error {
	var contents [][]byte
	if err := visitPack(ctx, &pack, func(data []byte) error {
		contents = append(contents, data)
		return nil
	}); err != nil {
		return err
	}
	pack.Path = destination
	return writeFilePack(ctx, &pack, contents, true, "")
}

func visitPack(ctx context.Context, pack *FilePack, visit func([]byte) error) (err error) {
	if _, err := PackSize(pack); err != nil {
		return err
	}
	root, err := fileutil.OpenDirectory(pack.Path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	var used int64
	for _, entry := range pack.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := readPackFile(root, entry.Path, used)
		if err != nil {
			return err
		}
		if err := verifyPackEntry(entry, data); err != nil {
			return err
		}
		if err := visit(data); err != nil {
			return err
		}
		used += entry.Size
	}
	return nil
}

func verifyPackEntry(entry PackedFile, data []byte) error {
	if int64(len(data)) != entry.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != entry.Digest {
		return fmt.Errorf("worktree: packed file %s changed", entry.Path)
	}
	return nil
}

func ReadPack(ctx context.Context, in io.Reader, pack *FilePack) error {
	if _, err := PackSize(pack); err != nil {
		return err
	}
	contents := make([][]byte, len(pack.Files))
	for i, entry := range pack.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		contents[i] = make([]byte, entry.Size)
		if _, err := io.ReadFull(in, contents[i]); err != nil {
			return err
		}
		if err := verifyPackEntry(entry, contents[i]); err != nil {
			return err
		}
	}
	if n, err := io.Copy(io.Discard, io.LimitReader(in, 1)); err != nil || n != 0 {
		return errors.Join(err, errors.New("worktree: unexpected file data"))
	}
	return writeFilePack(ctx, pack, contents, true, "")
}

func delegationSetupAllowed(ctx context.Context, command string) bool {
	opts, ok := ctx.Value(delegationSetupKey{}).(delegationSetup)
	return !ok || opts.fullAccess || strings.TrimSpace(command) == ""
}

// ReadReturnedPack uses only the source's request to authorize paths. A changed input must match an exact name.
func (s *Service) ReadReturnedPack(ctx context.Context, in io.Reader, root string, input, output *FilePack) error {
	if err := AuthorizeReturnedPack(input, output); err != nil {
		return err
	}
	names := make([]string, len(output.Files))
	for i, file := range output.Files {
		names[i] = file.Path
	}
	ignored, err := s.ignoredAt(ctx, root, input.Commit, names)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !ignored[name] {
			return fileDenied(name, packNotIgnored)
		}
	}
	return ReadPack(ctx, in, output)
}

func AuthorizeReturnedPack(input, output *FilePack) error {
	if output.Commit != input.Commit {
		return ErrRefInvalid
	}
	output.Listed = input.ReturnFiles
	output.returnedInputs = make(map[string]string, len(input.Files))
	for _, entry := range input.Files {
		output.returnedInputs[entry.Path] = entry.Digest
	}
	if _, err := PackSize(output); err != nil {
		return err
	}
	return nil
}

func (s *Service) HasCommittedFile(ctx context.Context, root, commit, name string) bool {
	if !moveOID(commit) || !safePackName(name) {
		return false
	}
	out, _, err := s.runner.Run(ctx, root, "--no-replace-objects", "cat-file", "-t", commit+":"+name)
	return err == nil && strings.TrimSpace(string(out)) == "blob"
}

// DeleteReturnedCommit preserves another writer's ref if an import failed or the ref has changed.
func (s *Service) DeleteReturnedCommit(ctx context.Context, root, id, head string) error {
	git, err := s.moveGit(root)
	if err != nil {
		return err
	}
	ref, err := git.privateRef(ctx, subagentRefPrefix, id)
	if err != nil {
		return err
	}
	if !moveOID(head) {
		return ErrRefInvalid
	}
	current, err := git.value(ctx, "for-each-ref", "--format=%(objectname) %(refname)", ref)
	if err != nil || current != head+" "+ref {
		return err
	}
	return git.command(ctx, "update-ref", "--no-deref", "-d", ref, head)
}
