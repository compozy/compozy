package session

import "context"

func (m *Manager) projectSessionMoves(ctx context.Context, infos []*Info, hidePrepared bool) ([]*Info, error) {
	reader := m.moveReader()
	if reader == nil || len(infos) == 0 {
		return infos, nil
	}
	ids := make([]string, len(infos))
	for i, info := range infos {
		ids[i] = info.ID
	}
	moves, requests, err := reader.SessionMoveProjections(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(moves) == 0 && len(requests) == 0 {
		return infos, nil
	}
	m.mu.RLock()
	service := m.moveService
	m.mu.RUnlock()
	visible := infos[:0]
	for _, info := range infos {
		if move, ok := moves[info.ID]; ok {
			if hidePrepared && preparedMoveTarget(&move) {
				continue
			}
			info.ComputerMove = &move
		}
		if request, ok := requests[info.ID]; ok {
			if request.ComputerID != "" && service != nil && service.env.ProposalComputer != nil {
				request.ComputerName, request.ComputerStatus = service.env.ProposalComputer(ctx, request.ComputerID)
			}
			info.ComputerMoveRequest = &request
		}
		visible = append(visible, info)
	}
	return visible, nil
}
