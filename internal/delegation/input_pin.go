package delegation

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	inputStageRoot = "delegation-inputs"
	inputPinOwner  = "pin-root"
)

// The marker owns the pin until the reservation commits. Both use the same delegation ID.
func (s *Source) trackInputPin(id, root string) error {
	if s.Home == "" || !validID.MatchString(id) || !filepath.IsAbs(root) {
		return errInvalid
	}
	dir, err := fileutil.OpenOrCreateDirectory(filepath.Join(s.Home, inputStageRoot, id), 0700)
	if err != nil {
		return err
	}
	return errors.Join(dir.AtomicWriteFile(inputPinOwner, []byte(root), 0600, false), dir.Close())
}

// The caller holds the delegation lock. An uncertain insert must keep its pin.
func (s *Source) reconcileInputPin(ctx context.Context, id string) error {
	dir := filepath.Join(s.Home, inputStageRoot, id)
	raw, err := fileutil.ReadPrivateFile(filepath.Join(dir, inputPinOwner))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := s.DB.SourceDelegation(ctx, id); !errors.Is(err, store.ErrDelegationNotFound) {
		return err
	}
	if err := dropProjectPins(ctx, s.Trees, string(raw), id); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func dropProjectPins(ctx context.Context, trees *worktree.Service, root, id string, known ...string) error {
	if !filepath.IsAbs(root) || trees == nil {
		return errInvalid
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return trees.DropSubagentPins(ctx, root, id, known...)
}
