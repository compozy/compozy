package extensionpkg

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/cmdpalette"
)

var ErrComponentNoLiveProvider = errors.New("component does not declare a live provider")

func (m *Manager) validateLiveComponentOpen(
	ctx context.Context, process processHandle, key InstanceKey, req *cmdpalette.ViewOpenRequest,
) error {
	if m.registry != nil {
		enabled, err := m.registry.IsEnabledForProfileContext(ctx, key.Name, string(req.ProfileLens.ID))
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
