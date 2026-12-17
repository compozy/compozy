package sessioncheckpoint

import (
	"context"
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
	regular    = "100644"
	executable = "100755"
	symlink    = "120000"
	gitlink    = "160000"
)

type treeEntry struct {
	mode, oid string
}

type inventory struct {
	entries map[string]treeEntry
	dirty   bool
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

func (c checkout) inventory(ctx context.Context, status []byte, opts CaptureOptions) (inventory, []string, []string, error) {
	files := inventory{entries: make(map[string]treeEntry)}
	changed := make(map[string]bool)
	for record := range strings.SplitSeq(string(status), "\x00") {
		if len(record) >= 4 {
			changed[record[3:]] = true
		}
	}
	tracked, err := c.source.run(ctx, "ls-files", "--stage", "-v", "-z", "--", ".")
	if err != nil {
		return files, nil, nil, err
	}
	for record := range strings.SplitSeq(string(tracked), "\x00") {
		if record == "" {
			continue
		}
		meta, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 || !validOID(fields[2]) {
			return files, nil, nil, errors.New("invalid checkpoint index record")
		}
		entry := treeEntry{fields[1], fields[2]}
		if c.tree == "" || fields[0] != "H" || fields[3] != "0" || changed[path.Join(c.scope, name)] {
			entry.oid = ""
			files.dirty = true
		}
		files.entries[name] = entry
	}
	others, err := c.source.run(ctx, "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		return files, nil, nil, err
	}
	for name := range strings.SplitSeq(string(others), "\x00") {
		if name != "" {
			files.entries[strings.TrimSuffix(name, "/")] = treeEntry{}
			files.dirty = true
		}
	}
	root, err := os.OpenRoot(c.source.dir)
	if err != nil {
		return files, nil, nil, err
	}
	skipped, dirs, err := files.inspect(ctx, root, opts.MaxUntrackedFileBytes)
	if err = errors.Join(err, root.Close()); err != nil {
		return files, nil, nil, err
	}
	rules, err := c.ignoreRules(ctx, dirs)
	return files, skipped, rules, err
}

func (files inventory) inspect(ctx context.Context, root *os.Root, limit int64) ([]string, map[string]bool, error) {
	if limit <= 0 {
		limit = defaultUntrackedLimit
	}
	skipped := make(map[string]bool)
	dirs := map[string]bool{".": true}
	for _, name := range slices.Sorted(maps.Keys(files.entries)) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		entry := files.entries[name]
		local, err := localPath(name)
		if err != nil {
			return nil, nil, err
		}
		blocked, err := checkAncestors(root, name, dirs)
		if err != nil {
			return nil, nil, err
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
		if entry.oid != "" {
			continue
		}
		info, err := root.Lstat(local)
		if errors.Is(err, os.ErrNotExist) {
			delete(files.entries, name)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if info.IsDir() || (!info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) || (entry.mode == "" && info.Size() > limit) {
			skipped[name] = true
			delete(files.entries, name)
			continue
		}
		files.entries[name] = treeEntry{mode: gitMode(info)}
	}
	return slices.Sorted(maps.Keys(skipped)), dirs, nil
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

func (c checkout) writeTree(ctx context.Context, entries map[string]treeEntry, scratch string) (string, error) {
	names := slices.Sorted(maps.Keys(entries))
	var pending []string
	var paths strings.Builder
	for _, name := range names {
		entry := entries[name]
		if entry.oid != "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		leaf := strconv.Itoa(len(pending))
		if err := copyBlob(ctx, filepath.Join(c.source.dir, filepath.FromSlash(name)), filepath.Join(scratch, leaf), entry.mode); err != nil {
			return "", err
		}
		pending = append(pending, name)
		paths.WriteString(leaf + "\n")
	}
	// Git hashes only private copies. Attributes and source symlinks cannot redirect those reads.
	shadow := c.shadow
	shadow.dir = scratch
	if len(pending) > 0 {
		data, err := shadow.input(ctx, strings.NewReader(paths.String()), "hash-object", "-w", "--no-filters", "--stdin-paths")
		if err != nil {
			return "", err
		}
		ids := strings.Fields(string(data))
		if len(ids) != len(pending) {
			return "", errors.New("incomplete checkpoint blob list")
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
	if _, err := shadow.input(ctx, strings.NewReader(index.String()), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	return shadow.value(ctx, "write-tree")
}

func copyBlob(ctx context.Context, source, target, mode string) (err error) {
	if mode == symlink {
		link, err := os.Readlink(source)
		if err != nil {
			return err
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
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.CopyN(out, file, 1<<20); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
	}
}
