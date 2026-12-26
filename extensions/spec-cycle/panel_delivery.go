package speccycle

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	deliveryNotStarted        = "not-started"
	deliveryQAInProgress      = "qa-in-progress"
	deliveryMerged            = "merged"
	deliveryClosed            = "closed"
	deliveryCIRed             = "ci-red"
	deliveryNoForge           = "no-forge"
	deliveryChecksRunning     = "checks-running"
	deliveryReviewBotsPending = "review-bots-pending"
	deliveryVerifying         = "verifying"
	deliveryAwaitingPush      = "awaiting-push"
	forgeDeliveryReady        = "ready"
	localDeliveryReady        = "local-ready"
)

const forgeCheckCancelled = "CANCELLED" //nolint:misspell // GitHub's GraphQL enum spelling.

type deliveryView struct {
	state, story string
	ready        bool
	progress     float64
	link         *contracts.PanelLink
	checks, bots []contracts.PanelItem
}

func (locale panelLanguage) assessDelivery(s *snapshot, landed, total int) deliveryView {
	result := deliveryView{
		state: deliveryNotStarted,
		story: locale.text("spec_cycle_delivery_after_review"),
	}
	if s.Run.Plan == planProposed || (s.Run.PR < 1 && s.Run.Delivery == "" && len(s.Run.Journeys) == 0) {
		return result
	}
	headReady := total > 0 && landed == total &&
		s.Git.Available && s.Git.Head != "" && s.Run.DeliveryHead == s.Git.Head &&
		len(s.Git.Conflicts) == 0 && !openCheckpointOverlap(&s.Run) && !hasOutstandingWork(&s.Run)
	if s.PR.State == "" {
		result.state, result.story = deliveryNoForge, locale.text("spec_cycle_pr_unavailable")
		if headReady && s.Run.Delivery == localDeliveryReady && s.Run.PR == 0 {
			result.ready, result.progress = true, 0.85
			result.story = locale.text("spec_cycle_local_ready")
		}
		if len(s.Run.Journeys) > 0 && s.Run.PR == 0 && !result.ready {
			result.state, result.story = deliveryQAInProgress, locale.text("spec_cycle_verifying_journeys")
		}
		return result
	}
	return locale.assessForgeDelivery(s, result, headReady)
}

func hasOutstandingWork(run *checkpoint) bool {
	for _, part := range run.Parts {
		if part.State == partBlocked || part.State == failed || partWorkOutstanding(part.State) {
			return true
		}
	}
	return false
}

func (locale panelLanguage) assessForgeDelivery(s *snapshot, result deliveryView, headReady bool) deliveryView {
	result.link = httpsLink(
		locale.format("spec_cycle_open_pr", map[string]any{paramNumber: fmt.Sprint(s.Run.PR)}),
		s.PR.URL,
	)
	result.progress = 0.5
	if s.PR.State == "MERGED" {
		result.state, result.progress = deliveryMerged, 1
		result.story = locale.format("spec_cycle_pr_merged", map[string]any{paramNumber: fmt.Sprint(s.Run.PR)})
	}
	if s.PR.State == "CLOSED" {
		result.state, result.story = deliveryClosed, locale.text("spec_cycle_pr_closed")
	}
	result.readForge(s.PR)
	if result.state != deliveryNotStarted {
		return result
	}
	// Keep the observed checks and reviews visible, but require a live result for the next action.
	if !s.ForgeStaleSince.IsZero() {
		result.state, result.story = deliveryNoForge, locale.text("spec_cycle_pr_unavailable")
		return result
	}
	checkFailed := slices.ContainsFunc(s.PR.StatusCheckRollup, func(check forgeCheck) bool {
		return checkStatus(check) == failed
	})
	checksPending := slices.ContainsFunc(s.PR.StatusCheckRollup, func(check forgeCheck) bool {
		status := checkStatus(check)
		return status == checkPending || status == running
	})
	botsPending := slices.ContainsFunc(result.bots, func(i contracts.PanelItem) bool {
		return i.Status == checkPending || i.Status == failed
	})
	qaPending := slices.ContainsFunc(
		s.Run.Journeys,
		func(j milestone) bool { return j.State != checkPassed && j.State != checkSkipped },
	)
	switch {
	case s.Git.Head != "" && s.PR.HeadRefOid != s.Git.Head:
		result.state = deliveryAwaitingPush
		result.story = locale.text("spec_cycle_pr_behind")
	case checkFailed:
		result.state, result.story = deliveryCIRed, locale.text("spec_cycle_conductor_fixing")
	case checksPending:
		result.state, result.story = deliveryChecksRunning, locale.text("spec_cycle_checks_running")
	case botsPending || s.PR.ReviewDecision == "CHANGES_REQUESTED":
		result.state, result.story = deliveryReviewBotsPending, locale.text("spec_cycle_pr_waiting_review")
	case qaPending:
		result.state, result.story = deliveryQAInProgress, locale.text("spec_cycle_verifying_journeys")
	case headReady && s.PR.State == forgeOpen && s.Run.Delivery == forgeDeliveryReady && !s.PR.IsDraft:
		result.state, result.story = "ready-to-merge", locale.text("spec_cycle_pr_ready")
		result.progress, result.ready = 0.9, true
	case s.PR.ReviewDecision == "REVIEW_REQUIRED":
		result.state, result.story = deliveryReviewBotsPending, locale.text("spec_cycle_pr_waiting_review")
	default:
		result.state, result.story = deliveryVerifying, locale.text("spec_cycle_verifying_work")
	}
	return result
}

