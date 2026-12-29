// Package sessioncheckpoint stores working trees in a private Git repository for each canonical checkout scope.
package sessioncheckpoint

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/worktree"
	"golang.org/x/sync/semaphore"
)

type CaptureOptions struct {
	Timeout               time.Duration
	MaxUntrackedFileBytes int64
	protected             map[string]bool
	cleanLFSBudget        int64
}

// CaptureStats separates Git and filesystem costs without retaining paths or content.
type CaptureStats struct {
	Lock, Discovery, Seed, Inventory, Tree, Pin time.Duration
	// Queue measures time waiting for a capture slot. Lock includes this wait.
	Queue        time.Duration
	QueueExpired bool
	Reused       bool
	SkippedCount int
}

type CaptureResult struct {
	Stats               CaptureStats
	CheckoutRoot        string
	HeadSHA             string
	TreeOID             string
	RefName             string
	SkippedPaths        []string
	SkippedPathsJSON    string
	omittedLFS          map[string]bool
	BaselineIgnoreRules []string
	UnavailableReason   string
}

type FileChangeAction string

const (
	FileActionModified FileChangeAction = "modified"
	FileActionCreated  FileChangeAction = "created"
	FileActionDeleted  FileChangeAction = "deleted"
)

type FileChange struct {
	Path        string           `json:"path"`
	Action      FileChangeAction `json:"action"`
	Mode        string           `json:"mode,omitempty"`
	Insertions  int              `json:"insertions,omitempty"`
	Deletions   int              `json:"deletions,omitempty"`
	currentTree string
	targetOID   string
}

type DiffStats struct {
	FilesChanged int
	Insertions   int
	Deletions    int
	Files        []FileChange
}

type RestorePlan struct {
	CheckoutRoot    string
	CurrentHeadSHA  string
	CurrentTreeOID  string
	BaselineTreeOID string
	Digest          string
	SkippedPaths    []string
	SkippedConflict string
	Diff            DiffStats
}

type Store struct {
	dir          string
	locks        *worktree.RepositoryLocks
	captureSlots *semaphore.Weighted
	seeds        *seeder
	trees        capturedTrees
}

// Each capture can run two Git index threads. Checkouts use a separate limit.
const defaultCaptureConcurrency = 4

// StoreOption configures a checkpoint store before its first capture.
type StoreOption func(*Store)

// WithCaptureConcurrency limits parallel snapshots across checkouts.
// Nonpositive values leave the current limit unchanged.
func WithCaptureConcurrency(limit int) StoreOption {
	return func(s *Store) {
		if limit > 0 {
			s.captureSlots = semaphore.NewWeighted(int64(limit))
		}
	}
}

