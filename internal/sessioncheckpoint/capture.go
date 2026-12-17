package sessioncheckpoint

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	notGit                = "not_git_repo"
	broadDirectory        = "broad_directory"
	defaultCaptureTimeout = 5 * time.Second
	defaultUntrackedLimit = 2 << 20
)

func (s *Store) CaptureBaseline(ctx context.Context, cwd, refName string, opts CaptureOptions) (CaptureResult, error) {
	return s.capture(ctx, cwd, refName, opts)
}

func (s *Store) CaptureAfter(
	ctx context.Context,
	checkoutRoot, refName string,
	opts CaptureOptions,
) (CaptureResult, error) {
	return s.capture(ctx, checkoutRoot, refName, opts)
}

func captureContext(ctx context.Context, opts CaptureOptions) (context.Context, context.CancelFunc) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultCaptureTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

func (s *Store) capture(ctx context.Context, cwd, ref string, opts CaptureOptions) (CaptureResult, error) {
	ctx, cancel := captureContext(ctx, opts)
	defer cancel()
	if cwd == "" || cwd == "@user" {
		return CaptureResult{UnavailableReason: broadDirectory}, nil
	}
	root, err := fileutil.CanonicalExistingDirectoryExact(cwd)
	if err != nil {
		return CaptureResult{}, err
	}
	broad, err := s.broad(root)
	if err != nil {
		return CaptureResult{}, err
	}
	if broad {
		return CaptureResult{CheckoutRoot: root, UnavailableReason: broadDirectory}, nil
	}
	release, err := s.AcquireCheckoutLock(ctx, root)
	if err != nil {
		return CaptureResult{}, err
	}
	defer release()
	result, err := s.snapshot(ctx, root, opts)
	if err != nil || result.UnavailableReason != "" {
		return result, err
	}
	if err := s.PinTree(ctx, root, ref, result.TreeOID); err != nil {
		return CaptureResult{}, err
	}
	result.RefName = ref
	return result, nil
}

func (s *Store) broad(root string) (bool, error) {
	if filepath.Dir(root) == root {
		return true, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	home, err = fileutil.CanonicalPathWithExistingPrefix(home)
	if err != nil || root == home {
		return true, err
	}
	for _, dir := range []string{filepath.Dir(s.dir), s.dir, os.Getenv("COMPOZY_HOME")} {
		if dir == "" {
			continue
		}
		resolved, err := fileutil.CanonicalPathWithExistingPrefix(dir)
		if err != nil {
			return false, err
		}
		contains, err := fileutil.PathWithinRoot(root, resolved)
		if err != nil || contains {
			return contains, err
		}
	}
	return false, nil
}

func (g gitRepo) value(ctx context.Context, args ...string) (string, error) {
	data, err := g.run(ctx, args...)
	return strings.TrimSuffix(string(data), "\n"), err
}

type checkout struct {
	source                 gitRepo
	shadow                 gitRepo
	top, scope, head, tree string
	excludesConfigured     bool
}

func (s *Store) snapshot(ctx context.Context, root string, opts CaptureOptions) (result CaptureResult, err error) {
	c := checkout{source: gitRepo{dir: root}, shadow: s.shadow(root)}
	result.CheckoutRoot = root
	top, err := c.source.value(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		if ctx.Err() == nil && (errors.Is(err, exec.ErrNotFound) || errors.Is(err, errNotRepository)) {
			result.UnavailableReason = notGit
			return result, nil
		}
		return result, err
	}
	if err := c.discover(ctx, top); err != nil {
		return result, err
	}
	result.HeadSHA = c.head
	c.source.excludes, c.excludesConfigured, err = c.source.effectiveExcludes(ctx)
	if err != nil {
		return result, err
	}
	status, err := (gitRepo{dir: c.top, excludes: c.source.excludes}).status(ctx, c.scope)
	if err != nil {
		return result, err
	}
	if err := c.initialize(ctx); err != nil {
		return result, err
	}
	scratch, err := os.MkdirTemp(c.shadow.dir, "capture-")
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	c.shadow.index = filepath.Join(scratch, "index")
	c.shadow.workTree = scratch
	if err := c.seed(ctx, scratch); err != nil {
		return result, err
	}
	files, skipped, rules, err := c.inventory(ctx, status, opts)
	if err != nil {
		return result, err
	}
	result.SkippedPaths = skipped
	result.BaselineIgnoreRules = rules
	if len(status) == 0 && c.tree != "" && len(skipped) == 0 && !files.dirty {
		result.TreeOID = c.tree
	} else {
		result.TreeOID, err = c.writeTree(ctx, files, scratch)
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func (c *checkout) discover(ctx context.Context, top string) error {
	var err error
	c.top, err = fileutil.CanonicalExistingDirectoryExact(top)
	if err != nil {
		return err
	}
	scope, err := filepath.Rel(c.top, c.source.dir)
	if err != nil || !filepath.IsLocal(scope) {
		return errors.New("checkpoint scope is outside the Git worktree")
	}
	c.scope = filepath.ToSlash(scope)
	c.head, err = c.source.value(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil && !exited(err, 1) {
		return err
	}
	if c.head != "" {
		subdir := c.scope
		if c.scope == "." {
			subdir = ""
		}
		c.tree, err = c.source.value(ctx, "rev-parse", "--verify", "--quiet", c.head+":"+subdir)
		if err != nil && !exited(err, 1) {
			return err
		}
	}
	return nil
}

func (c checkout) initialize(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(c.shadow.dir, "HEAD")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	format, err := c.source.value(ctx, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	_, err = (gitRepo{dir: c.shadow.dir}).run(
		ctx,
		"init",
		"--bare",
		"--quiet",
		"--template=",
		"--object-format="+format,
		".",
	)
	return err
}

// Import a tree without commit history or a permanent dependency on source objects.
func (c *checkout) seed(ctx context.Context, scratch string) (err error) {
	if c.tree == "" {
		return nil
	}
	if _, err := c.shadow.run(ctx, "cat-file", "-e", c.tree+"^{tree}"); err == nil {
		return nil
	}
	kind, err := c.source.value(ctx, "cat-file", "-t", c.tree)
	if err != nil {
		return err
	}
	if kind != "tree" {
		c.tree = ""
		return nil
	}
	pack, err := os.CreateTemp(scratch, "seed-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pack.Close()) }()
	if err := c.source.stream(
		ctx,
		strings.NewReader(c.tree+"\n"),
		pack,
		"pack-objects",
		"--stdout",
		"--revs",
		"--quiet",
	); err != nil {
		return err
	}
	if _, err := pack.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err = c.shadow.input(ctx, pack, "index-pack", "--stdin", "--fix-thin")
	return err
}
