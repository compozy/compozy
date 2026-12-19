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
		story: locale.text("Delivery starts after the parts are combined and reviewed."),
	}
	if s.Run.Plan == planProposed || (s.Run.PR < 1 && s.Run.Delivery == "" && len(s.Run.Journeys) == 0) {
		return result
	}
	headReady := total > 0 && landed == total &&
		s.Git.Available && s.Git.Head != "" && s.Run.DeliveryHead == s.Git.Head &&
		len(s.Git.Conflicts) == 0 && !openCheckpointOverlap(&s.Run) && !hasOutstandingWork(&s.Run)
	if s.PR.State == "" {
		result.state, result.story = deliveryNoForge, locale.text("Pull request status is unavailable.")
		if headReady && s.Run.Delivery == localDeliveryReady && s.Run.PR == 0 {
			result.ready, result.progress = true, 0.85
			result.story = locale.text(
				"Local checks and product journeys passed. Ready for you to merge the local branch.",
			)
		}
		if len(s.Run.Journeys) > 0 && s.Run.PR == 0 && !result.ready {
			result.state, result.story = deliveryQAInProgress, locale.text(
				"The conductor is verifying the product journeys.",
			)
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
	result.link = httpsLink(fmt.Sprintf(locale.text("Open #%d"), s.Run.PR), s.PR.URL)
	result.progress = 0.5
	if s.PR.State == "MERGED" {
		result.state, result.progress = deliveryMerged, 1
		result.story = fmt.Sprintf(locale.text("Pull request #%d was merged. No further action is needed."), s.Run.PR)
	}
	if s.PR.State == "CLOSED" {
		result.state, result.story = deliveryClosed, locale.text("The pull request is closed.")
	}
	result.readForge(s.PR)
	if result.state != deliveryNotStarted {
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
		result.story = locale.text("The latest combined changes have not reached the pull request.")
	case checkFailed:
		result.state, result.story = deliveryCIRed, locale.text("A check failed. The conductor is handling it.")
	case checksPending:
		result.state, result.story = deliveryChecksRunning, locale.text("Checks are running on the pull request.")
	case botsPending || s.PR.ReviewDecision == "CHANGES_REQUESTED":
		result.state, result.story = deliveryReviewBotsPending, locale.text("The pull request is waiting for review.")
	case qaPending:
		result.state, result.story = deliveryQAInProgress, locale.text(
			"The conductor is verifying the product journeys.",
		)
	case headReady && s.PR.State == forgeOpen && s.Run.Delivery == forgeDeliveryReady && !s.PR.IsDraft:
		result.state, result.story = "ready-to-merge", locale.text("The pull request is ready for you to merge.")
		result.progress, result.ready = 0.9, true
	case s.PR.ReviewDecision == "REVIEW_REQUIRED":
		result.state, result.story = deliveryReviewBotsPending, locale.text("The pull request is waiting for review.")
	default:
		result.state, result.story = deliveryVerifying, locale.text(
			"The conductor is verifying the work before handoff.",
		)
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

func (m *panelModel) deliveryBlocks() (string, []contracts.PanelBlock) {
	d := m.delivery
	to := contracts.PanelStop{Code: m.locale.text("Main branch"), Label: m.locale.text("Local merge")}
	badge, status := m.locale.text("Waiting"), waiting
	if m.source.Run.PR > 0 {
		to = contracts.PanelStop{
			Code:  fmt.Sprintf("Pull request #%d", m.source.Run.PR),
			Label: m.locale.text("Waiting for merge"),
		}
	}
	switch d.state {
	case deliveryMerged:
		badge, status = m.locale.text("Merged"), done
		to = contracts.PanelStop{Code: m.locale.text("Main"), Label: m.locale.text("Merged")}
	case deliveryCIRed, deliveryClosed:
		badge, status = m.locale.text("Check failed"), failed
		if d.state == deliveryClosed {
			badge = m.locale.text("Closed")
		}
	case deliveryChecksRunning, deliveryReviewBotsPending, deliveryQAInProgress,
		deliveryVerifying, deliveryAwaitingPush:
		badge, status = m.locale.text("In progress"), running
	case deliveryNoForge:
		badge = m.locale.text("Forge unavailable")
	}
	if d.ready {
		badge, status = m.locale.text("Ready to merge"), waiting
	}
	transit := panel.RunTransit(contracts.PanelBlock{
		Title:    m.locale.text("Merge readiness"),
		Subtitle: m.locale.text(mergeHelp),
		To:       &to,
		From: &contracts.PanelStop{
			Code:  m.locale.text("Combined work"),
			Label: fmt.Sprintf(m.locale.countText("%d parts landed", m.landed, "%d parte integrada"), m.landed),
		},
		Progress: &d.progress,
		Status:   status,
		Badge:    badge,
		Link:     d.link,
	}, panel.Progress(contracts.PanelBlock{
		Title: m.locale.text(deliveryLabel), Label: badge, Total: 1,
		Segments: []contracts.PanelSegment{{Value: d.progress, Label: badge, Tone: neutralTone}},
	}))
	blocks := []contracts.PanelBlock{transit}
	if d.ready {
		blocks = append(blocks, m.mergeNeeds())
	}
	blocks = append(blocks, m.noticeFor(deliveryTab)...)
	if len(d.checks) > 0 {
		blocks = append(
			blocks,
			panel.Checks(contracts.PanelBlock{
				Title: m.locale.text(
					"Automated checks",
				),
				Subtitle: m.locale.text(checksHelp),
				Summary:  m.locale.checkSummary(d.checks, "passed"),
				Items:    d.checks,
			}, m.locale.checkList(m.locale.text("Automated checks"), d.checks)),
		)
	} else if m.source.Run.PR > 0 || m.source.Run.Delivery != localDeliveryReady {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{Title: m.locale.text("No checks yet")}))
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
	}{{m.locale.text("Product journeys"), m.locale.text(journeysHelp), "verified", journeys}, {m.locale.text("Automated reviews"), m.locale.text(botsHelp), "approved", d.bots}} {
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
	result := locale.text(word)
	if locale == "pt-BR" && len(items) == 1 {
		result = strings.TrimSuffix(result, "s")
	}
	summary := fmt.Sprintf(locale.text("%d of %d %s"), passed, len(items), result)
	if failures > 0 {
		summary += fmt.Sprintf(locale.text(" · %d failed"), failures)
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
	body := m.locale.text("Every part landed and the pull request is on the main branch.")
	if len(m.delivery.checks) > 0 {
		body = m.locale.text("Automated checks: ") + m.locale.checkSummary(m.delivery.checks, "passed") + "."
	}
	return panel.Section(contracts.PanelBlock{
		Tone: successTone, Status: done, Label: m.locale.text("Shipped"),
		Subtitle: fmt.Sprintf(m.locale.text("Merged pull request #%d"), m.source.Run.PR),
		Blocks:   []contracts.PanelBlock{textBlock(body), tabLink(deliveryTab, m.locale.text("View delivery"))},
	})
}
