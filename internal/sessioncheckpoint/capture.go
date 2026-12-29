package sessioncheckpoint

import (
	"context"
	"errors"
	"fmt"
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
	start := time.Now()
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
		return CaptureResult{Stats: CaptureStats{Lock: time.Since(start)}}, err
	}
	defer release()
	// A queue for one checkout must not consume all slots for other checkouts.
	wait, err := s.acquireCaptureSlot(ctx)
	if err != nil {
		return CaptureResult{Stats: CaptureStats{
			Lock: time.Since(start), Queue: wait, QueueExpired: true,
		}}, fmt.Errorf("wait for checkpoint capture admission: %w", err)
	}
	defer s.captureSlots.Release(1)
	lock := time.Since(start)
	result, err := s.snapshot(ctx, root, opts)
	result.Stats.Lock, result.Stats.Queue = lock, wait
	if err != nil || result.UnavailableReason != "" {
		return result, err
	}
	start = time.Now()
	if err = ValidateRef(ctx, ref); err == nil {
		err = s.shadow(root).pinCapture(ctx, ref, &result)
	}
	result.Stats.Pin = time.Since(start)
	if err != nil {
		return CaptureResult{Stats: result.Stats}, err
	}
	result.RefName = ref
	return result, nil
}

// Return a zero wait for uncontended captures. The session uses this distinction
// to decide whether a timeout measures checkout speed.
func (s *Store) acquireCaptureSlot(ctx context.Context) (time.Duration, error) {
	if ctx.Err() == nil && s.captureSlots.TryAcquire(1) {
		return 0, nil
	}
	start := time.Now()
	err := s.captureSlots.Acquire(ctx, 1)
	return time.Since(start), err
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

var (
	errHeadMoved  = errors.New("the Git HEAD moved during the checkpoint capture")
	errIndexMoved = errors.New("the Git index changed during the checkpoint capture")
)

// head returns no commit for an unborn branch.
func (g gitRepo) head(ctx context.Context) (string, error) {
	head, err := g.value(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if exited(err, 1) {
		return head, nil
	}
	return head, err
}

type checkout struct {
	source                 gitRepo
	shadow                 gitRepo
	top, scope, head, tree string
	excludesConfigured     bool
}

func (s *Store) snapshot(ctx context.Context, root string, opts CaptureOptions) (result CaptureResult, err error) {
	start := time.Now()
	stage := &result.Stats.Discovery
	defer func() { *stage = time.Since(start) }()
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
	if err := c.initialize(ctx); err != nil {
		return result, err
	}
	// The baseline must keep the excludes. Find an unsafe file before the costly import and status.
	if err := c.globalExcludes(new([]string)); err != nil {
		return result, err
	}
	*stage = time.Since(start)
	stage, start = &result.Stats.Seed, time.Now()
	err = s.seed(ctx, &c)
	if err != nil {
		return result, err
	}
	*stage = time.Since(start)
	stage, start = &result.Stats.Inventory, time.Now()
	files, skipped, rules, err := c.snapshotInventory(ctx, opts)
	if err != nil {
		return result, err
	}
	*stage = time.Since(start)
	stage, start = &result.Stats.Tree, time.Now()
	result.SkippedPaths = skipped
	result.omittedLFS = files.omittedLFS
	result.Stats.SkippedCount = len(skipped)
	result.BaselineIgnoreRules = rules
	if c.tree != "" && len(skipped) == 0 && !files.dirty {
		result.TreeOID = c.tree
	} else if oid := s.trees.reuse(ctx, &c, files); oid != "" {
		result.TreeOID = oid
		result.Stats.Reused = true
	} else {
		tree, err := s.writeTree(ctx, c, files)
		if err != nil {
			return result, err
		}
		result.TreeOID = tree.oid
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
	if c.head, err = c.source.head(ctx); err != nil {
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
		objects, err := os.Stat(filepath.Join(c.shadow.dir, "objects"))
		if err == nil && objects.IsDir() {
			return nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect checkpoint shadow objects: %w", err)
		}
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
