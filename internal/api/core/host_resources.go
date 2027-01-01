package core

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

func (h *BaseHandlers) GetHostResources(c *gin.Context) {
	c.Header(cacheControlHeader, cacheControlNoStore)
	c.JSON(http.StatusOK, h.hostResourceSample(c.Request.Context()))
}

func (h *BaseHandlers) hostResourceSample(ctx context.Context) contract.HostResourcesResponse {
	sample := h.hostLoadSample()
	limits := h.limitsForSample(&sample)
	sample.Agents = contract.HostAgentSlots{Limit: limits.Effective, LimitSource: limits.LimitSource}
	if ledger, ok := h.Sessions.(hostSlotLedger); ok {
		sample.Agents.Occupied = ledger.OccupiedSlots()
	}
	sample.OnBattery = admission.OnBattery(ctx)
	sample.DiskAvailable = worktreeDiskAvailable(h.Config.Worktrees.ResolveRoot(h.HomePaths))
	return sample
}

func worktreeDiskAvailable(root string) *uint64 {
	if !filepath.IsAbs(root) {
		return nil
	}
	for {
		available, err := store.FreeDiskBytes(root)
		if err == nil {
			return new(available)
		}
		if !os.IsNotExist(err) || filepath.Dir(root) == root {
			return nil
		}
		root = filepath.Dir(root)
	}
}

func (h *BaseHandlers) hostLoadSample() contract.HostResourcesResponse {
	var snapshot admission.LoadSnapshot
	if h.HostLoad != nil {
		snapshot = h.HostLoad.Snapshot()
	}
	return hostResources(snapshot)
}

func hostResources(snapshot admission.LoadSnapshot) contract.HostResourcesResponse {
	resources := contract.HostResourcesResponse{CPUCount: snapshot.LogicalCPUs, SampledAt: snapshot.SampledAt}
	if snapshot.Supported {
		resources.CPUUtil = new(min(1, snapshot.NormalizedLoad))
	}
	if snapshot.Memory.Total > 0 {
		resources.MemTotal = new(snapshot.Memory.Total)
		resources.MemAvailable = new(snapshot.Memory.Available)
	}
	return resources
}
