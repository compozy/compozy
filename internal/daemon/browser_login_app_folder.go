package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/importer/chrome"
)

// browserLoginAppFolder reads the Chrome folder through the desktop app. macOS can allow the folder to the app
// alone, so the daemon and the agents that it starts do not need Full Disk Access.
type browserLoginAppFolder struct{ hub *desktoprelay.Hub }

var _ chrome.Folder = browserLoginAppFolder{}

func (f browserLoginAppFolder) read(ctx context.Context, operation, profile string) (*desktoprelay.ChromeFiles, error) {
	answer, err := f.hub.ChromeFiles(ctx, operation, profile)
	if errors.Is(err, desktoprelay.ErrChromeFilesUnavailable) {
		return nil, fmt.Errorf("%w: %w", chrome.ErrAppRequired, err)
	}
	if err != nil {
		return nil, fmt.Errorf("read the Chrome folder in the desktop app: %w", err)
	}
	switch answer.Failure {
	case "":
		return answer, nil
	case desktoprelay.ChromeFilesDenied:
		err = chrome.ErrFileAccess
	case desktoprelay.ChromeFilesMissing:
		err = chrome.ErrSourceMissing
	case desktoprelay.ChromeFilesEmpty:
		err = chrome.ErrEmpty
	case desktoprelay.ChromeFilesUnknown:
		err = chrome.ErrFormatUnknown
	case desktoprelay.ChromeFilesChanged:
		err = chrome.ErrStoreChanged
	default:
		return nil, errors.New("the desktop app cannot read the Chrome folder")
	}
	return nil, fmt.Errorf("%w: the desktop app reported it", err)
}

func (f browserLoginAppFolder) LocalState(ctx context.Context) ([]byte, func(string) bool, error) {
	answer, err := f.read(ctx, desktoprelay.ChromeFilesProfiles, "")
	if err != nil {
		return nil, nil, err
	}
	return answer.Files[chrome.LocalStateFile], func(profile string) bool {
		return slices.Contains(answer.Folders, profile)
	}, nil
}

func (f browserLoginAppFolder) StoreVersion(ctx context.Context, profile string) (string, error) {
	answer, err := f.read(ctx, desktoprelay.ChromeFilesVersion, profile)
	if err != nil {
		return "", err
	}
	return answer.Version, nil
}

// CopyStore writes only the known file names, so the answer cannot select a path.
func (f browserLoginAppFolder) CopyStore(ctx context.Context, profile, dir string) (string, error) {
	answer, err := f.read(ctx, desktoprelay.ChromeFilesCopy, profile)
	if err != nil {
		return "", err
	}
	for _, name := range chrome.StoreFiles() {
		data, ok := answer.Files[name]
		if !ok {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return "", fmt.Errorf("write a private copy of the Chrome store: %w", err)
		}
	}
	return answer.Version, nil
}
