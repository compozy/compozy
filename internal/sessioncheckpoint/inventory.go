package sessioncheckpoint

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	gitIgnoreFile = ".gitignore"
	regular       = "100644"
	executable    = "100755"
	symlink       = "120000"
	gitlink       = "160000"
)

type treeEntry struct {
	mode, oid string
}

type inventory struct {
	entries    map[string]treeEntry
	copyLimits map[string]int64
	omittedLFS map[string]bool
	dirty      bool
}

// Relaxed stat checks can hide edits with the same size and modification time.
func (c checkout) trustsIndex(ctx context.Context) (bool, error) {
	const keys = `^core\.(autocrlf|trustctime|checkstat|ignorestat|symlinks)$`
	data, err := c.source.run(ctx, "config", "--null", "--get-regexp", keys)
	if err != nil {
		if ctx.Err() == nil && exited(err, 1) {
			return true, nil
		}
		return false, err
	}
	for setting := range strings.SplitSeq(string(data), "\x00") {
		switch strings.ToLower(setting) {
		case "", "core.autocrlf\nfalse", "core.trustctime\ntrue", "core.checkstat\ndefault", "core.ignorestat\nfalse",
			"core.symlinks\ntrue":
			continue
		default:
			return false, nil
		}
	}
	return true, nil
}

func localPath(name string) (string, error) {
	local, err := filepath.Localize(name)
	if err != nil || name == "." || !utf8.ValidString(name) || strings.ContainsAny(name, "\x00\\") {
		return "", ErrSkippedPathConflict
	}
	for part := range strings.SplitSeq(name, "/") {
		part = strings.ToLower(strings.TrimRight(part, ". "))
		if part == ".git" || strings.HasPrefix(part, "git~") || strings.HasPrefix(part, ".git:") {
			return "", ErrSkippedPathConflict
		}
	}
	return local, nil
}

func (c checkout) inventory(
	ctx context.Context,
	opts CaptureOptions,
) (inventory, []string, []string, error) {
	files := inventory{entries: make(map[string]treeEntry), copyLimits: make(map[string]int64)}
	inputs, err := c.inventoryInputs(ctx)
	if err != nil {
		return files, nil, nil, err
	}
	changed, ruleDirs, err := c.statusPaths(inputs.status, &files)
	if err != nil {
		return files, nil, nil, err
	}
	for record := range strings.SplitSeq(string(inputs.tracked), "\x00") {
		if record == "" {
			continue
		}
		meta, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 || !validOID(fields[2]) {
			return files, nil, nil, errors.New("invalid checkpoint index record")
		}
		if path.Base(name) == gitIgnoreFile {
			ruleDirs[path.Dir(name)] = true
		}
		entry := treeEntry{fields[1], fields[2]}
		if c.tree == "" || fields[0] != "H" || fields[3] != "0" || changed[name] {
			entry.oid = ""
			files.dirty = true
		}
		files.entries[name] = entry
	}
	names := slices.Sorted(maps.Keys(files.entries))
	// Refuse a modified or deleted protected path before reading its working bytes.
	for name := range changed {
		if opts.protected[name] {
			return files, nil, nil, ErrSkippedPathConflict
		}
	}
	root, err := os.OpenRoot(c.source.dir)
	if err != nil {
		return files, nil, nil, err
	}
	skipped, err := files.inspect(ctx, root, names, opts, inputs)
	if err := errors.Join(err, root.Close()); err != nil {
		return files, nil, nil, err
	}
	rules, err := c.ignoreRules(ctx, ruleDirs)
	return files, skipped, rules, err
}

func (files *inventory) inspect(
	ctx context.Context,
	root *os.Root,
	names []string,
	opts CaptureOptions,
	inputs inventoryInputs,
) ([]string, error) {
	limit := opts.MaxUntrackedFileBytes
	if limit <= 0 {
		limit = defaultUntrackedLimit
	}
	skipLFS, err := files.exceedsLFSBudget(ctx, root, names, inputs.attributes.lfs, opts.cleanLFSBudget)
	if err != nil {
		return nil, err
	}
	skipped := make(map[string]bool)
	dirs := map[string]bool{".": true}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := files.entries[name]
		local, err := localPath(name)
		if err != nil {
			return nil, err
		}
		if skipLFS && entry.oid != "" && inputs.attributes.lfs[name] {
			skipped[name] = true
			files.omitCleanLFS(name, opts.protected)
			continue
		}
		blocked, err := checkAncestors(root, name, dirs)
		if err != nil {
			return nil, err
		}
		if blocked != "" {
			skipped[blocked] = true
			delete(files.entries, name)
			continue
		}
		if entry.mode == gitlink {
			skipped[name] = true
			delete(files.entries, name)
			continue
		}
		verify := !inputs.trustIndex || inputs.attributes.verify[name]
		if entry.oid != "" && !verify && !inputs.checkMode {
			continue
		}
		skip, err := files.inspectFile(ctx, root, name, local, limit, verify)
		if err != nil {
			return nil, err
		}
		if skip {
			skipped[name] = true
		}
	}
	return slices.Sorted(maps.Keys(skipped)), nil
}

// Only restore needs to distinguish a new budget omission from other exclusions.
func (files *inventory) omitCleanLFS(name string, protected map[string]bool) {
	delete(files.entries, name)
	if protected == nil || protected[name] {
		return
	}
	if files.omittedLFS == nil {
		files.omittedLFS = make(map[string]bool)
	}
	files.omittedLFS[name] = true
}

