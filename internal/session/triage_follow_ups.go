package session

import (
	"slices"

	"github.com/compozy/compozy/internal/heartbeat"
)

func followUpPromptTarget(target *heartbeat.CheckTarget) *heartbeat.CheckTarget {
	if target.FollowUpReads == nil {
		return target
	}
	copy := *target
	copy.RequiredReads = append(slices.Clone(target.RequiredReads), target.FollowUpReads.Rules...)
	return &copy
}

func (m *Manager) FollowUpReads(id string) *heartbeat.FollowUpReads {
	value, _ := m.followUpReads.Load(id)
	reads, _ := value.(*heartbeat.FollowUpReads)
	return reads
}
func (m *Manager) bindFollowUpReads(id string, reads *heartbeat.FollowUpReads) func() {
	if reads == nil || len(reads.Rules) == 0 {
		return func() {}
	}
	m.followUpReads.Store(id, reads)
	return func() { m.followUpReads.Delete(id) }
}
