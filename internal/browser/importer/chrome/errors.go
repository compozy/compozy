package chrome

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/compozy/compozy/internal/macsec"
)

// ErrorCode is a fixed code. It never contains a site, a cookie or a profile name.
type ErrorCode string

func (code ErrorCode) Error() string { return string(code) }

const (
	// ErrUnsupported means that this system has no supported Chrome.
	ErrUnsupported ErrorCode = "browser_unsupported_platform"
	// ErrInvalidProfile rejects a profile ID that is not a plain folder name.
	ErrInvalidProfile ErrorCode = "browser_import_invalid_source"
	// ErrSourceMissing means that the Chrome folder or the profile does not exist.
	ErrSourceMissing ErrorCode = "source_missing"
	// ErrFileAccess means that macOS denies the Chrome folder.
	ErrFileAccess ErrorCode = "browser_import_file_access"
	// ErrAppRequired means that macOS denies the Chrome folder to this process and no desktop app can read it.
	ErrAppRequired ErrorCode = "app_required"
	// ErrAppOutdated means the same, but the connected desktop app is too old to read the folder.
	ErrAppOutdated ErrorCode = "app_outdated"
	// ErrFormatUnknown means that this version cannot read the store of this Chrome.
	ErrFormatUnknown ErrorCode = "browser_import_format_unknown"
	// ErrEmpty means that the profile has no live cookies.
	ErrEmpty ErrorCode = "browser_import_empty"
	// ErrKeychainDenied covers a refused prompt and a locked keychain. The chain keeps the macsec error.
	ErrKeychainDenied ErrorCode = "browser_import_keychain_denied"
	// ErrPromptRequired means that a silent key read needs the operator.
	ErrPromptRequired ErrorCode = "browser_login_import_prompt_required"
)

// fileError drops the path, because it contains the Chrome profile.
func fileError(operation string, err error) error {
	if path, ok := errors.AsType[*fs.PathError](err); ok {
		err = path.Err
	} else if link, ok := errors.AsType[*os.LinkError](err); ok {
		err = link.Err
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %s: %w", ErrFileAccess, operation, err)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s: %w", ErrSourceMissing, operation, err)
	}
	return fmt.Errorf("chrome: %s: %w", operation, err)
}

// formatError reports a failed query on the private copy.
func formatError(ctx context.Context, operation string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if failure, ok := errors.AsType[*sqlite.Error](err); ok {
		switch failure.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_NOMEM, sqlite3.SQLITE_READONLY,
			sqlite3.SQLITE_IOERR, sqlite3.SQLITE_FULL, sqlite3.SQLITE_CANTOPEN:
			// The system failed, not the format.
			return fmt.Errorf("chrome: %s: %w", operation, err)
		}
	}
	return fmt.Errorf("%w: %s: %w", ErrFormatUnknown, operation, err)
}

func keyError(err error, interactive bool) error {
	code := ErrKeychainDenied
	switch {
	case errors.Is(err, macsec.ErrDenied), errors.Is(err, macsec.ErrLocked):
	case errors.Is(err, macsec.ErrInteractionRequired):
		if !interactive {
			code = ErrPromptRequired
		}
	case errors.Is(err, macsec.ErrNotFound):
		// Chrome creates this item at its first start, so a missing item means a different storage.
		code = ErrFormatUnknown
	case errors.Is(err, macsec.ErrUnsupported):
		code = ErrUnsupported
	default:
		return fmt.Errorf("chrome: read the key: %w", err)
	}
	return fmt.Errorf("%w: read the key: %w", code, err)
}
