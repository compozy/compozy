package core

import (
	"cmp"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/uilocale"
)

func placementInput(d computers.PlacementDecision) *contract.SessionPlacementInput {
	local := d.Local()
	cause := ""
	if d.Reason == placementLocalPressure {
		cause = string(local.State)
	}
	return &contract.SessionPlacementInput{
		Cause:        cause,
		Reason:       string(d.Reason),
		Occupied:     local.Occupied,
		Limit:        local.Limit,
		FromComputer: local.Name,
	}
}

func placementPreview(c *gin.Context, d computers.PlacementDecision) contract.ComputerPlacementResponse {
	input := placementInput(d)
	placement := store.ComputerPlacement{
		Reason:   input.Reason,
		Occupied: input.Occupied,
		Limit:    input.Limit,
		Computer: d.Chosen.Name,
		Cause:    input.Cause,
	}
	result := contract.ComputerPlacementResponse{
		Reason:      input.Reason,
		Cause:       input.Cause,
		ComputerID:  d.Chosen.ComputerID,
		WorkspaceID: d.Chosen.WorkspaceID,
		Name:        d.Chosen.Name,
		Message:     placementMessage(uilocale.FromRequest(c.Request), placement),
	}
	for _, candidate := range d.Candidates {
		item := contract.ComputerPlacementCandidate{
			ComputerID: candidate.ComputerID,
			Name:       candidate.Name,
			Preference: candidate.Preference,
			State:      string(candidate.State),
		}
		if candidate.Limit > 0 {
			item.Agents = &contract.PlacementAgents{Occupied: candidate.Occupied, Limit: candidate.Limit}
		}
		if candidate.State == computers.Selected {
			result.Candidates = append([]contract.ComputerPlacementCandidate{item}, result.Candidates...)
		} else {
			result.Candidates = append(result.Candidates, item)
		}
	}
	return result
}

func placementMessage(locale uilocale.Locale, p store.ComputerPlacement) string {
	key := p.Reason
	if key == placementLocalPressure && p.Cause == hostMemoryBusy {
		key = "local_memory"
	}
	return locale.Format(
		"native_placement_"+key,
		map[string]string{
			"occupied": locale.Number(int64(p.Occupied)),
			"limit":    locale.Number(int64(p.Limit)),
			"computer": p.Computer,
		},
	)
}

func sessionPlacement(locale uilocale.Locale, p store.ComputerPlacement) *contract.SessionPlacement {
	if p.Reason == "" {
		return nil
	}
	result := &contract.SessionPlacement{
		Reason:         p.Reason,
		Cause:          p.Cause,
		Message:        placementMessage(locale, p),
		Occupied:       p.Occupied,
		Limit:          p.Limit,
		FromComputer:   p.FromComputer,
		FromComputerID: remoteproto.ComputerID(p.FromComputerID),
		StartingCommit: p.StartingCommit,
	}
	if p.FetchFailed {
		result.FetchWarning = locale.Text("native_placement_fetch_warning")
	}
	return result
}

func (h *BaseHandlers) createdPlacement(
	req *contract.CreateSessionRequest,
	worktree materializedSessionWorktree,
) store.ComputerPlacement {
	if req.Placed == nil {
		return store.ComputerPlacement{}
	}
	input := req.Placed
	p := store.ComputerPlacement{
		Reason:         input.Reason,
		Cause:          input.Cause,
		Occupied:       input.Occupied,
		Limit:          input.Limit,
		FromComputer:   input.FromComputer,
		StartingCommit: worktree.StartingCommit,
		FetchFailed:    worktree.FetchFailed,
	}
	if h.Computers != nil {
		descriptor := h.Computers.LocalDescriptor()
		p.Computer = cmp.Or(descriptor.Name, "This computer")
		if req.Computer == computers.AutoPlacement {
			p.FromComputerID = string(descriptor.ComputerID)
		}
	}
	return p
}
