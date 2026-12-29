package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// A file alone cannot prove instance depth. Only a verified catalog owner can supply the mode.
	if policy := meta.Lineage.PermissionPolicy.canonical().policy; policy.WorkspacePathsMode == "" {
		meta.pathsModeMissing = true
		policy.WorkspacePathsMode = PermissionList
		meta.Lineage.PermissionPolicy = freezeCanonicalPolicy(policy)
	}
	meta.Lineage.PermissionPolicy = meta.Lineage.PermissionPolicy.WithIntent(meta.Lineage.Kind, meta.SessionType)
	if err := meta.validate(true); err != nil {
		return SessionMeta{}, err
	}

	return meta, nil
}

// sessionMetaEncoderMaxBytes bounds the buffers that an idle encoder keeps.
const sessionMetaEncoderMaxBytes = 256 << 10

// sessionMetaEncoder pairs a JSON encoder with its output. The encoder also keeps an indentation
// buffer of about the same size, so both enter and leave the pool together.
type sessionMetaEncoder struct {
	buffer  bytes.Buffer
	encoder *json.Encoder
}

var sessionMetaEncoders = sync.Pool{New: func() any { return newSessionMetaEncoder() }}

func newSessionMetaEncoder() *sessionMetaEncoder {
	encoder := &sessionMetaEncoder{}
	encoder.encoder = json.NewEncoder(&encoder.buffer)
	encoder.encoder.SetIndent("", "  ")
	return encoder
}

func acquireSessionMetaEncoder() *sessionMetaEncoder {
	encoder, ok := sessionMetaEncoders.Get().(*sessionMetaEncoder)
	if !ok {
		return newSessionMetaEncoder()
	}
	return encoder
}

// encode returns indented JSON with a final newline. The result is valid until release.
func (e *sessionMetaEncoder) encode(meta *SessionMeta) ([]byte, error) {
	e.buffer.Reset()
	if err := e.encoder.Encode(meta); err != nil {
		return nil, err
	}
	return e.buffer.Bytes(), nil
}

func (e *sessionMetaEncoder) release() {
	if e.buffer.Cap() <= sessionMetaEncoderMaxBytes {
		sessionMetaEncoders.Put(e)
	}
}

// WriteSessionMeta marks errors after publication with fileutil.ErrPublishedNotDurable.
func WriteSessionMeta(path string, meta *SessionMeta) (err error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return errors.New("store: session meta path is required")
	}
	if err := meta.Validate(); err != nil {
		return err
	}
	// Preserve the absent marker if a lifecycle write precedes catalog binding.
	if meta.pathsModeMissing && meta.Lineage != nil {
		unbound := *meta
		unbound.Lineage = CloneSessionLineage(meta.Lineage)
		policy := unbound.Lineage.PermissionPolicy.canonical().policy
		policy.WorkspacePathsMode = ""
		unbound.Lineage.PermissionPolicy = freezeCanonicalPolicy(policy)
		meta = &unbound
	}
	// The write below borrows the encoder buffer, so the encoder returns to the pool only after it.
	encoder := acquireSessionMetaEncoder()
	defer encoder.release()
	payload, err := encoder.encode(meta)
	if err != nil {
		return fmt.Errorf("store: encode session meta %q: %w", cleanPath, err)
	}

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
			if err == nil {
				err = fileutil.ErrPublishedNotDurable
			}
			err = errors.Join(err, fmt.Errorf("store: close session meta directory for %q: %w", cleanPath, closeErr))
		}
	}()
	if err := directory.AtomicWriteFile(name, payload, 0o644, true); err != nil {
		return fmt.Errorf("store: write session meta %q: %w", cleanPath, err)
	}

	return nil
}
