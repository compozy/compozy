package session

import (
	"context"
	"slices"
	"sync"
)

// ScheduleMonitorOwners calls resume once for each owner of a recovered monitor. Owners that a restart
// stopped start a provider process, so they share the bound and the ordering of the restart pool.
// The other owners need only a state check, so they run first. A canceled ctx still settles every owner.
func (m *Manager) ScheduleMonitorOwners(ctx context.Context, ids []string, resume func(context.Context, string)) {
	infos := make([]*Info, 0, len(ids))
	for _, id := range ids {
		// An unreadable owner stays out of the plan, and its own resume reports the error.
		if info, err := m.StoredStatus(ctx, id); err == nil {
			infos = append(infos, info)
		}
	}
	items := planMonitorOwnerResumes(infos)
	planned := make(map[string]struct{}, len(items))
	for _, item := range items {
		planned[item.id] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := planned[id]; !ok {
			resume(ctx, id)
		}
	}
	var settled sync.Map
	if err := runRestartResumes(ctx, items, restartResumeConcurrency, func(ctx context.Context, id string) {
		settled.Store(id, struct{}{})
		resume(ctx, id)
	}); err == nil {
		return
	}
	for _, item := range items {
		if _, ok := settled.Load(item.id); !ok {
			resume(ctx, item.id)
		}
	}
}

// planMonitorOwnerResumes extends the restart plan: a child can resume a stopped parent that owns no
// monitor, so the children of such a parent keep their serial order.
func planMonitorOwnerResumes(infos []*Info) []restartResumeItem {
	items := planRestartResumes(infos)
	parents := make(map[string]string, len(infos))
	for _, info := range infos {
		if info != nil {
			parents[info.ID] = restartResumeParent(info)
		}
	}
	planned := make(map[string]struct{}, len(items))
	for _, item := range items {
		planned[item.id] = struct{}{}
	}
	lastChild := make(map[string]int)
	for index := range items {
		parent := parents[items[index].id]
		if _, ok := planned[parent]; ok || parent == "" {
			continue
		}
		if previous, ok := lastChild[parent]; ok && !slices.Contains(items[index].after, previous) {
			items[index].after = append(items[index].after, previous)
		}
		lastChild[parent] = index
	}
	return items
}
