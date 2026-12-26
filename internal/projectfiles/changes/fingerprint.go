package changes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/projectfiles"
)

func validateTarget(t PatchTarget) error {
	if t.Path == "" {
		return projectfiles.ErrInvalidPath
	}
	for _, p := range []string{t.Path, t.OldPath} {
		if err := projectfiles.ValidatePath(p); err != nil {
			return err
		}
	}
	return nil
}

func (e *GitEngine) fingerprint(
	ctx context.Context,
	root projectfiles.Root,
	from string,
	t PatchTarget,
) (string, error) {
	if err := validateTarget(t); err != nil {
		return "", err
	}
	args := []string{"-M", "--raw", "-z", "--abbrev=40", relativeDiffFlag, from, "--", t.Path}
	if t.OldPath != "" {
		args = append(args, t.OldPath)
	}
	raw, err := e.git(ctx, root, metadataLimit, "diff", args...)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	f, ok := parseRaw(raw)[t.Path]
	if !ok {
		f = FileChange{Status: untrackedStatus}
	}
	status, err := e.git(ctx, root, metadataLimit, "status", "--porcelain=v2", "-z", "--", t.Path)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if bytes.HasPrefix(status, []byte("u ")) {
		f.Status = Conflicted
	}
	return e.fingerprintWithOID(ctx, root, t, f.oldOID, f.Status)
}

func (e *GitEngine) fingerprintWithOID(
	ctx context.Context,
	root projectfiles.Root,
	t PatchTarget,
	oid string,
	status Status,
) (string, error) {
	value, _, err := e.fingerprintDetails(ctx, root, t, oid, status, nil)
	return value, err
}

// fileState is what a fingerprint keeps of one file read.
type fileState struct {
	value     string
	sensitive bool
}

// fingerprintDetails reads each path of t, except the paths that known already has.
func (e *GitEngine) fingerprintDetails(
	ctx context.Context,
	root projectfiles.Root,
	t PatchTarget,
	oid string,
	status Status,
	known map[string]fileState,
) (string, bool, error) {
	sensitive := false
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s", t.Path, t.OldPath, status)
	for _, path := range []string{t.Path, t.OldPath} {
		if path == "" {
			continue
		}
		h.Write([]byte(normalizeOID(oid)))
		sensitive = sensitive || fileutil.Sensitive(path)
		state, ok := known[path]
		if !ok {
			var err error
			_, state, err = e.readFile(ctx, root, path)
			if errors.Is(err, projectfiles.ErrNotFound) {
				h.Write([]byte("missing"))
				continue
			}
			if err != nil {
				return "", false, err
			}
		}
		sensitive = sensitive || state.sensitive
		h.Write([]byte(state.value))
	}
	return fmt.Sprintf("f:%x", h.Sum(nil)), sensitive, nil
}

func normalizeOID(oid string) string {
	oid = strings.TrimSpace(oid)
	if strings.Trim(oid, "0") == "" {
		return ""
	}
	return oid
}

// readFile reads path one time and returns its content together with the state of that same read.
func (e *GitEngine) readFile(
	ctx context.Context, root projectfiles.Root, path string,
) (projectfiles.Content, fileState, error) {
	facts, digest := "", ""
	content, err := e.reader.Read(ctx, root, path, projectfiles.ReadOptions{
		Reveal: true,
		Inspect: func(file *os.File, info os.FileInfo, data []byte) error {
			var err error
			facts, _, err = fileFacts(file, info)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrUnavailable, err)
			}
			if info.Size() <= PatchLimit {
				digest = fmt.Sprintf("%x", sha256.Sum256(data[:min(len(data), PatchLimit+1)]))
			}
			return nil
		},
	})
	if err != nil {
		return projectfiles.Content{}, fileState{}, err
	}
	value := fmt.Sprintf("%s:%s:%s", facts, digest, content.Revision)
	return content, fileState{value: value, sensitive: content.Sensitive}, nil
}

// fileFacts describes the state of an open file without its content. It also returns the change time,
// or the zero time on a platform that has none.
func fileFacts(file *os.File, info os.FileInfo) (string, time.Time, error) {
	identity, changed, err := statIdentity(file, info)
	if err != nil {
		return "", time.Time{}, err
	}
	return fmt.Sprintf("%d:%d:%d:%s", info.Size(), info.ModTime().UnixNano(), info.Mode(), identity), changed, nil
}