func (d *deliveryView) readForge(pr forgePR) {
	checks := pr.StatusCheckRollup[:min(len(pr.StatusCheckRollup), 120)]
	var earliest int64
	for _, check := range checks {
		if !check.StartedAt.IsZero() && (earliest == 0 || check.StartedAt.UnixMilli() < earliest) {
			earliest = check.StartedAt.UnixMilli()
		}
	}
	for i, check := range checks {
		label := clip(cmp.Or(check.Name, check.Context))
		if label == "" {
			continue
		}
		item := contracts.PanelItem{
			ID: fmt.Sprintf("check-%d", i), Label: label, Status: checkStatus(check),
			Detail: clip(check.WorkflowName),
		}
		if !check.StartedAt.IsZero() {
			item.StartMS = new(max(0, check.StartedAt.UnixMilli()-earliest))
			if !check.CompletedAt.Before(check.StartedAt) {
				item.DurationMS = new(check.CompletedAt.Sub(check.StartedAt).Milliseconds())
			}
		}
		d.checks = append(d.checks, item)
	}
	for i, review := range pr.LatestReviews {
		if len(d.bots) >= maxParts {
			break
		}
		if review.Author.Login == "" || !review.Author.IsBot && !strings.HasSuffix(review.Author.Login, "[bot]") {
			continue
		}
		status := checkSkipped
		switch review.State {
		case "APPROVED":
			status = checkPassed
		case "PENDING":
			status = checkPending
		case "CHANGES_REQUESTED":
			status = failed
		}
		d.bots = append(d.bots, contracts.PanelItem{
			ID: fmt.Sprintf("review-%d", i), Label: clip(botName(review.Author.Login)), Status: status,
		})
	}
}

// botName reads a review bot login as its product name: `coderabbitai[bot]` is CodeRabbit.
func botName(login string) string {
	name := strings.TrimSuffix(login, "[bot]")
	if known, ok := map[string]string{
		"coderabbitai": "CodeRabbit", "greptile-apps": "Greptile", "copilot-pull-request-reviewer": "Copilot",
	}[name]; ok {
		return known
	}
	return name
}

func checkStatus(check forgeCheck) string {
	switch cmp.Or(check.Conclusion, check.State, check.Status) {
	case "SUCCESS":
		return checkPassed
	case "FAILURE", "ERROR", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE", forgeCheckCancelled:
		return failed
	case "SKIPPED", "NEUTRAL":
		return checkSkipped
	case "IN_PROGRESS":
		return running
	default:
		return checkPending
	}
}

func (m *panelModel) deliveryTransit() contracts.PanelBlock {
	d := m.delivery
	to := contracts.PanelStop{
		Code:  m.locale.text("spec_cycle_main_branch"),
		Label: m.locale.text("spec_cycle_local_merge"),
	}
	badge, status := m.locale.text("spec_cycle_waiting"), waiting
	if m.source.Run.PR > 0 {
		to = contracts.PanelStop{
			Code:  fmt.Sprintf("Pull request #%d", m.source.Run.PR),
			Label: m.locale.text("spec_cycle_waiting_merge"),
		}
	}
	switch d.state {
	case deliveryMerged:
		badge, status = m.locale.text("spec_cycle_merged"), done
		to = contracts.PanelStop{Code: m.locale.text("spec_cycle_main"), Label: m.locale.text("spec_cycle_merged")}
	case deliveryCIRed, deliveryClosed:
		badge, status = m.locale.text("spec_cycle_check_failed"), failed
		if d.state == deliveryClosed {
			badge = m.locale.text("spec_cycle_closed")
		}
	case deliveryChecksRunning, deliveryReviewBotsPending, deliveryQAInProgress,
		deliveryVerifying, deliveryAwaitingPush:
		badge, status = m.locale.text("spec_cycle_in_progress"), running
	case deliveryNoForge:
		badge = m.locale.text("spec_cycle_forge_unavailable")
	}
	if d.ready {
		badge, status = m.locale.text("spec_cycle_ready_merge"), waiting
	}
	subtitle := m.locale.text("spec_cycle_merge_help")
	if !m.source.ForgeStaleSince.IsZero() {
		subtitle = m.forgeAge()
	}
	return panel.RunTransit(contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_merge_readiness"),
		Subtitle: subtitle,
		To:       &to,
		From: &contracts.PanelStop{
			Code: m.locale.text("spec_cycle_combined_work"),
			Label: m.locale.format(
				m.locale.plural("spec_cycle_parts_landed", m.landed),
				map[string]any{paramCount: m.landed},
			),
		},
		Progress: &d.progress,
		Status:   status,
		Badge:    badge,
		Link:     d.link,
	}, panel.Progress(contracts.PanelBlock{
		Title: m.locale.text("spec_cycle_delivery_label"), Label: badge, Total: 1,
		Segments: []contracts.PanelSegment{{Value: d.progress, Label: badge, Tone: neutralTone}},
	}))
}

