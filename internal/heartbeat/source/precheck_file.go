package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
)

type filePosition struct {
	// Existing positions omit Pending and already represent a committed file.
	Pending  string `json:"pending,omitempty"`
	Digest   string `json:"digest"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

type fileSnapshot map[string]filePosition

func validPattern(pattern string) bool {
	if !filepath.IsLocal(pattern) || strings.ContainsAny(pattern, "\\\x00") || pattern == "." {
		return false
	}
	for part := range strings.SplitSeq(pattern, "/") {
		if part == ".." || part == "" {
			return false
		}
		if _, err := path.Match(part, ""); err != nil {
			return false
		}
	}
	return true
}

func readFiles(ctx context.Context, req Request, pattern string) (Result, error) {
	if req.Workspace.ID == "" || req.Workspace.RootDir == "" {
		return Result{}, projectRequired()
	}
	var last fileSnapshot
	if err := readState(req.State, &last); err != nil {
		return Result{}, err
	}
	if pending := last.pendingChanges(); len(pending) > 0 {
		return last.page(pending, req.Limits.MaxItems)
	}
	base, err := filepath.EvalSymlinks(req.Workspace.RootDir)
	if err != nil {
		return Result{}, fileReadError()
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return Result{}, fileReadError()
	}
	next := fileSnapshot{}
	err = next.collect(ctx, root, ".", path.Clean(pattern), req.Limits)
	if err := errors.Join(err, root.Close()); err != nil {
		return Result{}, err
	}
	changes := map[string]string{}
	for name, now := range next {
		if old, ok := last[name]; !ok {
			changes[name] = "created"
		} else if old.Digest != now.Digest {
			changes[name] = "modified"
		}
	}
	for name := range last {
		if _, ok := next[name]; !ok {
			changes[name] = "deleted"
		}
	}
	return next.page(changes, req.Limits.MaxItems)
}

func (s fileSnapshot) pendingChanges() map[string]string {
	pending := map[string]string{}
	for name, pos := range s {
		if pos.Pending != "" {
			pending[name] = pos.Pending
		}
	}
	return pending
}

// FileBaseline commits every initial path when the owner skips the first batch.
func FileBaseline(state jsontext.Value) (jsontext.Value, error) {
	var snapshot fileSnapshot
	if err := readState(state, &snapshot); err != nil {
		return nil, err
	}
	for name, pos := range snapshot {
		pos.Pending = ""
		snapshot[name] = pos
	}
	return json.Marshal(snapshot, json.Deterministic(true))
}

func (next fileSnapshot) page(changes map[string]string, limit int) (Result, error) {
	result := Result{Items: []Item{}}
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		change := changes[name]
		pos := next[name]
		if len(result.Items) == limit {
			// Keep the observed change even if the file changes again before the next poll.
			result.More = true
			pos.Pending = change
			next[name] = pos
			continue
		}
		if change == "deleted" {
			delete(next, name)
		} else {
			pos.Pending = ""
			next[name] = pos
		}
		attrs, err := json.Marshal(map[string]string{"path": name, "change": change}, json.Deterministic(true))
		if err != nil {
			return Result{}, err
		}
		result.Items = append(result.Items, Item{
			Key: precheckDigest([]byte(name)), Title: boundUTF8(name, 200), Summary: change, Attributes: attrs,
		})
	}
	state, err := json.Marshal(next, json.Deterministic(true))
	if err != nil {
		return Result{}, err
	}
	result.State = state
	return result, nil
}

// Read directory entries in batches. Glob would suppress I/O errors and report false deletions.
func (s fileSnapshot) collect(ctx context.Context, root *os.Root, dir, pattern string, limits Limits) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	part, rest, _ := strings.Cut(pattern, "/")
	if !strings.ContainsAny(part, "*?[") {
		name := path.Join(dir, part)
		parent, err := resolvedProjectPath(root, dir)
		if err != nil {
			return err
		}
		if _, err := root.Lstat(filepath.Join(parent, part)); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return fileReadError()
		}
		return s.visit(ctx, root, name, rest, limits)
	}
	relative, err := resolvedProjectPath(root, dir)
	if err != nil {
		return err
	}
	handle, err := root.Open(relative)
	if err != nil {
		return fileReadError()
	}
	readErr := s.match(ctx, root, handle, dir, part, rest, limits)
	return errors.Join(readErr, handle.Close())
}

func (s fileSnapshot) match(
	ctx context.Context,
	root *os.Root,
	handle *os.File,
	dir, part, rest string,
	limits Limits,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := handle.ReadDir(64)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fileReadError()
		}
		for _, entry := range entries {
			ok, err := path.Match(part, entry.Name())
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if err := s.visit(ctx, root, path.Join(dir, entry.Name()), rest, limits); err != nil {
				return err
			}
		}
	}
}

func (s fileSnapshot) visit(ctx context.Context, root *os.Root, name, rest string, limits Limits) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !utf8.ValidString(name) {
		return fileReadError()
	}
	relative, err := resolvedProjectPath(root, name)
	if errors.Is(err, os.ErrNotExist) {
		if link, statErr := root.Lstat(filepath.FromSlash(name)); statErr == nil && link.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		return fileReadError()
	}
	if err != nil {
		return err
	}
	info, err := root.Stat(relative)
	if err != nil {
		return fileReadError()
	}
	if rest != "" {
		if !info.IsDir() {
			return nil
		}
		return s.collect(ctx, root, name, rest, limits)
	}
	if info.IsDir() {
		return nil
	}
	if !info.Mode().IsRegular() {
		return fileReadError()
	}
	// Each position includes at least its digest. ValidateResult checks the full encoded state.
	if len(s) >= limits.MaxStateBytes/hex.EncodedLen(sha256.Size) {
		return stateLimit()
	}
	return s.record(ctx, root, relative, name, info, limits.MaxOutputBytes)
}

func resolvedProjectPath(root *os.Root, name string) (string, error) {
	resolved, err := filepath.EvalSymlinks(filepath.Join(root.Name(), filepath.FromSlash(name)))
	if errors.Is(err, os.ErrNotExist) {
		return "", os.ErrNotExist
	}
	if err != nil {
		return "", fileReadError()
	}
	relative, err := filepath.Rel(root.Name(), resolved)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fileReadError()
	}
	return relative, nil
}

func (s fileSnapshot) record(
	ctx context.Context,
	root *os.Root,
	relative, name string,
	info os.FileInfo,
	limit int,
) error {
	file, err := fileutil.OpenRegularFileAt(ctx, root, relative)
	if err != nil {
		return fileReadError()
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, int64(limit)+1))
	after, statErr := file.Stat()
	closeErr := file.Close()
	if n > int64(limit) {
		return outputLimit()
	}
	if errors.Join(err, statErr, closeErr) != nil || !os.SameFile(info, after) || n != info.Size() ||
		n != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return fileReadError()
	}
	s[name] = filePosition{Digest: hex.EncodeToString(hash.Sum(nil)), Size: n, Modified: info.ModTime().UnixNano()}
	return nil
}

func fileReadError() error {
	return Failure("source_file_invalid", "cannot read a regular file inside the project")
}
