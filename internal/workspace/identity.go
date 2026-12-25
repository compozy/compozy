package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/oklog/ulid/v2"
)

const (
	// IdentityFileName is the name of the identity file in the .compozy folder of a project.
	IdentityFileName = "workspace.toml"

	workspaceIdentityFilePerm = 0o644
	workspaceIdentityDirPerm  = 0o755
)

var workspaceIDPattern = regexp.MustCompile(`^[0-9A-HJ-KMNP-TV-Z]{26}$`)

type identityIDGenerator func() (string, error)

// Identity is the stable workspace identity stored in <workspace>/.compozy/workspace.toml.
type Identity struct {
	WorkspaceID        string
	CreatedAt          time.Time
	RealpathAtCreation string
	Path               string
}

type identityFile struct {
	WorkspaceID        string `toml:"workspace_id"`
	CreatedAt          string `toml:"created_at"`
	RealpathAtCreation string `toml:"realpath_at_creation"`
}

// NewWorkspaceID returns a ULID formatted for durable workspace identity.
func NewWorkspaceID() (string, error) {
	return newWorkspaceID(time.Now().UTC(), rand.Reader)
}

func newWorkspaceID(now time.Time, entropy io.Reader) (string, error) {
	if entropy == nil {
		return "", errors.New("workspace: workspace id entropy source is required")
	}
	id, err := ulid.New(ulid.Timestamp(now), entropy)
	if err != nil {
		return "", fmt.Errorf("workspace: generate workspace id: %w", err)
	}
	return id.String(), nil
}

// IsWorkspaceID reports whether value is a canonical workspace ULID.
func IsWorkspaceID(value string) bool {
	return workspaceIDPattern.MatchString(strings.TrimSpace(value))
}

// EnsureIdentity loads or creates <workspace>/.compozy/workspace.toml.
func EnsureIdentity(ctx context.Context, rootDir string) (Identity, error) {
	return ensureIdentity(ctx, rootDir, time.Now, NewWorkspaceID)
}

func ensureIdentity(
	ctx context.Context,
	rootDir string,
	now func() time.Time,
	idGenerator identityIDGenerator,
) (Identity, error) {
	if err := checkContext(ctx); err != nil {
		return Identity{}, err
	}
	if now == nil {
		now = time.Now
	}
	if idGenerator == nil {
		idGenerator = NewWorkspaceID
	}

	root, err := canonicalRoot(rootDir)
	if err != nil {
		return Identity{}, err
	}
	return ensureIdentityAtCanonicalRoot(ctx, root, now, idGenerator, nil)
}

type cachedIdentityEntry struct {
	snap     filesnap.Snapshot
	identity Identity
}

func ensureIdentityAtCanonicalRoot(
	ctx context.Context,
	root string,
	now func() time.Time,
	idGenerator identityIDGenerator,
	cache *Resolver,
) (Identity, error) {
	if err := checkContext(ctx); err != nil {
		return Identity{}, err
	}
	if now == nil {
		now = time.Now
	}
	if idGenerator == nil {
		idGenerator = NewWorkspaceID
	}

	path := identityPath(root)
	if cache != nil {
		if snap, statErr := filesnap.FromPath(path); statErr == nil {
			cache.mu.RLock()
			entry, ok := cache.identityCache[path]
			cache.mu.RUnlock()
			if ok && entry.snap.Equal(snap) {
				return entry.identity, nil
			}
			identity, err := loadIdentityFile(path)
			if err == nil {
				identity.Path = path
				cache.mu.Lock()
				if cache.identityCache == nil {
					cache.identityCache = make(map[string]cachedIdentityEntry)
				}
				cache.identityCache[path] = cachedIdentityEntry{snap: snap, identity: identity}
				cache.mu.Unlock()
				return identity, nil
			}
			switch {
			case errors.Is(err, os.ErrNotExist):
				return createIdentityFile(ctx, root, path, now, idGenerator)
			case errors.Is(err, ErrWorkspaceIdentityInvalid), errors.Is(err, ErrWorkspaceIdentityPermissionDenied):
				return Identity{}, err
			default:
				return Identity{}, fmt.Errorf("workspace: load identity %q: %w", path, err)
			}
		}
	}
	identity, err := loadIdentityFile(path)
	switch {
	case err == nil:
		identity.Path = path
		return identity, nil
	case errors.Is(err, os.ErrNotExist):
		return createIdentityFile(ctx, root, path, now, idGenerator)
	case errors.Is(err, ErrWorkspaceIdentityInvalid), errors.Is(err, ErrWorkspaceIdentityPermissionDenied):
		return Identity{}, err
	default:
		return Identity{}, fmt.Errorf("workspace: load identity %q: %w", path, err)
	}
}

