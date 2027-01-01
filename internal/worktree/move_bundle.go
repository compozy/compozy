package worktree

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

func (g moveGit) buildMoveBundle(
	ctx context.Context, refs [3]string, c MoveCapture, known []string,
) (_ MoveCapture, err error) {
	bundle, header, err := g.writeGitBundle(ctx, refs[:], c.Head, known, c.BundlePath, c.MaxBundleBytes)
	if err != nil {
		return MoveCapture{}, err
	}
	c.BundleBytes, c.BundleSHA256 = bundle.Size, bundle.SHA256
	c.Prerequisites = header.prerequisites
	c.SelfContained = len(c.Prerequisites) == 0
	return c, nil
}

type GitBundle struct {
	Path   string
	Size   int64
	SHA256 string
}

func (g moveGit) writeGitBundle(
	ctx context.Context, refs []string, head string, known []string, bundlePath string, limit int64,
) (_ GitBundle, _ moveBundleHeader, err error) {
	if !filepath.IsAbs(bundlePath) {
		return GitBundle{}, moveBundleHeader{}, errors.New("worktree: move bundle path must be absolute")
	}
	if err := g.checkMoveHistory(ctx, head, known); err != nil {
		return GitBundle{}, moveBundleHeader{}, fmt.Errorf("verify move bundle history: %w", err)
	}
	parent := filepath.Dir(bundlePath)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	temporary, err := os.MkdirTemp(parent, ".bundle-")
	if err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(temporary)) }()
	path := filepath.Join(temporary, "bundle")
	args := append([]string{"bundle", "create", path}, refs...)
	objects, err := g.objectInfo(ctx, known)
	if err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	exclude := slices.Clone(known)
	slices.Sort(exclude)
	for _, oid := range slices.Compact(exclude) {
		if objects[oid].kind != gitCommit {
			return GitBundle{}, moveBundleHeader{}, errors.New(
				"worktree: negotiated prerequisite is not a known commit on the source",
			)
		}
		args = append(args, "^"+oid)
	}
	if err := g.command(ctx, args...); err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	size, digest, err := moveBundleDigest(path, limit)
	if err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	header, err := readMoveBundleHeader(path)
	if err != nil {
		return GitBundle{}, moveBundleHeader{}, err
	}
	if err := os.Link(path, bundlePath); err != nil {
		return GitBundle{}, moveBundleHeader{}, fmt.Errorf("worktree: publish move bundle: %w", err)
	}
	if err := os.RemoveAll(temporary); err != nil {
		return GitBundle{}, moveBundleHeader{}, errors.Join(err, os.Remove(bundlePath))
	}
	return GitBundle{Path: bundlePath, Size: size, SHA256: digest}, header, nil
}

func moveBundleDigest(path string, limit int64) (_ int64, _ string, err error) {
	file, err := openMoveBundle(path)
	if err != nil {
		return 0, "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return 0, "", err
	}
	if err := checkMoveBundleSize(info.Size(), limit, false); err != nil {
		return 0, "", err
	}
	digest := sha256.New()
	n, err := io.Copy(digest, file)
	if err != nil {
		return 0, "", err
	}
	if err := checkMoveBundleSize(n, limit, false); err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(digest.Sum(nil)), nil
}

type moveBundleHeader struct {
	prerequisites []string
	refs          map[string]string
	refCount      int
}

func readMoveBundleHeader(path string) (_ moveBundleHeader, err error) {
	file, err := openMoveBundle(path)
	if err != nil {
		return moveBundleHeader{}, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	reader := bufio.NewScanner(file)
	if !reader.Scan() || (reader.Text() != "# v2 git bundle" && reader.Text() != "# v3 git bundle") {
		return moveBundleHeader{}, errors.New("worktree: invalid Git bundle header")
	}
	header := moveBundleHeader{refs: make(map[string]string)}
	for reader.Scan() {
		line := reader.Text()
		if line == "" {
			slices.Sort(header.prerequisites)
			return header, nil
		}
		if strings.HasPrefix(line, "@") {
			continue
		}
		record, prerequisite := strings.CutPrefix(line, "-")
		oid, name, hasName := strings.Cut(record, " ")
		if !hasName || !moveOID(oid) {
			return moveBundleHeader{}, errors.New("worktree: invalid Git bundle reference")
		}
		if prerequisite {
			header.prerequisites = append(header.prerequisites, oid)
		} else {
			header.refs[name] = oid
			header.refCount++
		}
	}
	return moveBundleHeader{}, errors.Join(errors.New("worktree: incomplete Git bundle header"), reader.Err())
}

func (g moveGit) verifyMoveBundle(ctx context.Context, c MoveCapture) error {
	if !filepath.IsAbs(c.BundlePath) || !moveOID(c.Head) || !moveOID(c.IndexCommit) || !moveOID(c.WorktreeCommit) {
		return errors.New("worktree: invalid move bundle input")
	}
	header, err := verifyGitBundleFile(
		GitBundle{Path: c.BundlePath, Size: c.BundleBytes, SHA256: c.BundleSHA256}, c.MaxBundleBytes,
	)
	if err != nil {
		return err
	}
	refs, err := g.moveRefs(ctx, c.MoveID)
	if err != nil {
		return err
	}
	if header.refs[refs[1]] != c.IndexCommit || header.refs[refs[2]] != c.WorktreeCommit {
		return errors.New("worktree: Git bundle references do not match the move snapshot")
	}
	if head, advertised := header.refs[refs[0]]; advertised && head != c.Head {
		return errors.New("worktree: Git bundle head does not match the move snapshot")
	}
	return g.verifyBundleHistory(ctx, c.BundlePath, header)
}

func verifyGitBundleFile(bundle GitBundle, limit int64) (moveBundleHeader, error) {
	bytes, digest, err := moveBundleDigest(bundle.Path, limit)
	if err != nil {
		return moveBundleHeader{}, err
	}
	if bytes != bundle.Size || digest != bundle.SHA256 {
		return moveBundleHeader{}, errors.New("worktree: move bundle size or digest mismatch")
	}
	return readMoveBundleHeader(bundle.Path)
}

func (g moveGit) verifyBundleHistory(ctx context.Context, path string, header moveBundleHeader) error {
	if verifyErr := g.command(ctx, "bundle", "verify", path); verifyErr != nil {
		known, err := g.objectInfo(ctx, header.prerequisites)
		if err != nil {
			return errors.Join(verifyErr, err)
		}
		for _, oid := range header.prerequisites {
			if known[oid].kind != gitCommit {
				return ErrMoveBundlePrerequisiteMissing
			}
		}
		return verifyErr
	}
	return nil
}

func openMoveBundle(path string) (*os.File, error) {
	dir, err := fileutil.CanonicalExistingDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	return fileutil.OpenRegularFile(filepath.Join(dir, filepath.Base(path)))
}
