package skillscan

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/fileutil"
)

const (
	skippedLinkCycleReason  = "cycle"
	skippedLinkEscapeReason = "escape"
)

// ScanDirectory discovers skill definitions below root. It resolves the root
// itself, never follows nested directory symlinks, and excludes definitions
// whose resolved path escapes root.
func ScanDirectory(root string) (DirectoryResult, error) {
	return ScanDirectoryWithin(root, []string{root})
}

// ScanDirectoryWithin discovers definitions while allowing first-level links
// to resolve only inside the supplied projection roots.
func ScanDirectoryWithin(root string, trustedRoots []string) (DirectoryResult, error) {
	scanner, err := newDirectoryScanner(root, trustedRoots)
	if err != nil {
		return DirectoryResult{}, err
	}
	if scanner.skipTraversal {
		return scanner.result, nil
	}
	if err := scanner.scanBase(); err != nil {
		return DirectoryResult{}, err
	}
	if err := scanner.followFirstLevelLinks(); err != nil {
		return DirectoryResult{}, err
	}
	if scanner.result.discovery != nil {
		// Directory listings are only needed to detect conflicting observations across linked roots.
		scanner.result.discovery.directories = nil
	}
	slices.Sort(scanner.result.Paths)
	return scanner.result, nil
}

type directoryScanner struct {
	root            string
	walkRoot        string
	resolvedRoot    string
	result          DirectoryResult
	budget          *scanBudget
	skipTraversal   bool
	rawTrustedRoots []string
	trustedRoots    []string
	firstLevelLinks []string
	seenRealPaths   map[string]struct{}
}

type scanBudget struct {
	entries    int
	candidates int
}

// newDirectoryScanner resolves trusted roots and represents missing or unreadable roots without traversal.
func newDirectoryScanner(root string, trustedRoots []string) (*directoryScanner, error) {
	trimmedRoot := strings.TrimSpace(root)
	if trimmedRoot == "" {
		return nil, errors.New("skillscan: directory root is required")
	}

	absRoot, err := filepath.Abs(trimmedRoot)
	if err != nil {
		return nil, fmt.Errorf("skillscan: resolve root %q: %w", root, err)
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			result := emptyDirectoryResult()
			result.discovery = newMissingDirectorySnapshot(absRoot)
			return &directoryScanner{
				root:          absRoot,
				result:        result,
				skipTraversal: true,
			}, nil
		}
		if errors.Is(err, fs.ErrPermission) {
			result := emptyDirectoryResult()
			result.Stats.Exists = true
			result.Stats.Readable = false
			return &directoryScanner{root: absRoot, result: result, skipTraversal: true}, nil
		}
		return nil, fmt.Errorf("skillscan: stat root %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("skillscan: root %q is not a directory", absRoot)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, fmt.Errorf("skillscan: resolve root %q: %w", absRoot, err)
	}

	return &directoryScanner{
		root:            absRoot,
		walkRoot:        resolvedRoot,
		resolvedRoot:    resolvedRoot,
		rawTrustedRoots: trustedRoots,
		seenRealPaths:   make(map[string]struct{}),
		budget:          &scanBudget{},
		result: DirectoryResult{
			Paths:     []string{},
			Snapshots: map[string]filesnap.Snapshot{},
			RealPaths: map[string]string{},
			Stats:     RootScanStats{Exists: true, Readable: true},
			discovery: newDirectorySnapshot(absRoot, resolvedRoot),
		},
	}, nil
}

func (s *directoryScanner) scanBase() error {
	walkErr := filepath.WalkDir(s.walkRoot, s.visit)
	if walkErr != nil && !isTraversalLimit(walkErr) {
		return fmt.Errorf("skillscan: walk root %q: %w", s.root, walkErr)
	}
	return nil
}