func identityPath(rootDir string) string {
	return filepath.Join(rootDir, compozyconfig.DirName, IdentityFileName)
}

func loadIdentityFile(path string) (Identity, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsPermission(err) {
			return Identity{}, fmt.Errorf(
				"workspace: read identity %q: %w",
				path,
				ErrWorkspaceIdentityPermissionDenied,
			)
		}
		return Identity{}, err
	}

	var parsed identityFile
	if _, err := toml.Decode(string(content), &parsed); err != nil {
		return Identity{}, fmt.Errorf(
			"workspace: parse identity %q: %w: %v",
			path,
			ErrWorkspaceIdentityInvalid,
			err,
		)
	}
	workspaceID := strings.TrimSpace(parsed.WorkspaceID)
	if !IsWorkspaceID(workspaceID) {
		return Identity{}, fmt.Errorf(
			"workspace: identity %q has invalid workspace_id %q: %w",
			path,
			workspaceID,
			ErrWorkspaceIdentityInvalid,
		)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(parsed.CreatedAt))
	if err != nil {
		return Identity{}, fmt.Errorf(
			"workspace: identity %q has invalid created_at %q: %w",
			path,
			parsed.CreatedAt,
			ErrWorkspaceIdentityInvalid,
		)
	}
	realpath := strings.TrimSpace(parsed.RealpathAtCreation)
	if realpath == "" {
		return Identity{}, fmt.Errorf(
			"workspace: identity %q missing realpath_at_creation: %w",
			path,
			ErrWorkspaceIdentityInvalid,
		)
	}
	return Identity{
		WorkspaceID:        workspaceID,
		CreatedAt:          createdAt.UTC(),
		RealpathAtCreation: realpath,
		Path:               path,
	}, nil
}

func createIdentityFile(
	ctx context.Context,
	rootDir string,
	path string,
	now func() time.Time,
	idGenerator identityIDGenerator,
) (Identity, error) {
	if err := ctx.Err(); err != nil {
		return Identity{}, err
	}
	createdAt := now().UTC()
	generatedID, err := idGenerator()
	if err != nil {
		return Identity{}, fmt.Errorf("workspace: generate identity %q: %w", path, err)
	}
	workspaceID := strings.TrimSpace(generatedID)
	if !IsWorkspaceID(workspaceID) {
		return Identity{}, fmt.Errorf(
			"workspace: generated invalid workspace_id %q: %w",
			workspaceID,
			ErrWorkspaceIdentityInvalid,
		)
	}
	if err := os.MkdirAll(filepath.Dir(path), workspaceIdentityDirPerm); err != nil {
		if os.IsPermission(err) {
			return Identity{}, fmt.Errorf(
				"workspace: create identity directory %q: %w",
				filepath.Dir(path),
				ErrWorkspaceIdentityPermissionDenied,
			)
		}
		return Identity{}, fmt.Errorf("workspace: create identity directory %q: %w", filepath.Dir(path), err)
	}
	content := fmt.Appendf(
		nil,
		"workspace_id = %q\ncreated_at = %q\nrealpath_at_creation = %q\n",
		workspaceID,
		createdAt.Format(time.RFC3339Nano),
		rootDir,
	)
	directory, name, err := fileutil.OpenParentDirectory(path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			err = ErrWorkspaceIdentityPermissionDenied
		}
		return Identity{}, fmt.Errorf("workspace: open identity directory %q: %w", path, err)
	}
	writeErr := directory.AtomicWriteFile(name, content, workspaceIdentityFilePerm, false)
	closeErr := directory.Close()
	if errors.Is(writeErr, os.ErrExist) && closeErr == nil {
		// Another creator won publication; every caller must return that same identity.
		return loadIdentityFile(path)
	}
	if err := errors.Join(writeErr, closeErr); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Identity{}, fmt.Errorf(
				"workspace: write identity %q: %w",
				path,
				ErrWorkspaceIdentityPermissionDenied,
			)
		}
		return Identity{}, fmt.Errorf("workspace: write identity %q: %w", path, err)
	}
	return Identity{
		WorkspaceID:        workspaceID,
		CreatedAt:          createdAt,
		RealpathAtCreation: rootDir,
		Path:               path,
	}, nil
}
