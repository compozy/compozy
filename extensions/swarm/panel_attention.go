package swarm

import (
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const attentionKindSpendLimit = "limit"

type swarmAttention struct {
	count    int
	sessions []string
	items    []contracts.PanelItem
}

func operatorAttention(r statusResult) swarmAttention {
	var a swarmAttention
	if r.State == stateFinished {
		return a
	}
	for _, m := range r.Members {
		a.member(m, r.LeadSessionID)
	}
	if r.Stalled {
		stop := stopPanelAction(r)
		stop.ID += "-stall"
		a.add(contracts.PanelItem{
			ID: "stall", Kind: "stall", Since: r.stalledSince,
			Text: stallNotice, Actions: []contracts.PanelAction{stop},
		})
	}
	if r.State == statePaused && r.PauseCause == spendLimitCause {
		a.add(contracts.PanelItem{
			ID: "spend-limit", Kind: attentionKindSpendLimit, Since: r.spendSince,
			Text: "Spend limit reached. Raise or remove the limit to resume.",
		})
	}
	slices.SortStableFunc(a.items, func(x, y contracts.PanelItem) int {
		return panelTime(x.Since).Compare(panelTime(y.Since))
	})
	return a
}

func (a *swarmAttention) member(m memberSummary, leadSession string) {
	switch m.State {
	case stateAddFailed:
		since := ""
		if m.addStartedMS > 0 {
			since = time.UnixMilli(m.addStartedMS).UTC().Format(time.RFC3339Nano)
		}
		a.add(contracts.PanelItem{
			ID: "add-" + m.Name, Author: m.Name, Kind: "failed_add", Since: since,
			Text:  fmt.Sprintf("Could not add %s. %s", m.Name, addFailure(m.providerError).Error()),
			Spans: []contracts.PanelSpan{{Type: panelSpanSession, ID: leadSession, Text: "Open lead session"}},
		})
	case stateLive:
		if m.SessionID != "" && m.pending > 0 {
			a.sessions = append(a.sessions, m.SessionID)
			a.count += m.pending
		}
		if m.Activity == activityFailed {
			a.add(contracts.PanelItem{
				ID: "failed-" + m.Name, Author: m.Name, Kind: "failed", Since: m.lastTurnAt,
				Text:  fmt.Sprintf("%s failed. Review the session before restarting the turn.", m.Name),
				Spans: []contracts.PanelSpan{{Type: panelSpanSession, ID: m.SessionID, Text: "Open " + m.Name}},
			})
		}
	}
}

func (a *swarmAttention) add(item contracts.PanelItem) {
	a.count++
	a.items = append(a.items, item)
}
