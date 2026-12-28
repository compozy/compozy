package profile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// ActiveLayer describes the remembered profile's config layer and the lifecycle operation
// that still reserves it.
//
// The layer is resolved from the OPERATION STATE, not from the directory alone: a rename
// that failed after the database carried the new name leaves the layer under the previous
// directory, so a directory that exists under the current name proves nothing about the
// layer the profile actually owns.
type ActiveLayer struct {
	// ProfileName is the name the remembered profile carries in the database.
	ProfileName string
	// ProfileID is the remembered profile's stable owner id.
	ProfileID string
	// Unresolved is true when a lifecycle operation still reserves the profile and the
	// layer cannot be read under the profile's current name.
	Unresolved bool
	// OperationID is the lifecycle operation that reserves the profile, when one does.
	OperationID string
	// OperationKind is that operation's kind, for example "rename".
	OperationKind string
	// OperationStatus is that operation's status, for example "failed".
	OperationStatus string
	// OperationError is the failure the operation recorded, when it recorded one.
	OperationError string
	// LayerDirectory is the directory the layer actually lives at when it differs from the
	// directory the profile's current name points at. A rename moves the layer from the
	// previous directory to the new one, so a pending rename reports the previous
	// directory here.
	LayerDirectory string
}

// UnresolvedError returns the error that reports the unresolved layer, or nil when the
// layer resolved.
func (l ActiveLayer) UnresolvedError() error {
	if !l.Unresolved {
		return nil
	}
	return &UnresolvedLayerError{
		ProfileName:     l.ProfileName,
		OperationID:     l.OperationID,
		OperationKind:   l.OperationKind,
		OperationStatus: l.OperationStatus,
		OperationError:  l.OperationError,
	}
}

// ActiveProfileLayer resolves the remembered profile's config layer and the lifecycle
// operation that still reserves it.
//
// The answer is the remembered choice's name plus the verdict on whether that name still
// points at the profile's layer. A profile an unfinished lifecycle operation still
// reserves cannot own new sessions or agents — that gate stays in Resolve, which every
// work path goes through — and it keeps its config layer as long as the layer is readable.
//
// The default profile owns no layer and an archived remembered choice falls back to it, so
// both answer with an empty layer. A caller that loads config layers skips the overlay
// then.
//
// The read side of nameMu is held for the whole resolution — the name, the reserving
// operation and the layer's location — so a read never pairs a new name with a stale
// operation or with a directory that already moved. A rename takes the write side across
// the database update and the filesystem move, so no read observes the window between them.
//
// This function takes ONLY the name read lock. It must never take opMu: the lock order is
// opMu then nameMu, so taking opMu under nameMu would invert it and deadlock against
// Rename. That also rules out SettleRememberedProfile, Recover and RetryOp here — every
// one of them takes opMu. The operation state is read, never advanced.
func (m *Manager) ActiveProfileLayer(ctx context.Context) (ActiveLayer, error) {
	if ctx == nil {
		return ActiveLayer{}, errors.New("profile: active profile layer context is required")
	}
	m.nameMu.RLock()
	defer m.nameMu.RUnlock()
	remembered, found, err := m.rememberedSelection(ctx, Lens{Kind: SelectionLensGlobal})
	if err != nil {
		return ActiveLayer{}, err
	}
	if !found || remembered.ID == defaultProfileID || remembered.State == StateArchived {
		return ActiveLayer{}, nil
	}
	layer := ActiveLayer{
		ProfileName: strings.TrimSpace(remembered.Name),
		ProfileID:   remembered.ID,
	}
	op, reserved, err := m.pendingOperation(ctx, remembered.ID)
	if err != nil {
		return ActiveLayer{}, err
	}
	if !reserved {
		// No operation reserves the profile: the layer is resolved. A profile that owns no
		// directory legitimately owns no layer, and the caller reads the global layer alone.
		return layer, nil
	}
	layer.OperationID = op.ID
	layer.OperationKind = op.Kind
	layer.OperationStatus = op.Status
	layer.OperationError = op.Error
	readable, directory, err := m.rememberedLayerReadable(ctx, op, layer.ProfileName)
	if err != nil {
		return ActiveLayer{}, err
	}
	layer.LayerDirectory = directory
	if !readable {
		layer.Unresolved = true
	}
	return layer, nil
}

// rememberedLayerReadable reports whether the remembered profile's config layer can still
// be read under the profile's current name, and where the layer lives when that is not
// the directory the current name points at.
//
// The decision comes from the operation's own state, because the directory alone proves
// nothing: a failed rename leaves the layer under the previous directory while the
// database already carries the new name.
//
// The returned directory is the one the layer actually lives at, when it differs from the
// profile's current directory. It is empty when the layer lives under the current name.
func (m *Manager) rememberedLayerReadable(
	ctx context.Context,
	op LifecycleOp,
	profileName string,
) (bool, string, error) {
	allSteps, err := m.operationSteps(ctx, op.ID)
	if err != nil {
		return false, "", err
	}
	// The journaled step of a rename names the directory the layer leaves from, or the
	// destination when the move already completed. The layer's location is read from the
	// whole journal, including a completed step whose finalization failed afterwards.
	directory := renameStepSource(allSteps)
	if op.Status == opStatusFailed {
		if directory == "" && compozyconfig.ProfileLayerPresent(ctx, m.home, profileName) {
			// Failed operations without a rename (for example unarchive finalization)
			// leave the profile directory in place. Keep the readable layer available
			// while the failed operation remains reserved for explicit retry.
			return true, "", nil
		}
		// A failed operation needs an explicit retry. Until the operator retries it, the
		// profile's layer cannot be trusted: the database and the directory disagree about
		// where the profile lives. Locating a rename layer never completes the operation.
		return false, directory, nil
	}
	for _, step := range allSteps {
		if step.Status == opStatusDone {
			continue
		}
		switch step.Action {
		case stepRenameProfile:
			// The layer moves to the new name only when the step completes, but the step
			// moves the directory before it rewrites the secret references. An unfinished
			// step therefore carries the layer under the previous directory, or already
			// under the new one when the move ran. The layer is readable under the current
			// name only when the directory it actually lives at carries that name.
			source := strings.TrimSpace(step.PathOld)
			if source == "" {
				continue
			}
			if filepath.Base(directory) == profileName {
				return true, "", nil
			}
			return false, directory, nil
		case stepRemoveProfile:
			// The layer is on its way out: there is nothing left to read.
			return false, "", nil
		case stepMkdirProfile:
			// The create has not made the directory yet, so the profile owns no layer
			// until it does.
			if !compozyconfig.ProfileLayerPresent(ctx, m.home, profileName) {
				return false, "", nil
			}
		default:
			// Every other journaled step leaves the layer untouched, so it stays readable.
		}
	}
	return true, "", nil
}

// renameStepSource names the directory the renamed layer actually lives at.
//
// A completed step already moved the layer to its destination. The rename step moves the
// directory before it rewrites the secret references, so an unfinished step may already
// carry the layer at the new path too. The source is only the layer's home when the old
// path still exists.
func renameStepSource(steps []lifecycleStep) string {
	for _, step := range steps {
		if step.Action != stepRenameProfile {
			continue
		}
		source := strings.TrimSpace(step.PathOld)
		destination := strings.TrimSpace(step.PathNew)
		if step.Status == opStatusDone {
			if destination != "" {
				return destination
			}
			return source
		}
		if source == "" {
			continue
		}
		if _, err := os.Stat(source); err == nil {
			return source
		}
		if destination != "" {
			if _, err := os.Stat(destination); err == nil {
				return destination
			}
		}
		return source
	}
	return ""
}
