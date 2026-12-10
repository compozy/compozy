package extensionpkg

import (
	"cmp"
	"context"
	"errors"
	"slices"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) TranscriptActionPermissions(
	ctx context.Context,
	key InstanceKey,
) (active, canPrompt bool, err error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	source, _, err := m.readInstanceSourceLocked(ctx, key)
	if errors.Is(err, ErrExtensionNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	ext := m.readInstanceLocked(key, source)
	if ext == nil || ext.initialize == nil {
		return false, false, nil
	}
	canPrompt = m.capChecker.CheckHostAPI(
		ext.capabilityGrantID,
		string(extensionprotocol.HostAPIMethodSessionsPrompt),
	) == nil
	active = ext.active && ext.process != nil &&
		slices.Contains(
			ext.initialize.AcceptedCapabilities.Provides,
			extensionprotocol.CapabilityProvideTranscriptComponentProvider,
		)
	if active && m.registry != nil {
		active, err = m.registry.IsEnabledForProfileContext(
			ctx,
			key.Name,
			cmp.Or(key.ProfileID, store.DefaultProfileID),
		)
	}
	return active, canPrompt, err
}
