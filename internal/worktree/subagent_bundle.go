package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const subagentRefPrefix = "refs/compozy/subagents/"

type SubagentBundleOptions struct {
	OwnerID        string
	Head           string
	KnownCommits   []string
	BundlePath     string
	MaxBundleBytes int64 // Zero disables the size limit.
}

type ErrCodeTooLarge struct {
	Size, Limit int64
}

var _ error = (*ErrCodeTooLarge)(nil)

func (e *ErrCodeTooLarge) Error() string {
	return fmt.Sprintf("code_too_large: the bundle needs %d bytes. The limit is %d bytes.", e.Size, e.Limit)
}

func codeBundleError(err error) error {
	if large, ok := errors.AsType[*ErrMoveBundleTooLarge](err); ok {
		return &ErrCodeTooLarge{Size: large.Size, Limit: large.Limit}
	}
	return err
}

// The caller retains the published file and sends the same bytes on each retry.
func (s *Service) CaptureSubagentBundle(
	ctx context.Context, path string, opts SubagentBundleOptions,
) (GitBundle, error) {
	git, err := s.moveGit(path)
	if err != nil {
		return GitBundle{}, err
	}
	if err := git.requireCommit(ctx, opts.Head); err != nil {
		return GitBundle{}, err
	}
	// Use the journal's pin as the named tip. A crash cannot leave an extra ref.
	prefix, err := git.privateRef(ctx, delegationRefPrefix, opts.OwnerID)
	if err != nil {
		return GitBundle{}, err
	}
	ref := prefix + "/" + opts.Head
	bundle, header, err := git.writeGitBundle(
		ctx, []string{ref}, opts.Head, opts.KnownCommits, opts.BundlePath, opts.MaxBundleBytes,
	)
	if err != nil {
		return GitBundle{}, codeBundleError(err)
	}
	if header.refs[ref] != opts.Head {
		return GitBundle{}, errors.Join(ErrMoveCaptureUnstable, os.Remove(bundle.Path))
	}
	return bundle, nil
}

func (g moveGit) requireCommit(ctx context.Context, head string) error {
	objects, err := g.objectInfo(ctx, []string{head})
	if err != nil {
		return err
	}
	if objects[head].kind != gitCommit {
		return ErrRefInvalid
	}
	return nil
}

func (g moveGit) importSubagentBundle(ctx context.Context, bundle GitBundle, expected string, limit int64) error {
	if !filepath.IsAbs(bundle.Path) || !moveOID(expected) {
		return ErrRefInvalid
	}
	header, err := verifyGitBundleFile(bundle, limit)
	if err != nil {
		return codeBundleError(err)
	}
	if header.refCount != 1 {
		return errors.New("worktree: the bundle must have one head")
	}
	for _, head := range header.refs {
		if head != expected {
			return errors.New("worktree: the bundle head differs from the expected commit")
		}
	}
	if err := g.verifyBundleHistory(ctx, bundle.Path, header); err != nil {
		return err
	}
	if err := g.unbundle(ctx, bundle.Path); err != nil {
		return err
	}
	return g.requireCommit(ctx, expected)
}

func (g moveGit) privateRef(ctx context.Context, prefix, id string) (string, error) {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return "", ErrRefInvalid
	}
	ref := prefix + id
	if err := g.command(ctx, "check-ref-format", ref); err != nil {
		return "", errors.Join(ErrRefInvalid, err)
	}
	return ref, nil
}

// ImportSubagentReturn publishes only the signed commit and accepts a replay of that commit.
func (s *Service) ImportSubagentReturn(
	ctx context.Context, path, id, expected string, bundle GitBundle, limit int64,
) (string, error) {
	git, err := s.moveGit(path)
	if err != nil {
		return "", err
	}
	ref, err := git.privateRef(ctx, subagentRefPrefix, id)
	if err != nil {
		return "", err
	}
	if err := git.importSubagentBundle(ctx, bundle, expected, limit); err != nil {
		return "", err
	}
	if err := git.command(ctx, "update-ref", "--no-deref", ref, expected, ""); err != nil {
		if retry := git.command(ctx, "update-ref", "--no-deref", ref, expected, expected); retry != nil {
			return "", errors.Join(err, retry)
		}
	}
	return ref, nil
}
