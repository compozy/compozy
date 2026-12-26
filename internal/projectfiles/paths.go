package projectfiles

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
)

func ValidatePath(path string) error {
	if err := validateLiteralPath(path); err != nil {
		return err
	}
	// Git names are literal. Check a decoded copy for traversal without changing the name.
	if decoded, err := url.PathUnescape(path); err == nil && decoded != path {
		return validateLiteralPath(decoded)
	}
	return nil
}

func validateLiteralPath(path string) error {
	if len(path) > 1024 || !utf8.ValidString(path) ||
		strings.ContainsAny(path, "\\\x00") ||
		filepath.IsAbs(path) {
		return ErrInvalidPath
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." || strings.EqualFold(part, ".git") ||
			(runtime.GOOS == "windows" && strings.HasSuffix(part, " ")) {
			return ErrInvalidPath
		}
	}
	return nil
}

func resolvePath(root Root, path string) (string, bool, error) {
	if err := ValidatePath(path); err != nil {
		return "", false, err
	}
	if info, err := os.Stat(root.AbsPath); err != nil || !info.IsDir() {
		return "", false, ErrRootUnavailable
	}
	canonicalRoot, err := filepath.EvalSymlinks(root.AbsPath)
	if err != nil {
		return "", false, ErrRootUnavailable
	}
	// Tree and Git names are filesystem identities, including edge whitespace.
	target, err := filepath.EvalSymlinks(filepath.Join(root.AbsPath, filepath.FromSlash(path)))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, ErrNotFound
		}
		return "", false, ErrPathDenied
	}
	contained, err := fileutil.PathWithinRoot(canonicalRoot, target)
	if err != nil || !contained {
		return "", false, ErrPathOutsideRoot
	}
	rel, err := filepath.Rel(canonicalRoot, target)
	if err != nil {
		return "", false, ErrPathOutsideRoot
	}
	if err := ValidatePath(filepath.ToSlash(rel)); err != nil {
		return "", false, ErrPathDenied
	}
	return rel, fileutil.Sensitive(path) || fileutil.Sensitive(rel), nil
}
