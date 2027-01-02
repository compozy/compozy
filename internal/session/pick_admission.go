package session

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

type PickAdmission interface {
	AdmitAutoPick(ctx context.Context, reportID string, index int) error
	AdmitPickCorrection(ctx context.Context, reportID string, index int, check store.DeliveryCheck) error
}

type PickAdmissionFactory func(sessionID, entryID string) PickAdmission

func (m *Manager) SetPickAdmission(factory PickAdmissionFactory) { m.pickAdmission.Store(&factory) }

var errPickLookup = errors.New("session: cannot read the automatic pick")

func (m *Manager) admitAutoPick(ctx context.Context, req *promptRequest) error {
	meta := req.meta.Synthetic
	if meta == nil || meta.Kind != "auto_accept" || req.humanIngress || req.turnSource != TurnSourceSynthetic {
		return nil
	}
	return m.admitPick(ctx, req, req.messageID, nil)
}

func (m *Manager) admitPick(
	ctx context.Context, req *promptRequest, messageID string, check *store.DeliveryCheck,
) error {
	factory := m.pickAdmission.Load()
	id, ok := strings.CutPrefix(messageID, pickMessagePrefix)
	report, raw, found := strings.CutLast(id, ":")
	index, err := strconv.Atoi(raw)
	if !ok || !found || report == "" || index < 0 || err != nil || req.queueEntryID == "" {
		return agentinstance.ErrScopeMismatch
	}
	if factory == nil {
		return errPickLookup
	}
	gate := (*factory)(req.target, req.queueEntryID)
	if check == nil {
		err = gate.AdmitAutoPick(ctx, report, index)
	} else {
		err = gate.AdmitPickCorrection(ctx, report, index, *check)
	}
	if err != nil && !errors.Is(err, agentinstance.ErrAutoPickRefused) {
		return errors.Join(errPickLookup, err)
	}
	return err
}

func (m *Manager) handleAutoPickError(s *Session, target string, entry *queuedInput, cause error) bool {
	if errors.Is(cause, agentinstance.ErrAutoPickRefused) {
		if blocked, ok := errors.AsType[*store.DailyBudgetTurnBlockedError](cause); ok {
			m.applyQueuedInputInstancePause(m.fallbackLifecycleContext(), s, blocked.PausedInstance)
		}
		m.queuedTurnLinks.forget(*entry)
		m.startNextQueuedInputPrompt(target)
		return true
	}
	if !errors.Is(cause, errPickLookup) {
		return false
	}
	m.releaseQueuedInput(s, target, entry.id, entry.attemptCount)
	m.scheduleQueuedInputReselect(target)
	return true
}
