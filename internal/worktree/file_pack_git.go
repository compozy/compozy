package worktree

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// Check only committed rules. An empty repository excludes the caller's index,
// worktree rules, .git/info/exclude and global excludes from check-ignore.
func (s *Service) ignoredAt(ctx context.Context, root, commit string, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, nil
	}
	tracked, rules, err := s.packTree(ctx, root, commit, names)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "compozy-ignore-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			s.logger.WarnContext(ctx, "Cannot remove temporary Git rules", "error", err)
		}
	}()
	if _, _, err = s.runner.Run(ctx, dir, "init", "--quiet", "--template="); err != nil {
		return nil, err
	}
	for name, oid := range rules {
		data, _, err := s.runner.Run(ctx, root, "--no-replace-objects", "cat-file", "blob", oid)
		if err != nil {
			return nil, err
		}
		if len(data) >= maxGitOutputBytes {
			return nil, fmt.Errorf("worktree: incomplete ignore rules in %s", name)
		}
		parent, base, err := fileutil.OpenOrCreateParentDirectory(filepath.Join(dir, filepath.FromSlash(name)), 0700)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(parent.AtomicWriteFile(base, data, 0600, false), parent.Close()); err != nil {
			return nil, err
		}
	}
	return s.checkIgnore(ctx, dir, names, tracked)
}

func (s *Service) checkIgnore(
	ctx context.Context,
	dir string,
	names []string,
	tracked map[string]bool,
) (map[string]bool, error) {
	ignored := make(map[string]bool)
	runner, ok := s.runner.(GitInputRunner)
	if !ok {
		return nil, errors.New("worktree: Git input is unavailable")
	}
	for len(names) > 0 {
		var input strings.Builder
		for len(names) > 0 && input.Len() < maxGitOutputBytes/2 {
			name := names[0]
			names = names[1:]
			if !tracked[name] {
				input.WriteString(name)
				input.WriteByte(0)
			}
		}
		if input.Len() == 0 {
			continue
		}
		out, _, err := runner.RunWithInput(
			ctx,
			dir,
			input.String(),
			"-c",
			"core.excludesFile="+os.DevNull,
			"-c",
			"core.ignoreCase=false",
			"check-ignore",
			"--no-index",
			"--stdin",
			"-z",
		)
		if err != nil && !gitExitedWithCode(err, 1) {
			return nil, err
		}
		if len(out) >= maxGitOutputBytes {
			return nil, errors.New("worktree: incomplete ignored file list")
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			if name != "" {
				ignored[name] = true
			}
		}
	}
	return ignored, nil
}

// A committed file, symlink or submodule also blocks every path below it.
func (s *Service) packTree(
	ctx context.Context,
	root, commit string,
	names []string,
) (map[string]bool, map[string]string, error) {
	if _, err := hex.DecodeString(commit); err != nil || (len(commit) != 40 && len(commit) != 64) {
		return nil, nil, errors.New("worktree: invalid starting commit")
	}
	wanted := make(map[string]bool)
	dirs := make(map[string]bool)
	for _, name := range names {
		if !safePackName(name) {
			return nil, nil, fileDenied(name, packOutside)
		}
		for p := name; p != "."; p = path.Dir(p) {
			wanted[strings.ToLower(p)] = true
			dirs[path.Join(path.Dir(p), ".gitignore")] = true
		}
	}
	blocked := make(map[string]bool)
	rules := make(map[string]string)
	err := s.readGitRecords(ctx, root, func(record []byte) error {
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 {
			return errors.New("worktree: invalid Git tree entry")
		}
		key := strings.ToLower(name)
		if wanted[key] {
			blocked[key] = true
		}
		if dirs[name] && strings.HasPrefix(fields[0], "100") {
			rules[name] = fields[2]
		}
		return nil
	}, "--no-replace-objects", "ls-tree", "-rz", "--full-tree", commit)
	if err != nil {
		return nil, nil, err
	}
	tracked := make(map[string]bool)
	for _, name := range names {
		for p := name; p != "."; p = path.Dir(p) {
			if blocked[strings.ToLower(p)] {
				tracked[name] = true
				break
			}
		}
	}
	return tracked, rules, nil
}
