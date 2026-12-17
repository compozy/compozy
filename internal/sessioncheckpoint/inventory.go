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

// Git status compares normalized data. Check the original bytes when attributes can change a blob.
func (c checkout) convertedPaths(ctx context.Context, tracked map[string]treeEntry) (map[string]bool, error) {
	converted := make(map[string]bool)
	if len(tracked) == 0 {
		return converted, nil
	}
	auto, err := c.source.value(ctx, "config", "--get", "--default=false", "core.autocrlf")
	if err != nil {
		return nil, err
	}
	var names strings.Builder
	for name, entry := range tracked {
		if entry.oid == "" || entry.mode == gitlink {
			continue
		}
		if !strings.EqualFold(auto, "false") {
			converted[name] = true
			continue
		}
		names.WriteString(name)
		names.WriteByte(0)
	}
	if names.Len() == 0 {
		return converted, nil
	}
	out, err := c.source.input(ctx, strings.NewReader(names.String()), "check-attr", "-z", "--stdin",
		"text", "eol", "crlf", "ident", "filter", "working-tree-encoding")
	if err != nil {
		return nil, err
	}
	for data := string(out); data != ""; {
		name, rest, _ := strings.Cut(data, "\x00")
		_, rest, _ = strings.Cut(rest, "\x00")
		value, tail, ok := strings.Cut(rest, "\x00")
		if !ok {
			return nil, errors.New("incomplete checkpoint attributes")
		}
		if value != "unset" && value != "unspecified" {
			converted[name] = true
		}
		data = tail
	}
	return converted, nil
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
	status []byte,
	opts CaptureOptions,
) (inventory, []string, []string, error) {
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
	converted, err := c.convertedPaths(ctx, files.entries)
	if err != nil {
		return files, nil, nil, err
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
	fileMode, err := c.source.value(ctx, "config", "--bool", "--get", "--default=true", "core.fileMode")
	if err != nil {
		return files, nil, nil, err
	}
	root, err := os.OpenRoot(c.source.dir)
	if err != nil {
		return files, nil, nil, err
	}
	skipped, dirs, err := files.inspect(ctx, root, opts.MaxUntrackedFileBytes, converted, fileMode == "false")
	if err = errors.Join(err, root.Close()); err != nil {
		return files, nil, nil, err
	}
	rules, err := c.ignoreRules(ctx, dirs)
	return files, skipped, rules, err
}

func (files *inventory) inspect(
	ctx context.Context,
	root *os.Root,
	limit int64,
	converted map[string]bool,
	checkMode bool,
) ([]string, map[string]bool, error) {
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
		if entry.oid != "" && !converted[name] && !checkMode {
			continue
		}
		if entry.oid != "" && converted[name] {
			raw, err := workingEntry(ctx, root, local, len(entry.oid))
			if err != nil {
				return nil, nil, err
			}
			if raw == entry {
				continue
			}
			files.dirty = true
		}
		info, err := root.Lstat(local)
		if errors.Is(err, os.ErrNotExist) {
			files.dirty = true
			delete(files.entries, name)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if info.IsDir() || (!info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) ||
			(entry.mode == "" && info.Size() > limit) {
			skipped[name] = true
			delete(files.entries, name)
			continue
		}
		mode := gitMode(info)
		if entry.oid != "" && !converted[name] && mode == entry.mode {
			continue
		}
		files.dirty = true
		files.entries[name] = treeEntry{mode: mode}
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
		if err := copyBlob(
			ctx,
			filepath.Join(c.source.dir, filepath.FromSlash(name)),
			filepath.Join(scratch, leaf),
			entry.mode,
		); err != nil {
			return "", err
		}
		pending = append(pending, name)
		paths.WriteString(leaf + "\n")
	}
	// Git hashes only private copies. Attributes and source symlinks cannot redirect those reads.
	shadow := c.shadow
	shadow.dir = scratch
	if len(pending) > 0 {
		data, err := shadow.input(
			ctx,
			strings.NewReader(paths.String()),
			"hash-object",
			"-w",
			"--no-filters",
			"--stdin-paths",
		)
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
	if _, err := shadow.input(
		ctx,
		strings.NewReader(index.String()),
		"update-index",
		"-z",
		"--index-info",
	); err != nil {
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
	_, err = copyContext(ctx, out, file)
	return err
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
