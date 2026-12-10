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
)

const forgeCheckCancelled = "CANCELLED" //nolint:misspell // GitHub's GraphQL enum spelling.

type deliveryView struct {
	state, story string
	ready        bool
	progress     float64
	link         *contracts.PanelLink
	checks, bots []contracts.PanelItem
}

func assessDelivery(s *snapshot, landed, total int) deliveryView {
	result := deliveryView{
		state: deliveryNotStarted,
		story: "Delivery starts after the parts are combined and reviewed.",
	}
	if s.Run.Plan == planProposed || (s.Run.PR < 1 && s.Run.Delivery == "" && len(s.Run.Journeys) == 0) {
		return result
	}
	headReady := total > 0 && landed == total &&
		s.Git.Available && s.Git.Head != "" && s.Run.DeliveryHead == s.Git.Head &&
		len(s.Git.Conflicts) == 0 && !openCheckpointOverlap(&s.Run) && !hasOutstandingWork(&s.Run)
	if s.PR.State == "" {
		result.state, result.story = deliveryNoForge, "Pull request status is unavailable."
		if headReady && s.Run.Delivery == "local-ready" && s.Run.PR == 0 {
			result.ready, result.progress = true, 0.85
			result.story = "Local checks and product journeys passed. Ready for you to merge the local branch."
		}
		if len(s.Run.Journeys) > 0 && s.Run.PR == 0 && !result.ready {
			result.state, result.story = deliveryQAInProgress, "The conductor is verifying the product journeys."
		}
		return result
	}
	return assessForgeDelivery(s, result, headReady)
}

func hasOutstandingWork(run *checkpoint) bool {
	for _, part := range run.Parts {
		if part.State == partBlocked || part.State == failed || partWorkOutstanding(part.State) {
			return true
		}
	}
	return false
}

func assessForgeDelivery(s *snapshot, result deliveryView, headReady bool) deliveryView {
	result.link = httpsLink("Open pull request", s.PR.URL)
	result.progress = 0.5
	if s.PR.State == "MERGED" {
		result.state, result.story, result.progress = deliveryMerged, "The pull request was merged.", 1
	}
	if s.PR.State == "CLOSED" {
		result.state, result.story = deliveryClosed, "The pull request is closed."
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
		result.story = "The latest combined changes have not reached the pull request."
	case checkFailed:
		result.state, result.story = deliveryCIRed, "A check failed. The conductor is handling it."
	case checksPending:
		result.state, result.story = deliveryChecksRunning, "Checks are running on the pull request."
	case botsPending || s.PR.ReviewDecision == "CHANGES_REQUESTED":
		result.state, result.story = deliveryReviewBotsPending, "The pull request is waiting for review."
	case qaPending:
		result.state, result.story = deliveryQAInProgress, "The conductor is verifying the product journeys."
	case headReady && s.Run.Delivery == "ready" && !s.PR.IsDraft:
		result.state, result.story = "ready-to-merge", "The pull request is ready for you to merge."
		result.progress, result.ready = 0.9, true
	case s.PR.ReviewDecision == "REVIEW_REQUIRED":
		result.state, result.story = deliveryReviewBotsPending, "The pull request is waiting for review."
	default:
		result.state, result.story = deliveryVerifying, "The conductor is verifying the work before handoff."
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
		status := checkPassed
		switch review.State {
		case "PENDING":
			status = checkPending
		case "CHANGES_REQUESTED":
			status = failed
		case "DISMISSED":
			status = checkSkipped
		}
		d.bots = append(d.bots, contracts.PanelItem{
			ID: fmt.Sprintf("review-%d", i), Label: clip(review.Author.Login), Status: status,
		})
	}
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
	to := contracts.PanelStop{Code: "Ship", Label: deliveryLabel}
	badge, status := "Waiting", waiting
	if m.source.Run.PR > 0 {
		to = contracts.PanelStop{Code: fmt.Sprintf("#%d", m.source.Run.PR), Label: "Pull request"}
	}
	switch d.state {
	case deliveryMerged:
		badge, status = "Merged", done
		to = contracts.PanelStop{Code: "Main", Label: "Merged"}
	case deliveryCIRed, deliveryClosed:
		badge, status = "Check failed", failed
		if d.state == deliveryClosed {
			badge = "Closed"
		}
	case deliveryChecksRunning, deliveryReviewBotsPending, deliveryQAInProgress,
		deliveryVerifying, deliveryAwaitingPush:
		badge, status = "In progress", running
	case deliveryNoForge:
		badge = "Forge unavailable"
	}
	if d.ready {
		badge, status = "Ready to merge", waiting
	}
	transit := panel.RunTransit(contracts.PanelBlock{
		Title: deliveryLabel, From: &contracts.PanelStop{Code: "Combined", Label: integrationLabel}, To: &to,
		Progress: &d.progress, Status: status, Badge: badge, Link: d.link,
	}, panel.Progress(contracts.PanelBlock{
		Title: deliveryLabel, Label: badge, Total: 1,
		Segments: []contracts.PanelSegment{{Value: d.progress, Label: badge, Tone: neutralTone}},
	}))
	blocks := []contracts.PanelBlock{transit}
	if d.ready {
		blocks = append(blocks, needsInput("Ready for you to merge", d.story))
	}
	if d.state == deliveryCIRed {
		message := "The conductor is handling the failed check."
		if repair, ok := m.latestRepair(shipStage); ok {
			message = repair.Reason
		}
		blocks = append(blocks, panel.Section(contracts.PanelBlock{
			Title: conductorNoticeTitle, Subtitle: "A check failed", Blocks: []contracts.PanelBlock{textBlock(message)},
		}))
	}
	if len(d.checks) > 0 {
		blocks = append(
			blocks,
			panel.Checks(contracts.PanelBlock{Title: "Checks", Items: d.checks}, checkList("Checks", d.checks)),
		)
	} else {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{Title: "No checks available"}))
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
		title string
		items []contracts.PanelItem
	}{{"Product journeys", journeys}, {"Automated reviews", d.bots}} {
		if len(group.items) > 0 {
			blocks = append(
				blocks,
				panel.Checks(
					contracts.PanelBlock{Title: group.title, Items: group.items},
					checkList(group.title, group.items),
				),
			)
		}
	}
	return d.story, blocks
}

func checkList(title string, items []contracts.PanelItem) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, contracts.PanelRow{ID: item.ID, Title: item.Label, Subtitle: statusLabel(item.Status)})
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