// visit records discovery evidence within traversal limits and prevents reuse after unreadable entries.
func (s *directoryScanner) visit(candidate string, entry fs.DirEntry, walkErr error) error {
	if s.budget.entries >= MaxEntries {
		slog.Warn("skillscan: entry limit reached", "root", s.root, "limit", MaxEntries)
		s.result.Stats.Truncated = true
		return errEntryLimitReached
	}
	s.budget.entries++
	if walkErr != nil {
		s.result.discovery.complete = false
		slog.Warn("skillscan: skipping unreadable path", "path", candidate, "error", walkErr)
		if candidate == s.walkRoot && errors.Is(walkErr, fs.ErrPermission) {
			s.result.Stats.Readable = false
		}
		if entry != nil && entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}
	reportedCandidate, err := s.reportedCandidate(candidate)
	if err != nil {
		return err
	}
	if candidate != s.walkRoot {
		s.result.discovery.trackEntry(candidate, entry)
	}
	if entry.IsDir() {
		if candidate != s.walkRoot && shouldSkipDirectory(entry.Name()) {
			return filepath.SkipDir
		}
		s.result.discovery.directories[candidate] = nil
		s.result.discovery.track(candidate)
		return nil
	}
	s.result.discovery.trackLink(candidate, entry)
	if candidate != s.walkRoot && entry.Type()&os.ModeSymlink != 0 && filepath.Dir(candidate) == s.walkRoot {
		s.firstLevelLinks = append(s.firstLevelLinks, entry.Name())
	}
	if entry.Name() != SkillFileName {
		return nil
	}
	return s.visitDefinition(candidate, reportedCandidate, entry)
}

// visitDefinition accepts contained regular skill files once per real path and enforces the candidate limit.
func (s *directoryScanner) visitDefinition(candidate, reportedCandidate string, entry fs.DirEntry) error {
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		s.result.discovery.complete = false
		slog.Warn("skillscan: skipping definition outside root", "path", reportedCandidate, "error", err)
		return nil
	}
	contained, err := fileutil.PathWithinRoot(s.resolvedRoot, realPath)
	if err != nil || !contained {
		if err == nil {
			err = fileutil.ErrPathOutsideRoot
		}
		s.result.discovery.complete = false
		slog.Warn("skillscan: skipping definition outside root", "path", reportedCandidate, "error", err)
		return nil
	}
	info, err := os.Stat(realPath)
	if err != nil {
		s.result.discovery.complete = false
		slog.Warn("skillscan: skipping unreadable definition", "path", reportedCandidate, "error", err)
		return nil
	}
	if !info.Mode().IsRegular() {
		s.result.discovery.complete = false
		slog.Warn("skillscan: skipping non-regular definition", "path", reportedCandidate)
		return nil
	}
	if entry.Type()&os.ModeSymlink != 0 {
		s.result.discovery.resolved[reportedCandidate] = realPath
	}
	snapshot := filesnap.FromInfo(realPath, info)
	s.result.discovery.files[realPath] = snapshot
	s.result.Stats.ScannedCount++
	s.budget.candidates++
	candidateLimitReached := s.budget.candidates >= MaxCandidates
	if _, exists := s.seenRealPaths[realPath]; exists {
		if candidateLimitReached {
			s.result.Stats.Truncated = true
			return errCandidateLimitReached
		}
		return nil
	}
	s.seenRealPaths[realPath] = struct{}{}
	s.result.Paths = append(s.result.Paths, reportedCandidate)
	s.result.Snapshots[reportedCandidate] = snapshot
	s.result.RealPaths[reportedCandidate] = realPath
	if candidateLimitReached {
		slog.Warn("skillscan: candidate limit reached", "root", s.root, "limit", MaxCandidates)
		s.result.Stats.Truncated = true
		return errCandidateLimitReached
	}
	return nil
}

