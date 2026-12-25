package browser

import "context"

func (m *Manager) executeRuntime(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opRelayTicket:
		return m.relayTicket(ctx, a, raw)
	case opRuntime:
		return m.switchRuntimeResult(ctx, a, id, raw)
	case opProfiles:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		rows, err := m.ListProfiles(ctx, a)
		if err != nil {
			return nil, err
		}
		return map[string]any{"profiles": rows}, nil
	case opProfileCreate:
		var req CreateProfileRequest
		if err := decodeInput(raw, &req); err != nil {
			return nil, err
		}
		return m.CreateProfile(ctx, a, req)
	case opProfileDelete, opProfileClear:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		remove := op == opProfileDelete
		if err := m.clearRuntimeProfile(ctx, a, id, remove); err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "deleted": remove, "cleared": true}, nil
	default:
		return nil, invalidAction()
	}
}

func (m *Manager) switchRuntimeResult(ctx context.Context, a Actor, id string, raw []byte) (any, error) {
	var req SwitchRuntimeRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	result, err := m.SwitchRuntime(ctx, a, id, req)
	if err != nil {
		return nil, err
	}
	tab, err := m.Get(ctx, a, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		fieldTabID:      id,
		"control":       tab.Control,
		"runtime":       result.Runtime,
		"migrated_tabs": result.MigratedTabs,
		"warnings":      result.Warnings,
	}, nil
}