func NewStore(dir string, opts ...StoreOption) *Store {
	s := &Store{
		dir: dir, locks: worktree.NewRepositoryLocks(math.MaxInt), seeds: newSeeder(),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.captureSlots == nil {
		s.captureSlots = semaphore.NewWeighted(defaultCaptureConcurrency)
	}
	return s
}

func checksum(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func BaselineRef(sid, mid string) string {
	return messageRef(sid, mid) + baselineRefSuffix
}

func AfterRef(sid, mid string) string {
	return messageRef(sid, mid) + "/after"
}

func messageRef(sid, mid string) string {
	return sessionRefNamespace + checksum(sid)[:16] + "/msg-" + checksum(mid)[:16]
}

func RecoveryRef(sid, key string) string {
	return "refs/compozy/recovery/" + checksum(sid)[:16] + "/req-" + checksum(key)[:16]
}

var checkpointRef = regexp.MustCompile(`^refs/compozy/sessions/[0-9a-f]{16}/msg-[0-9a-f]{16}/(baseline|after)$`)

func ValidateRef(ctx context.Context, ref string) error {
	if checkpointRef.MatchString(ref) {
		return ctx.Err()
	}
	if !strings.HasPrefix(ref, "refs/compozy/") {
		return errors.New("checkpoint ref must start with refs/compozy/")
	}
	_, err := (gitRepo{}).run(ctx, "check-ref-format", ref)
	return err
}

func validOID(oid string) bool {
	if len(oid) != 40 && len(oid) != 64 {
		return false
	}
	_, err := hex.DecodeString(oid)
	return err == nil
}

func (s *Store) shadow(root string) gitRepo {
	dir := filepath.Join(s.dir, checksum(root)+".git")
	return gitRepo{dir: dir, gitDir: dir}
}

func (s *Store) AcquireCheckoutLock(ctx context.Context, checkoutRoot string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := fileutil.CanonicalExistingDirectoryExact(checkoutRoot)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(s.dir) {
		return nil, errors.New("checkpoint directory requires an absolute path")
	}
	dir := s.shadow(root).dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("invalid shadow directory")
	}
	return s.locks.Acquire(ctx, dir)
}

func (s *Store) PinTree(ctx context.Context, checkoutRoot, refName, treeOID string) error {
	if err := ValidateRef(ctx, refName); err != nil {
		return err
	}
	shadow := s.shadow(checkoutRoot)
	if !validOID(treeOID) {
		return errors.New("invalid checkpoint tree ID")
	}
	kind, err := shadow.run(ctx, "cat-file", "-t", treeOID)
	if err != nil {
		return err
	}
	if string(kind) != "tree\n" {
		return errors.New("checkpoint object is not a tree")
	}
	return shadow.pinSnapshot(ctx, refName, treeOID)
}

// The caller either produced a tree with write-tree or verified it in the shadow.
func (g gitRepo) pinSnapshot(ctx context.Context, ref, oid string) error {
	if !validOID(oid) {
		return errors.New("invalid checkpoint tree ID")
	}
	_, err := g.run(ctx, "update-ref", "--no-deref", ref, oid)
	return err
}

var ErrUnreadableRecoveryRef = errors.New("checkpoint recovery ref is unreadable")

// UnpinRecoveryRef counts only a successful deletion of the recorded safety tree.
// A crash can leave a pending journal update after Git removed the ref.
func (s *Store) UnpinRecoveryRef(ctx context.Context, root, ref, expected string) (bool, error) {
	if !strings.HasPrefix(ref, "refs/compozy/recovery/") || !validOID(expected) {
		return false, errors.New("invalid checkpoint recovery ref")
	}
	if err := ValidateRef(ctx, ref); err != nil {
		return false, err
	}
	g := s.shadow(root)
	oid, err := g.value(ctx, "rev-parse", "--verify", "--quiet", ref)
	if exited(err, 1) {
		// A malformed loose ref can fail rev-parse with the same exit code as a missing ref.
		if _, statErr := os.Lstat(filepath.Join(g.gitDir, filepath.FromSlash(ref))); statErr == nil {
			return false, ErrUnreadableRecoveryRef
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return false, statErr
		}
		// Confirm absence under the ref lock, including packed refs.
		verify := strings.NewReader("verify " + ref + "\x00\x00")
		_, err := g.input(ctx, verify, "update-ref", "--no-deref", "-z", "--stdin")
		return false, err
	}
	if err != nil {
		return false, err
	}
	if oid != expected {
		return false, errors.New("checkpoint recovery tree changed")
	}
	_, err = g.run(ctx, "update-ref", "--no-deref", "-d", ref, expected)
	return err == nil, err
}

func (s *Store) UnpinRefs(ctx context.Context, checkoutRoot string, refNames []string) error {
	if len(refNames) == 0 {
		return nil
	}
	var commands strings.Builder
	seen := make(map[string]bool)
	for _, name := range refNames {
		if seen[name] {
			continue
		}
		if err := ValidateRef(ctx, name); err != nil {
			return err
		}
		seen[name] = true
		fmt.Fprintf(&commands, "delete %s\x00\x00", name)
		if checkpointRef.MatchString(name) && strings.HasSuffix(name, baselineRefSuffix) && !seen[skippedRef(name)] {
			seen[skippedRef(name)] = true
			fmt.Fprintf(&commands, "delete %s\x00\x00", skippedRef(name))
		}
	}
	_, err := s.shadow(checkoutRoot).
		input(ctx, strings.NewReader(commands.String()), "update-ref", "--no-deref", "-z", "--stdin")
	return err
}
