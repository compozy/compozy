package session

import (
	"slices"

	"github.com/compozy/compozy/internal/heartbeat"
)

func followUpPromptTarget(target *heartbeat.CheckTarget) *heartbeat.CheckTarget {
	if target.FollowUpReads == nil {
		return target
	}
	promptTarget := *target
	promptTarget.RequiredReads = append(slices.Clone(target.RequiredReads), target.FollowUpReads.Rules...)
	return &promptTarget
}

func (m *Manager) FollowUpReads(id string) *heartbeat.FollowUpReads {
	value, ok := m.followUpReads.Load(id)
	if !ok {
		return nil
	}
	reads, ok := value.(*heartbeat.FollowUpReads)
	if !ok {
		return nil
	}
	return reads
}

func (m *Manager) bindFollowUpReads(id string, reads *heartbeat.FollowUpReads) func() {
	if reads == nil || len(reads.Rules) == 0 {
		return func() {}
	}
	m.followUpReads.Store(id, reads)
	return func() { m.followUpReads.Delete(id) }
}