// followFirstLevelLinks traverses only trusted directory targets under the shared discovery budget.
func (s *directoryScanner) followFirstLevelLinks() error {
	if s.budget.candidates >= MaxCandidates || s.budget.entries >= MaxEntries || len(s.firstLevelLinks) == 0 {
		return nil
	}
	if s.trustedRoots == nil {
		s.trustedRoots = canonicalTrustedRoots(s.rawTrustedRoots, s.resolvedRoot)
		s.result.discovery.trustedRoots = slices.Clone(s.trustedRoots)
		s.result.discovery.hasFirstLevelSymlinks = true
	}
	for _, name := range s.firstLevelLinks {
		linkPath := filepath.Join(s.root, name)
		resolved, err := filepath.EvalSymlinks(linkPath)
		if err != nil {
			s.result.Stats.SkippedLinks = append(s.result.Stats.SkippedLinks, SkippedLink{
				Path: linkPath, Reason: symlinkFailureReason(linkPath, err),
			})
			continue
		}
		info, err := os.Stat(resolved)
		if err != nil {
			s.result.discovery.complete = false
			continue
		}
		if !info.IsDir() {
			s.result.discovery.resolved[linkPath] = resolved
			s.result.discovery.files[resolved] = filesnap.FromInfo(resolved, info)
			continue
		}
		if !pathWithinAnyTrustedRoot(resolved, s.trustedRoots) {
			s.result.Stats.SkippedLinks = append(s.result.Stats.SkippedLinks, SkippedLink{
				Path: linkPath, Reason: skippedLinkEscapeReason,
			})
			continue
		}
		linked, err := newDirectoryScanner(linkPath, nil)
		if err != nil {
			return err
		}
		linked.budget = s.budget
		if !linked.skipTraversal {
			if err := linked.scanBase(); err != nil {
				return err
			}
		}
		s.mergeLinkedResult(linked.result)
		if s.budget.candidates >= MaxCandidates || s.budget.entries >= MaxEntries {
			s.result.Stats.Truncated = true
			break
		}
	}
	return nil
}

// mergeLinkedResult preserves linked scan evidence while deduplicating definitions by real path.
func (s *directoryScanner) mergeLinkedResult(result DirectoryResult) {
	s.result.discovery.merge(result.discovery)
	s.result.Stats.ScannedCount += result.Stats.ScannedCount
	s.result.Stats.Truncated = s.result.Stats.Truncated || result.Stats.Truncated
	for _, path := range result.Paths {
		realPath := result.RealPaths[path]
		if _, exists := s.seenRealPaths[realPath]; exists {
			continue
		}
		if len(s.result.Paths) >= MaxCandidates {
			s.result.Stats.Truncated = true
			return
		}
		s.seenRealPaths[realPath] = struct{}{}
		s.result.Paths = append(s.result.Paths, path)
		s.result.Snapshots[path] = result.Snapshots[path]
		s.result.RealPaths[path] = realPath
	}
}

func canonicalTrustedRoots(roots []string, fallback string) []string {
	if len(roots) == 0 {
		roots = []string{fallback}
	}
	canonical := make([]string, 0, len(roots))
	for _, root := range roots {
		trimmed := strings.TrimSpace(root)
		if trimmed == "" {
			continue
		}
		absolute, err := filepath.Abs(trimmed)
		if err != nil {
			continue
		}
		if _, statErr := os.Lstat(absolute); errors.Is(statErr, fs.ErrNotExist) {
			canonical = append(canonical, filepath.Clean(absolute))
			continue
		}
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			resolved = filepath.Clean(absolute)
		}
		canonical = append(canonical, resolved)
	}
	return canonical
}

func pathWithinAnyTrustedRoot(path string, roots []string) bool {
	for _, root := range roots {
		relative, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		if relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

func symlinkFailureReason(path string, err error) string {
	if errors.Is(err, syscall.ELOOP) || strings.Contains(strings.ToLower(err.Error()), "too many levels") ||
		symlinkChainHasCycle(path) {
		return skippedLinkCycleReason
	}
	return "dangling"
}

func symlinkChainHasCycle(path string) bool {
	seen := make(map[string]struct{})
	current := filepath.Clean(path)
	for range 64 {
		if _, exists := seen[current]; exists {
			return true
		}
		seen[current] = struct{}{}
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return false
		}
		target, err := os.Readlink(current)
		if err != nil {
			return false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(current), target)
		}
		current = filepath.Clean(target)
	}
	return true
}

func (s *directoryScanner) reportedCandidate(candidate string) (string, error) {
	if s.root == s.walkRoot {
		return candidate, nil
	}
	relativePath, err := filepath.Rel(s.walkRoot, candidate)
	if err != nil {
		return "", fmt.Errorf("skillscan: relate candidate %q to root %q: %w", candidate, s.walkRoot, err)
	}
	return filepath.Join(s.root, relativePath), nil
}
