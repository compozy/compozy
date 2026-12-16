package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/compozy/compozy/internal/fileutil"
)

var (
	// ErrSessionMetadataSchemaBehind reports metadata that predates the runtime binding contract.
	ErrSessionMetadataSchemaBehind = errors.New("store: session metadata schema is behind this binary")
)

// ReadSessionMeta loads a session metadata document from disk.
func ReadSessionMeta(path string) (SessionMeta, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return SessionMeta{}, errors.New("store: session meta path is required")
	}

	data, err := os.ReadFile(cleanPath)
	if err != nil {
		return SessionMeta{}, fmt.Errorf("store: read session meta %q: %w", cleanPath, err)
	}

	var meta SessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return SessionMeta{}, fmt.Errorf("store: decode session meta %q: %w", cleanPath, err)
	}
	// Boundary upgrade (SD-013): documents written before lineage kinds existed read
	// the same kind the catalog backfill wrote. The next lifecycle write persists it.
	UpgradeSessionLineageKind(meta.SessionType, meta.Lineage)
	meta.Lineage = NormalizeSessionLineage(meta.ID, meta.Lineage)
	meta.Lineage.PermissionPolicy = DecodeIntent(meta.Lineage.PermissionPolicy, meta.Lineage.Kind, meta.SessionType)
	if err := meta.validate(true); err != nil {
		return SessionMeta{}, err
	}

	return meta, nil
}

// WriteSessionMeta writes the metadata file atomically via temp file and rename.
func WriteSessionMeta(path string, meta *SessionMeta) (err error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return errors.New("store: session meta path is required")
	}
	if err := meta.Validate(); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode session meta %q: %w", cleanPath, err)
	}
	payload = append(payload, '\n')

	directory, name, err := fileutil.OpenParentDirectory(cleanPath)
	if errors.Is(err, os.ErrNotExist) {
		directory, name, err = fileutil.OpenOrCreateParentDirectory(cleanPath, 0o755)
	}
	if err != nil {
		if errors.Is(err, fileutil.ErrNotDirectory) {
			err = syscall.ENOTDIR
		}
		pathErr := &os.PathError{Op: "open", Path: filepath.Dir(cleanPath), Err: err}
		return fmt.Errorf("store: open session meta directory for %q: %w", cleanPath, pathErr)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close session meta directory for %q: %w", cleanPath, closeErr))
		}
	}()
	if err := directory.AtomicWriteFile(name, payload, 0o644, true); err != nil {
		return fmt.Errorf("store: write session meta %q: %w", cleanPath, err)
	}

	return nil
}
