package extensionpkg

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/cmdpalette"
)

var ErrComponentNoLiveProvider = errors.New("component does not declare a live provider")

func (m *Manager) validateLiveComponentOpen(
	ctx context.Context, process processHandle, extension string, req *cmdpalette.ViewOpenRequest,
) error {
	key := ProfileInstanceKey(extension, string(req.ProfileLens.ID), string(req.Workspace))
	if m.registry != nil {
		enabled, err := m.registry.IsEnabledForProfileContext(ctx, extension, key.ProfileID)
		if err != nil {
			return err
		}
		if !enabled {
			return ErrComponentExtensionInactive
		}
	}
	component, _, err := m.transcriptComponentForProcess(key, process, req.Component)
	if err != nil {
		return err
	}
	if !component.Live {
		return ErrComponentNoLiveProvider
	}
	props, err := decodeComponentProps(req.Props)
	if err != nil {
		return err
	}
	return validateComponentPropsSchema(component.PropsSchema, props)
}