func (files *inventory) inspectFile(
	ctx context.Context, root *os.Root, name, local string, limit int64, verify bool,
) (bool, error) {
	entry := files.entries[name]
	if entry.oid != "" && verify {
		raw, err := workingEntry(ctx, root, local, len(entry.oid))
		if err != nil || raw == entry {
			return false, err
		}
	}
	info, err := root.Lstat(local)
	if errors.Is(err, os.ErrNotExist) {
		files.dirty = true
		delete(files.entries, name)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if (!info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) || (entry.mode == "" && info.Size() > limit) {
		delete(files.entries, name)
		return true, nil
	}
	mode := gitMode(info)
	if entry.oid != "" && !verify && mode == entry.mode {
		return false, nil
	}
	if entry.mode == "" {
		files.copyLimits[name] = limit
	}
	files.dirty = true
	files.entries[name] = treeEntry{mode: mode}
	return false, nil
}

func gitMode(info os.FileInfo) string {
	if info.Mode()&os.ModeSymlink != 0 {
		return symlink
	}
	if info.Mode()&0o100 != 0 {
		return executable
	}
	return regular
}

// An independent repository or a link must never supply a parent directory.
func checkAncestors(root *os.Root, name string, dirs map[string]bool) (string, error) {
	parent := path.Dir(name)
	if dirs[parent] || parent == "." {
		return "", nil
	}
	if blocked, err := checkAncestors(root, parent, dirs); blocked != "" || err != nil {
		return blocked, err
	}
	local := filepath.FromSlash(parent)
	info, err := root.Lstat(local)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return parent, nil
	}
	if _, err := root.Lstat(filepath.Join(local, ".git")); err == nil {
		return parent, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if dirs != nil {
		dirs[parent] = true
	}
	return "", nil
}

func (s *Store) writeTree(ctx context.Context, c checkout, files inventory) (capturedTree, error) {
	scratch, err := os.MkdirTemp(c.shadow.dir, captureScratch)
	if err != nil {
		return capturedTree{}, err
	}
	entries := files.entries
	names := slices.Sorted(maps.Keys(entries))
	var pending []string
	var paths strings.Builder
	for _, name := range names {
		entry := entries[name]
		if entry.oid != "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return capturedTree{}, errors.Join(err, os.RemoveAll(scratch))
		}
		leaf := strconv.Itoa(len(pending))
		if err := copyBlob(
			ctx,
			filepath.Join(c.source.dir, filepath.FromSlash(name)),
			filepath.Join(scratch, leaf),
			entry.mode,
			files.copyLimits[name],
		); err != nil {
			return capturedTree{}, errors.Join(err, os.RemoveAll(scratch))
		}
		pending = append(pending, name)
		paths.WriteString(leaf + "\n")
	}
	// Only private copies may outlive the prompt. A later capture verifies the complete index again.
	shadow := c.shadow
	shadow.dir, shadow.workTree, shadow.index = scratch, scratch, filepath.Join(scratch, "index")
	var tree capturedTree
	write := func(work context.Context) error {
		result, err := shadow.writeIndex(work, entries, names, pending, paths.String())
		if err == nil {
			s.trees.remember(shadow.gitDir, result)
			tree = result
		}
		return errors.Join(err, os.RemoveAll(scratch))
	}
	if done := s.seeds.startTree(shadow.gitDir, write); done != nil {
		select {
		case err := <-done:
			return tree, err
		case <-ctx.Done():
			return capturedTree{}, ctx.Err()
		}
	}
	err = write(ctx)
	return tree, err
}

func (shadow gitRepo) writeIndex(
	ctx context.Context, entries map[string]treeEntry, names, pending []string, paths string,
) (capturedTree, error) {
	if len(pending) > 0 {
		data, err := shadow.input(
			ctx,
			strings.NewReader(paths),
			"hash-object",
			"-w",
			"--no-filters",
			"--stdin-paths",
		)
		if err != nil {
			return capturedTree{}, err
		}
		ids := strings.Fields(string(data))
		if len(ids) != len(pending) {
			return capturedTree{}, errors.New("incomplete checkpoint blob list")
		}
		for i, name := range pending {
			entries[name] = treeEntry{entries[name].mode, ids[i]}
		}
	}
	var index strings.Builder
	for _, name := range names {
		entry := entries[name]
		fmt.Fprintf(&index, "%s %s\t%s\x00", entry.mode, entry.oid, name)
	}
	if _, err := shadow.input(
		ctx,
		strings.NewReader(index.String()),
		"update-index",
		"-z",
		"--index-info",
	); err != nil {
		return capturedTree{}, err
	}
	oid, err := shadow.value(ctx, "write-tree")
	if err != nil {
		return capturedTree{}, err
	}
	return capturedTree{oid: oid, index: sha256.Sum256([]byte(index.String()))}, nil
}

var errUntrackedFileTooLarge = errors.New("untracked file exceeds the checkpoint size limit")

func copyBlob(ctx context.Context, source, target, mode string, limit int64) (err error) {
	if mode == symlink {
		link, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if limit > 0 && int64(len(link)) > limit {
			return errUntrackedFileTooLarge
		}
		return os.WriteFile(target, []byte(link), 0o600)
	}
	file, err := fileutil.OpenRegularFile(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if limit <= 0 {
		_, err = copyContext(ctx, out, file)
		return err
	}
	n, err := copyContext(ctx, out, io.LimitReader(file, limit))
	if err != nil || n < limit {
		return err
	}
	// Probe one extra byte without writing it to the private copy.
	if n, err := io.CopyN(io.Discard, file, 1); n != 0 {
		return errUntrackedFileTooLarge
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func copyContext(ctx context.Context, out io.Writer, source io.Reader) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := io.CopyN(out, source, 1<<20)
		total += n
		if errors.Is(err, io.EOF) {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}
