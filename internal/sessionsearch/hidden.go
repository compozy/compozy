package sessionsearch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/compozy/compozy/internal/fileutil"
)

// hiddenPath is a file of its own, because it must stay writable when the database is not.
func hiddenPath(databasePath string) string { return databasePath + ".hidden.json" }

type hiddenFile struct {
	Sessions []string `json:"sessions"`
}

func readHidden(databasePath string) (map[string]struct{}, error) {
	hidden := make(map[string]struct{})
	// #nosec G304 G703 -- the daemon derives this path from its own home directory.
	contents, err := os.ReadFile(hiddenPath(databasePath))
	if errors.Is(err, os.ErrNotExist) {
		return hidden, nil
	}
	if err != nil {
		return hidden, fmt.Errorf("sessionsearch: read hidden sessions: %w", err)
	}
	var file hiddenFile
	if err := json.Unmarshal(contents, &file); err != nil {
		return hidden, fmt.Errorf("sessionsearch: decode hidden sessions: %w", err)
	}
	for _, id := range file.Sessions {
		hidden[id] = struct{}{}
	}
	return hidden, nil
}

func writeHidden(databasePath string, sessionIDs []string) error {
	path := hiddenPath(databasePath)
	if len(sessionIDs) == 0 {
		// #nosec G703 -- the daemon derives this path from its own home directory.
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("sessionsearch: delete hidden session file: %w", err)
		}
		return nil
	}
	contents, err := json.Marshal(hiddenFile{Sessions: sessionIDs})
	if err != nil {
		return fmt.Errorf("sessionsearch: encode hidden sessions: %w", err)
	}
	if err := fileutil.AtomicWriteFile(path, contents, 0o600); err != nil {
		return fmt.Errorf("sessionsearch: write hidden sessions: %w", err)
	}
	return nil
}
