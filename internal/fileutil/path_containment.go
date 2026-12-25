package fileutil

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ErrPathRootRequired reports a blank root in a containment request.
var ErrPathRootRequired = errors.New("fileutil: root path is required")

// ErrPathOutsideRoot identifies a path whose resolved target escapes the resolved root.
var ErrPathOutsideRoot = errors.New("fileutil: resolved path is outside root")

// CanonicalPathWithExistingPrefix resolves symlinks in the deepest existing
// prefix while preserving any missing suffix components. The path is literal: a
// percent sequence is part of the file name.
func CanonicalPathWithExistingPrefix(path string) (string, error) {
	sanitized, err := sanitizePathKey(path)
	if err != nil {
		return "", fmt.Errorf("fileutil: sanitize path %q: %w", path, err)
	}
	if sanitized == "" {
		return "", errors.New("fileutil: path is required")
	}
	absolute, err := filepath.Abs(filepath.Clean(sanitized))
	if err != nil {
		return "", fmt.Errorf("fileutil: make path %q absolute: %w", path, err)
	}
	resolved, err := realpathDeepestExisting(absolute)
	if err != nil {
		return "", fmt.Errorf("fileutil: resolve path %q: %w", absolute, err)
	}
	return resolved, nil
}

func sanitizePathKey(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", errors.New("path contains null byte")
	}
	if !utf8.ValidString(trimmed) {
		return "", errors.New("path contains invalid UTF-8")
	}
	if runtime.GOOS == "darwin" {
		// macOS file systems open one folder for the composed and the decomposed form of a name, and
		// stored paths hold the composed form. On other systems the two forms are different folders.
		return norm.NFC.String(trimmed), nil
	}
	return trimmed, nil
}

// hasEncodedParentReference reports a path component that percent decoding turns into a parent
// reference. An invalid escape is ordinary text.
func hasEncodedParentReference(path string) bool {
	isSeparator := func(r rune) bool { return r == '/' || r == '\\' }
	for component := range strings.FieldsFuncSeq(path, isSeparator) {
		decoded := component
		for {
			next, err := url.PathUnescape(decoded)
			if err != nil || next == decoded {
				break
			}
			decoded = next
		}
		if decoded != component && slices.Contains(strings.FieldsFunc(decoded, isSeparator), "..") {
			return true
		}
	}
	return false
}

func realpathDeepestExisting(path string) (string, error) {
	existing := filepath.Clean(path)
	missing := make([]string, 0, 4)
	for {
		resolved, resolveErr := filepath.EvalSymlinks(existing)
		if resolveErr == nil {
			for _, component := range slices.Backward(missing) {
				resolved = filepath.Join(resolved, component)
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(resolveErr, os.ErrNotExist) {
			return "", fmt.Errorf("fileutil: resolve path %q: %w", existing, resolveErr)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", resolveErr
		}
		missing = append(missing, filepath.Base(existing))
		existing = parent
	}
}

// CanonicalExistingDirectory returns the absolute symlink-resolved identity of
// an existing directory, ignoring edge whitespace in operator-typed input.
func CanonicalExistingDirectory(path string) (string, error) {
	return CanonicalExistingDirectoryExact(strings.TrimSpace(path))
}

// CanonicalExistingDirectoryExact resolves path verbatim, for paths read from
// Git where edge whitespace is part of a distinct checkout's name.
func CanonicalExistingDirectoryExact(path string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("fileutil: make directory %q absolute: %w", path, err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("fileutil: resolve directory %q: %w", absolute, err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", fmt.Errorf("fileutil: inspect directory %q: %w", canonical, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("fileutil: path %q is not a directory", canonical)
	}
	return filepath.Clean(canonical), nil
}

// PathWithinRoot reports whether candidate is lexically contained by root.
// Paths on different volumes return false without an error unless a device prefix makes the comparison ambiguous.
// Callers that need physical identity containment must resolve paths first.
func PathWithinRoot(root string, candidate string) (bool, error) {
	root = filepath.Clean(root)
	candidate = filepath.Clean(candidate)
	rootVolume := filepath.VolumeName(root)
	candidateVolume := filepath.VolumeName(candidate)
	if rootVolume != "" && candidateVolume != "" && !strings.EqualFold(rootVolume, candidateVolume) &&
		!isWindowsDeviceVolume(rootVolume) && !isWindowsDeviceVolume(candidateVolume) {
		return false, nil
	}

	relative, err := filepath.Rel(root, candidate)
	if err != nil {
		return false, err
	}
	return relative == "." ||
		(relative != ".." &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator)) &&
			!filepath.IsAbs(relative)), nil
}

func isWindowsDeviceVolume(volume string) bool {
	return strings.HasPrefix(volume, `\\?`) || strings.HasPrefix(volume, `\\.`) || strings.HasPrefix(volume, `\??`)
}

// ResolveExistingPathWithinRoot resolves two existing paths and verifies that
// candidate remains within root after following symlinks.
func ResolveExistingPathWithinRoot(root string, candidate string) (
	resolvedRoot string,
	resolvedCandidate string,
	err error,
) {
	absRoot, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return "", "", fmt.Errorf("fileutil: make root %q absolute: %w", root, err)
	}
	resolvedRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("fileutil: resolve root %q: %w", absRoot, err)
	}

	absCandidate, err := filepath.Abs(strings.TrimSpace(candidate))
	if err != nil {
		return resolvedRoot, "", fmt.Errorf("fileutil: make candidate %q absolute: %w", candidate, err)
	}
	resolvedCandidate, err = filepath.EvalSymlinks(absCandidate)
	if err != nil {
		return resolvedRoot, "", fmt.Errorf("fileutil: resolve candidate %q: %w", absCandidate, err)
	}

	contained, err := PathWithinRoot(resolvedRoot, resolvedCandidate)
	if err != nil {
		return resolvedRoot, resolvedCandidate, fmt.Errorf(
			"fileutil: relate candidate %q to root %q: %w",
			resolvedCandidate,
			resolvedRoot,
			err,
		)
	}
	if !contained {
		return resolvedRoot, resolvedCandidate, fmt.Errorf(
			"%w: candidate %q root %q",
			ErrPathOutsideRoot,
			resolvedCandidate,
			resolvedRoot,
		)
	}
	return resolvedRoot, resolvedCandidate, nil
}

// ResolvePathWithinRoot resolves a target path and validates it remains under root.
func ResolvePathWithinRoot(root string, target string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", ErrPathRootRequired
	}
	if hasEncodedParentReference(target) {
		return "", ErrPathOutsideRoot
	}
	resolvedRoot, err := CanonicalPathWithExistingPrefix(root)
	if err != nil {
		return "", fmt.Errorf("resolve root %q: %w", root, err)
	}
	resolvedTarget, err := CanonicalPathWithExistingPrefix(target)
	if err != nil {
		return "", fmt.Errorf("resolve target %q: %w", target, err)
	}

	contained, err := PathWithinRoot(resolvedRoot, resolvedTarget)
	if err != nil {
		return "", fmt.Errorf("resolve target %q within %q: %w", resolvedTarget, resolvedRoot, err)
	}
	if !contained {
		return "", ErrPathOutsideRoot
	}
	return resolvedTarget, nil
}