func (m *panelModel) deliveryBlocks() (string, []contracts.PanelBlock) {
	d := m.delivery
	blocks := []contracts.PanelBlock{m.deliveryTransit()}
	if d.ready {
		blocks = append(blocks, m.mergeNeeds())
	}
	blocks = append(blocks, m.noticeFor(deliveryTab)...)
	if len(d.checks) > 0 {
		blocks = append(
			blocks,
			panel.Checks(contracts.PanelBlock{
				Title:    m.locale.text("spec_cycle_checks"),
				Subtitle: m.locale.text("spec_cycle_checks_help"),
				Summary:  m.locale.checkSummary(d.checks, "spec_cycle_passed_status"),
				Items:    d.checks,
			}, m.locale.checkList(m.locale.text("spec_cycle_checks"), d.checks)),
		)
	} else if m.source.Run.PR > 0 || m.source.Run.Delivery != localDeliveryReady {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{Title: m.locale.text("spec_cycle_no_checks")}))
	}
	var journeys []contracts.PanelItem
	for i, journey := range m.source.Run.Journeys {
		if journey.Label != "" {
			journeys = append(
				journeys,
				contracts.PanelItem{ID: fmt.Sprintf("journey-%d", i), Label: journey.Label, Status: journey.State},
			)
		}
	}
	for _, group := range []struct {
		title, help, word string
		items             []contracts.PanelItem
	}{
		{
			m.locale.text("spec_cycle_journeys"), m.locale.text("spec_cycle_journeys_help"),
			"spec_cycle_verified_status", journeys,
		},
		{
			m.locale.text("spec_cycle_reviews"), m.locale.text("spec_cycle_bots_help"),
			"spec_cycle_approved_status", d.bots,
		},
	} {
		if len(group.items) > 0 {
			blocks = append(
				blocks,
				panel.Checks(
					contracts.PanelBlock{
						Title:    group.title,
						Subtitle: group.help,
						Summary:  m.locale.checkSummary(group.items, group.word),
						Items:    group.items,
					},
					m.locale.checkList(group.title, group.items),
				),
			)
		}
	}
	return d.story, blocks
}

// checkSummary counts the passed items, and the failed ones when any failed.
func (locale panelLanguage) checkSummary(items []contracts.PanelItem, word string) string {
	var passed, failures int
	for _, item := range items {
		switch item.Status {
		case checkPassed:
			passed++
		case failed:
			failures++
		}
	}
	result := locale.text(locale.plural(word, len(items)))
	summary := locale.format(
		"spec_cycle_check_summary",
		map[string]any{"passed": passed, paramTotal: len(items), "result": result},
	)
	if failures > 0 {
		summary += locale.format("spec_cycle_failure_count", map[string]any{paramCount: failures})
	}
	return summary
}

func (locale panelLanguage) checkList(title string, items []contracts.PanelItem) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(items))
	for _, item := range items {
		rows = append(
			rows,
			contracts.PanelRow{ID: item.ID, Title: item.Label, Subtitle: locale.statusLabel(item.Status)},
		)
	}
	return listBlock(title, rows)
}

func (m *panelModel) latestRepair(stage string) (repair, bool) {
	for _, item := range slices.Backward(m.source.Run.Repairs) {
		if item.From == stage {
			return item, true
		}
	}
	return repair{}, false
}

// mergedCard closes the Overview with the merged pull request and what verified it.
func (m *panelModel) mergedCard() contracts.PanelBlock {
	if m.delivery.state != deliveryMerged {
		return contracts.PanelBlock{}
	}
	body := m.locale.text("spec_cycle_shipped_summary")
	if len(m.delivery.checks) > 0 {
		body = m.locale.format(
			"spec_cycle_checks_summary",
			map[string]any{summaryKey: m.locale.checkSummary(m.delivery.checks, "spec_cycle_passed_status")},
		)
	}
	return panel.Section(contracts.PanelBlock{
		Tone:     successTone,
		Status:   done,
		Label:    m.locale.text("spec_cycle_shipped"),
		Subtitle: m.locale.format("spec_cycle_merged_pr", map[string]any{paramNumber: fmt.Sprint(m.source.Run.PR)}),
		Blocks: []contracts.PanelBlock{
			textBlock(body),
			tabLink(deliveryTab, m.locale.text("spec_cycle_view_delivery")),
		},
	})
}
