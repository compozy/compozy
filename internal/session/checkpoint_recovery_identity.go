package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

// A linked worktree can be replaced at the same canonical path. Bind the
// selected directory and its nearest Git metadata entry to the recovery.
func checkoutIdentity(ctx context.Context, root string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	canonical, err := fileutil.CanonicalExistingDirectoryExact(root)
	if err != nil || canonical != root {
		return "", ErrRewindCheckoutUnavailable
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dirID, err := checkoutFileID(root)
	if err != nil {
		return "", err
	}
	for dir := root; ; dir = filepath.Dir(dir) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		marker := filepath.Join(dir, ".git")
		info, err := os.Lstat(marker)
		if errors.Is(err, os.ErrNotExist) && filepath.Dir(dir) != dir {
			continue
		}
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return "", ErrRewindCheckoutUnavailable
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		gitID, err := checkoutFileID(marker)
		if err != nil {
			return "", err
		}
		digest := sha256.Sum256([]byte(dirID + "\x00" + marker + "\x00" + gitID))
		return hex.EncodeToString(digest[:]), nil
	}
}

// Older checkpoints have no directory identity. A later preview cannot supply it.
func captureCheckoutIdentity(ctx context.Context, cwd string) string {
	root, err := checkoutPath(cwd)
	if err != nil {
		return ""
	}
	identity, err := checkoutIdentity(ctx, root)
	if err != nil {
		return ""
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return ""
	}
	return string(data)
}

func verifiedCheckpointIdentity(ctx context.Context, root, recorded string) (string, error) {
	var expected string
	if json.Unmarshal([]byte(recorded), &expected) != nil || expected == "" {
		return "", ErrRewindCheckoutUnavailable
	}
	identity, err := checkoutIdentity(ctx, root)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrRewindCheckoutUnavailable
	}
	if identity != expected {
		return "", ErrRewindCheckoutMismatch
	}
	return identity, nil
}

// The original writer has released its reservation. Include later writes
// from that same session as well as writers from archived or rebound sessions.
func (m *Manager) canCompensateLater(ctx context.Context, row store.CheckoutRecovery) bool {
	history := m.checkpoints.history
	if history == nil || row.CreatedAt.IsZero() || row.SourceMessageID == "" {
		return false
	}
	// A committed clear can remove the receipt before its global journal
	// update. Require the original transcript boundary to still exist.
	if _, err := m.checkpoint(ctx, row.SessionID, row.SourceMessageID); err != nil {
		return false
	}
	activity, err := history.ListCheckoutActivity(ctx, row.CreatedAt)
	if err != nil {
		return false
	}
	for _, other := range activity {
		if CheckoutPathsOverlap(row.CheckoutRoot, other.CheckoutRoot) &&
			(other.WriterOpen || !other.ReadOnlyProven || other.LastTurnAt.IsZero()) {
			return false
		}
	}
	return true
}
