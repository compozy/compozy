package speccycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestSpecCyclePanelStates(t *testing.T) {
	t.Parallel()
	t.Run("Should label cached pull request facts with their last successful read", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		source.ForgeStaleSince = time.Date(2026, 5, 4, 2, 30, 0, 0, time.UTC)
		for locale, message := range map[panelLanguage]string{"en": "Last read at", "pt-BR": "Última leitura em"} {
			model := locale.derive(&source)
			for _, label := range []string{model.header().Subtitle, model.deliveryTransit().Subtitle} {
				if !strings.Contains(label, message+" 2026-05-04 02:30 UTC") {
					t.Fatalf("stale %s label = %q", locale, label)
				}
			}
		}
	})
	t.Run("Should withhold merge instructions until GitHub confirms the cached checks", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		setReadyDelivery(&source)
		bot := forgeReview{State: "APPROVED"}
		bot.Author.Login = "greptile-apps[bot]"
		source.PR.LatestReviews = []forgeReview{bot}
		entry := forgeEntry{pr: source.PR, readAt: time.Now(), failures: 1}
		source.setForge(entry)
		tree, badge := buildPanel(&source, "", 0)
		raw, err := json.Marshal(tree)
		if err != nil {
			t.Fatal(err)
		}
		if badge != 0 || tree.Header.State.Word != "Shipping" ||
			strings.Contains(string(raw), "Ready to merge") || strings.Contains(string(raw), "ready for you to merge") {
			t.Fatalf("stale merge prompt or badge %d in panel %s", badge, raw)
		}
		if !strings.Contains(string(raw), `"label":"Verify"`) || !strings.Contains(string(raw), `"label":"Greptile"`) {
			t.Fatal("cached check or review is missing")
		}

		entry.failures = 0
		source.setForge(entry)
		tree, badge = buildPanel(&source, "", 0)
		if badge != 1 || tree.Header.State.Word != "Ready to merge" {
			t.Fatalf("refreshed phase = %q, badge = %d", tree.Header.State.Word, badge)
		}
	})
	t.Run("Should translate panel labels without changing stage IDs or user titles", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		source.Title = "Review"
		english, _ := buildPanel(&source, "", 0)
		model := panelLanguage("pt-BR").derive(&source)
		translated, _ := model.tree("", 0, nil)
		if english.Tabs[0].Title != "Overview" || translated.Tabs[0].Title != "Visão geral" {
			t.Fatalf("tab titles = %q and %q", english.Tabs[0].Title, translated.Tabs[0].Title)
		}
		if translated.Header.Title != "Review" || translated.Tabs[0].ID != english.Tabs[0].ID {
			t.Fatal("translation changed a user title or tab ID")
		}
		track := model.stageTrack()
		if len(track.Stages) == 0 || track.Stages[0].ID != "spec" || track.Stages[0].Label != "Especificação" {
			t.Fatalf("unexpected stages: %+v", track.Stages)
		}
	})
	t.Run("Should capitalize a Unicode build layer without corrupting its label", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		source.Plan[0].Layer = "équipe"
		tree, _ := buildPanel(&source, "", 0)
		path := panelTestBlock(t, &tree, "overview", "critical_path")
		if !slices.ContainsFunc(path.Lanes, func(lane contracts.PanelNode) bool { return lane.Title == "Équipe" }) {
			t.Fatalf("critical path lanes = %+v", path.Lanes)
		}
	})

	t.Run("Should report incomplete reviewer findings without declaring the review clean", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		var findings strings.Builder
		if _, err := findings.WriteString("# Blockers\n"); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= maxParts; i++ {
			if _, err := fmt.Fprintf(&findings, "## B%d [verified]: Repaired finding\n", i); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := findings.WriteString("## Open: Still needs a fix\n"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "review.md"), []byte(findings.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		source := samplePanelSnapshot()
		source.Attachment.Root, source.Attachment.SpecDir = root, root
		source.Run.Reviewers = []reviewerRun{{Session: "sess-review", State: reviewerComplete, Path: "review.md"}}
		source.readSpecAndFindings(t.Context())
		model := derivePanel(&source)
		story, blocks := model.review()
		if !source.FindingsIncomplete || len(source.Findings) != maxParts || !strings.Contains(story, "incomplete") {
			t.Fatalf("findings count = %d, partial = %v, story = %q", len(source.Findings), source.Partial, story)
		}
		if repair := blocks[0].Stages[1]; repair.Meta != "" || repair.Status != queued {
			t.Fatalf("repair stage = %+v, want unresolved status", repair)
		}
	})

	t.Run("Should distinguish open findings from dispatched repairs", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		source.Findings, _ = parseFindings("# Blockers\n## B1: Duplicate export", "sess-review")
		model := derivePanel(&source)
		if got := model.reviewNotice(model.openBlockers()).summary; !strings.Contains(got, "needs a fix") {
			t.Fatalf("new finding notice = %q", got)
		}
		source.Findings[0].value.Disposition = findingSentBack
		if got := model.reviewNotice(model.openBlockers()).summary; !strings.Contains(got, "sent it back") {
			t.Fatalf("dispatched finding notice = %q", got)
		}
		local := panelLanguage("pt-BR").derive(&source)
		if got := local.reviewNotice(
			local.openBlockers(),
		).summary; !strings.Contains(
			got,
			"devolveu o item para correção",
		) {
			t.Fatalf("Portuguese repair notice = %q", got)
		}
		if got := local.locale.findingLabel(findingSentBack); got != "devolvido" {
			t.Fatalf("Portuguese finding status = %q", got)
		}
	})

	t.Run("Should honor a canceled offline render", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := RenderPanelOffline(ctx, root, root, OfflineFacts{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("offline render error = %v, want context cancellation", err)
		}
	})

	t.Run("Should keep sessions skipped after cancellation as missing usage", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		source := samplePanelSnapshot()
		source.Run.Parts = map[string]partRun{"S1": {Session: "sess-one"}, "S2": {Session: "sess-two"}}
		(&provider{}).readSessions(ctx, nil, &source, &snapshotCache{})
		if len(source.Sessions) != 3 || source.Sessions["sess-two"].Available ||
			!slices.Contains(source.Partial, "Session activity") {
			t.Fatalf("sessions after a canceled read = %+v, partial = %v", source.Sessions, source.Partial)
		}
	})

	t.Run("Should show short build plan labels alongside the full scopes", func(t *testing.T) {
		t.Parallel()
		data, err := os.ReadFile("testdata/panel-sample/billing-export/_slices.md")
		if err != nil {
			t.Fatal(err)
		}
		source := samplePanelSnapshot()
		source.Plan, source.PlanComplete = parsePlan(string(data))
		tree, _ := buildPanel(&source, "", 0)
		dag := panelTestBlock(t, &tree, partsTab, "dag")
		path := panelTestBlock(t, &tree, "overview", "critical_path")
		want := []string{
			"Export job schema", "Streaming CSV", "Audit ledger event", "HTTP export", "Async export queue",
			"Export dialog", "Export history", "Billing settings", "CLI reference",
		}
		if !source.PlanComplete || len(dag.Nodes) != len(want) || len(path.Spans) != len(want) {
			t.Fatalf("sample plan complete = %t, DAG nodes = %d, path spans = %d", source.PlanComplete,
				len(dag.Nodes), len(path.Spans))
		}
		for i, short := range want {
			part, node, span := source.Plan[i], dag.Nodes[i], path.Spans[i]
			if node.ID != part.ID || node.Title != part.Title || node.ShortLabel != short {
				t.Errorf(
					"DAG node for %s = %+v, want full scope %q and short label %q",
					part.ID,
					node,
					part.Title,
					short,
				)
			}
			if span.ID != part.ID || span.Label != part.Title || span.ShortLabel != short {
				t.Errorf(
					"path span for %s = %+v, want full scope %q and short label %q",
					part.ID,
					span,
					part.Title,
					short,
				)
			}
		}
		for _, lane := range path.Lanes {
			if lane.ShortLabel != lane.Title || lane.ShortLabel == "" {
				t.Errorf("path lane = %+v, want its layer name as the short label", lane)
			}
		}
		assertDaemonPanelRead(t, &tree, false)
	})

	for _, test := range []struct {
		name               string
		setup              func(*snapshot)
		phase, block, text string
		badge              int
		// badgeTab is the one tab that counts open items for the operator, with badgeTab count.
		badgeTab string
		tabCount int
	}{
		{
			name: "Should show attaching state", setup: func(s *snapshot) { *s = snapshot{} },
			phase: "Starting", block: "stage_track", text: "Waiting for the conductor to attach",
		},
		{
			name: "Should show authoring state", setup: func(s *snapshot) { s.Plan, s.PlanComplete = nil, false },
			phase: "Planning", block: "stage_track", text: "writing the spec",
		},
		{
			name: "Should show proposed plan as an operator stop", setup: func(s *snapshot) { s.Run.Plan = "proposed" },
			phase: "Waiting on you", block: "dag", text: "Review the build plan", badge: 1,
		},
		{
			name: "Should show build without intervention", setup: func(*snapshot) {},
			phase: "Building", block: "critical_path", text: "being built",
		},
		{name: "Should show a child decision as an operator stop", setup: func(s *snapshot) {
			s.Run.Parts["S2"] = partRun{Session: "sess-part", State: "blocked", Reason: "Choose the export format."}
		}, phase: "Waiting on you", block: "dag", text: "Choose the export format.", badge: 1},
		{name: "Should show a terminal builder failure without intervention", setup: func(s *snapshot) {
			s.Run.Parts["S2"] = partRun{State: failed}
		}, phase: "Stopped", block: "stage_track", text: "Work stopped"},
		{name: "Should display conflict ranges as conductor work", setup: func(s *snapshot) {
			s.Git.Conflicts = []string{"export.go"}
			s.Run.Overlaps = []overlap{{Path: "export.go", Part: "S2", State: "open", First: 4, Last: 8}}
		}, phase: "Combining", block: "conflict_matrix", text: "Handled by conductor"},
		{name: "Should display review findings as conductor work", setup: func(s *snapshot) {
			s.Run.Reviewers = []reviewerRun{{Session: "sess-review", State: running}}
			s.Findings, _ = parseFindings("# Blockers\n## B1: Duplicate export", "sess-review")
		}, phase: "Reviewing", block: "findings", text: "Duplicate export", badgeTab: reviewTab, tabCount: 1},
		{name: "Should show a failed check without an operator stop", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.StatusCheckRollup[0].Conclusion = "FAILURE"
		}, phase: "A check failed", block: "checks", text: "Verify failed", badgeTab: deliveryTab, tabCount: 1},
		{name: "Should show checks in progress", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.StatusCheckRollup[0].Conclusion, s.PR.StatusCheckRollup[0].Status = "", "IN_PROGRESS"
		}, phase: "Shipping", block: "checks", text: "Checks are running"},
		{
			name: "Should show merge authorization only for verified current work", setup: setReadyDelivery,
			phase: "Ready to merge", block: "run_transit", text: "Pull request #418 is ready for you to merge", badge: 1,
		},
		{name: "Should expose the merge stop when human review is required", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.ReviewDecision = "REVIEW_REQUIRED"
		}, phase: "Ready to merge", block: "run_transit", text: "Pull request #418 is ready for you to merge", badge: 1},
		{name: "Should keep a sent back landing blocked", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Parts["S2"] = partRun{State: partBlocked, Reason: "Choose the export format."}
		}, phase: "Waiting on you", block: "branch_graph", text: "Choose the export format.", badge: 1},
		{name: "Should keep merge authorization during partial plan parsing", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PlanComplete = false
		}, phase: "Ready to merge", block: "run_transit", text: "Pull request #418 is ready for you to merge", badge: 1},
		{name: "Should keep merge authorization paused during outstanding repairs", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Parts["S2"] = partRun{State: partRepairing}
		}, phase: "Shipping", block: "run_transit", text: "verifying the work"},
		{name: "Should clear merge attention when the integration head changes", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Git.Head = "new-head"
		}, phase: "Shipping", block: "run_transit", text: "have not reached the pull request"},
		{name: "Should leave requested changes with the conductor", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.ReviewDecision = "CHANGES_REQUESTED"
		}, phase: "Shipping", block: "run_transit", text: "waiting for review"},
		{name: "Should leave pending bots with the conductor", setup: func(s *snapshot) {
			setReadyDelivery(s)
			bot := forgeReview{State: "PENDING"}
			bot.Author.Login = "reviewer[bot]"
			s.PR.LatestReviews = []forgeReview{bot}
		}, phase: "Shipping", block: "checks", text: "Automated reviews"},
		{name: "Should show ongoing verification of product journeys", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Journeys = []milestone{{Label: "Download an export", State: checkPending}}
		}, phase: "Shipping", block: "checks", text: "verifying the product journeys"},
		{name: "Should show a closed pull request without attention", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.State = "CLOSED"
		}, phase: "Shipping", block: "run_transit", text: "The pull request is closed"},
		{name: "Should show a merged run without attention", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.State = "MERGED"
			s.Run.Reviewers = []reviewerRun{{Session: "sess-review", State: "complete"}}
		}, phase: "Shipped", block: "run_transit", text: "Merged pull request #418"},
		{name: "Should name review bots by their product", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.State = "MERGED"
			review := forgeReview{State: "APPROVED"}
			review.Author.Login, review.Author.IsBot = "coderabbitai[bot]", true
			s.PR.LatestReviews = []forgeReview{review}
		}, phase: "Shipped", block: "checks", text: `"label":"CodeRabbit"`},
		{name: "Should count only approved bot reviews as approvals", setup: func(s *snapshot) {
			setReadyDelivery(s)
			approved := forgeReview{State: "APPROVED"}
			approved.Author.Login = "greptile-apps[bot]"
			commented := forgeReview{State: "COMMENTED"}
			commented.Author.Login = "coderabbitai[bot]"
			s.PR.LatestReviews = []forgeReview{approved, commented}
		}, phase: "Ready to merge", block: "checks", text: "1 of 2 approved", badge: 1},
		{name: "Should show no forge without inferring readiness", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR = forgePR{}
		}, phase: "Shipping", block: "run_transit", text: "Pull request status is unavailable"},
		{name: "Should show local merge authorization from a verified branch", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.PR, s.Run.Delivery, s.PR = 0, localDeliveryReady, forgePR{}
		}, phase: "Ready to merge", block: "run_transit", text: "Local branch is ready for you to merge", badge: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			source := samplePanelSnapshot()
			test.setup(&source)
			tree, badge := buildPanel(&source, "", 0)
			if badge != test.badge || tree.Header.State.Word != test.phase || len(tree.Tabs) != len(tabs) {
				t.Fatalf("phase = %q, tabs = %d, badge = %d", tree.Header.State.Word, len(tree.Tabs), badge)
			}
			assertDaemonPanelRead(t, &tree, false)
			raw, err := json.Marshal(tree)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"type":"`+test.block+`"`) || !strings.Contains(string(raw), test.text) {
				t.Fatalf("expected %q with %q in panel tree", test.block, test.text)
			}
			if tree.Header != nil {
				assertReadOnlyBlock(t, tree.Header)
			}
			assertReadOnlyBlocks(t, tree.Blocks)
			for _, tab := range tree.Tabs {
				assertReadOnlyBlocks(t, tab.Blocks)
				want := 0
				if tab.ID == test.badgeTab {
					want = test.tabCount
				}
				if got := tab.Badge; (got == nil) != (want == 0) || got != nil && *got != want {
					t.Errorf("tab %q badge = %v, want %d", tab.ID, got, want)
				}
			}
		})
	}
}

func TestSpecCyclePanelActivity(t *testing.T) {
	t.Parallel()
	t.Run("Should build compatible lanes and a log from durable session events", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		start := time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC)
		source.Sessions["sess-owner"] = sessionFacts{
			ID: "sess-owner", Role: conductorRole, Label: "Conductor",
			Available: true,
			Events: []contracts.SessionEvent{
				{Sequence: 1, Type: eventStart, Timestamp: start},
				{Sequence: 2, Type: eventDone, Timestamp: start.Add(time.Minute)},
			},
		}
		tree, _ := buildPanel(&source, activityTab, 2)
		if len(tree.Tabs) != 1 || tree.Tabs[0].ID != activityTab {
			t.Fatalf("filtered tabs = %+v", tree.Tabs)
		}
		blocks := tree.Tabs[0].Blocks
		i := slices.IndexFunc(blocks, func(b contracts.PanelBlock) bool { return b.Type == "lanes" })
		j := slices.IndexFunc(blocks, func(b contracts.PanelBlock) bool { return b.Type == "activity_log" })
		if i < 0 || j < 0 || blocks[i].Fallback.Type != "timeline" || len(blocks[i].Spans) != 1 ||
			len(blocks[j].Entries) != 2 || blocks[j].Entries[0].Action != "started work" ||
			blocks[j].Entries[1].Action != "finished a turn" {
			t.Fatalf("activity blocks = %+v", blocks)
		}
	})
	t.Run("Should refresh an unattached child's facts without a notice", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		binding := attachment{Session: "sess-owner", Workspace: "ws", Root: root, SpecDir: root}
		if err := os.WriteFile(filepath.Join(root, "_slices.md"), []byte(twoPartPlan), 0o600); err != nil {
			t.Fatal(err)
		}
		const child = "sess-part"
		writeCheckpoint(t, root, "- Owner: sess-owner\n- S2 | "+child+" | running")
		start := time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC)
		host := &refreshHost{
			events: map[string][]contracts.SessionEvent{child: {{Sequence: 1, Type: eventStart, Timestamp: start}}},
			tokens: map[string]int64{child: 100},
		}
		cache := &snapshotCache{}
		first := p.readSnapshot(t.Context(), host, binding, cache)
		initial := first.Sessions[child]
		if !initial.Working || initial.Tokens == nil || *initial.Tokens != 100 {
			t.Fatalf("initial child facts = %+v", initial)
		}
		cache.facts = first.Sessions
		host.events[child] = append(host.events[child], contracts.SessionEvent{
			Sequence: 2, Type: eventDone, Timestamp: start.Add(time.Minute),
		})
		host.tokens[child] = 200
		host.reads = nil
		next := p.readSnapshot(t.Context(), host, binding, cache)
		latest := next.Sessions[child]
		if !slices.Equal(host.reads, []string{child}) || latest.Working || latest.Tokens == nil ||
			*latest.Tokens != 200 {
			t.Fatalf("status reads = %v, refreshed child facts = %+v", host.reads, latest)
		}
		tree, _ := buildPanel(&next, activityTab, 0)
		log := panelTestBlock(t, &tree, activityTab, "activity_log")
		if len(log.Entries) != 2 || log.Entries[1].Action != "finished a turn" {
			t.Fatalf("refreshed activity log = %+v", log.Entries)
		}
	})
	t.Run("Should draw working parts and the conductor through the snapshot read time", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		start := time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC)
		firstPartStart, secondPartStart := start.Add(2*time.Minute), start.Add(4*time.Minute)
		source.ReadAt = start.Add(20 * time.Minute)
		source.Plan[0].Title = "Export dialog with format and range controls"
		source.Plan[1].Title = "Async export queue runner and retry policy"
		source.Run.Parts["S1"] = partRun{Session: "sess-dialog", State: running}
		source.Run.Parts["S2"] = partRun{Session: "sess-queue", State: partRepairing}
		source.Sessions["sess-owner"] = sessionFacts{
			ID: "sess-owner", Role: conductorRole, Label: conductorLabel, Available: true, CreatedAt: start,
			Events: []contracts.SessionEvent{
				{Sequence: 1, Type: eventStart, Timestamp: start},
				{Sequence: 2, Type: eventDone, Timestamp: start.Add(time.Minute)},
			},
		}
		source.Sessions["sess-dialog"] = sessionFacts{
			ID: "sess-dialog", Role: builderRole, Label: source.Plan[0].Title, Available: true,
			CreatedAt: start.Add(time.Minute),
			Events:    []contracts.SessionEvent{{Sequence: 1, Type: eventStart, Timestamp: firstPartStart}},
		}
		source.Sessions["sess-queue"] = sessionFacts{
			ID:        "sess-queue",
			Role:      builderRole,
			Label:     source.Plan[1].Title,
			Available: true,
			CreatedAt: secondPartStart,
		}
		tree, _ := buildPanel(&source, activityTab, 0)
		lanes := panelTestBlock(t, &tree, activityTab, "lanes")
		wantRange := contracts.PanelRange{From: start.UnixMilli(), To: source.ReadAt.UnixMilli()}
		if lanes.Range == nil || *lanes.Range != wantRange || lanes.Fallback == nil || lanes.Fallback.Range == nil ||
			*lanes.Fallback.Range != wantRange || len(lanes.Spans) != 3 || len(lanes.Lanes) != 3 {
			t.Fatalf("want three live lanes and range %+v, got %+v", wantRange, lanes)
		}
		for _, want := range []struct {
			id, short, label string
			start            time.Time
		}{
			{"sess-owner", conductorLabel, "Orchestrating", start},
			{"sess-dialog", "Export dialog", source.Plan[0].Title, firstPartStart},
			{"sess-queue", "Async export queue", source.Plan[1].Title, secondPartStart},
		} {
			i := slices.IndexFunc(lanes.Lanes, func(lane contracts.PanelNode) bool { return lane.ID == want.id })
			if i < 0 || lanes.Lanes[i].ShortLabel != want.short ||
				lanes.Lanes[i].Title != source.Sessions[want.id].Label {
				t.Errorf("lane %s lacks short label %q or full scope: %+v", want.id, want.short, lanes.Lanes)
			}
			j := slices.IndexFunc(lanes.Spans, func(span contracts.PanelSpan) bool { return span.Lane == want.id })
			if j < 0 {
				t.Errorf("missing live span for %s", want.id)
				continue
			}
			span := lanes.Spans[j]
			if span.From != want.start.UnixMilli() || span.To != wantRange.To || span.Tone != running ||
				span.Label != want.label {
				t.Errorf("live span %s = %+v", want.id, span)
			}
		}
		assertDaemonPanelRead(t, &tree, false)
	})
	t.Run("Should keep a working part live when another part fails", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		start := time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC)
		source.ReadAt = start.Add(time.Minute)
		source.Run.Parts["S1"] = partRun{Session: "sess-failed", State: failed}
		source.Run.Parts["S2"] = partRun{Session: "sess-working", State: running}
		for _, id := range []string{"sess-failed", "sess-working"} {
			source.Sessions[id] = sessionFacts{
				ID: id, Role: builderRole, Label: id, Available: true, Working: true, CreatedAt: start,
				Events: []contracts.SessionEvent{{Sequence: 1, Type: eventStart, Timestamp: start}},
			}
		}
		tree, _ := buildPanel(&source, activityTab, 0)
		lanes := panelTestBlock(t, &tree, activityTab, "lanes")
		if len(lanes.Spans) != 1 || lanes.Spans[0].Lane != "sess-working" ||
			lanes.Spans[0].To != source.ReadAt.UnixMilli() || lanes.Spans[0].Tone != running {
			t.Fatalf("live spans = %+v, want only the working part", lanes.Spans)
		}
	})

	t.Run("Should close the conductor span at merge time despite later reads", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		start := time.Date(2026, time.December, 10, 17, 0, 0, 0, time.UTC)
		setReadyDelivery(&source)
		source.PR.State, source.PR.MergedAt = "MERGED", start.Add(70*time.Minute)
		source.ReadAt = source.PR.MergedAt.Add(10 * time.Minute)
		source.Sessions["sess-owner"] = sessionFacts{
			ID:        "sess-owner",
			Role:      conductorRole,
			Label:     conductorLabel,
			Available: true,
			Working:   true,
			CreatedAt: start,
			Events: []contracts.SessionEvent{
				{Sequence: 1, Type: eventStart, Timestamp: start},
				{Sequence: 2, Type: eventDone, Timestamp: start.Add(time.Minute)},
				{Sequence: 3, Type: eventStart, Timestamp: start.Add(2 * time.Minute)},
			},
		}
		tree, _ := buildPanel(&source, activityTab, 0)
		lanes := panelTestBlock(t, &tree, activityTab, "lanes")
		wantRange := contracts.PanelRange{From: start.UnixMilli(), To: source.PR.MergedAt.UnixMilli()}
		if len(lanes.Spans) != 1 || lanes.Range == nil || *lanes.Range != wantRange {
			t.Fatalf("want one conductor span and range %+v, got %+v", wantRange, lanes)
		}
		span := lanes.Spans[0]
		if span.Lane != "sess-owner" || span.Label != "Orchestrating" || span.From != wantRange.From ||
			span.To != wantRange.To || span.Tone != done {
			t.Errorf("merged conductor span = %+v", span)
		}
		assertDaemonPanelRead(t, &tree, false)
	})
}

func TestSpecCyclePanelIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should send an open recorded overlap with one known part", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		source.Run.Overlaps = []overlap{{Path: "export.go", Part: "S2", State: overlapOpen, First: 4, Last: 8}}
		tree, _ := buildPanel(&source, integrationTab, 0)
		matrix := panelTestBlock(t, &tree, integrationTab, "conflict_matrix")
		if len(matrix.Files) != 1 || !matrix.Files[0].Recorded || len(matrix.Files[0].Edits) != 1 {
			t.Fatalf("open conflict matrix files = %+v", matrix.Files)
		}
		assertDaemonPanelRead(t, &tree, false)

		source.Plan = source.Plan[:1]
		source.Run.Overlaps = append(source.Run.Overlaps,
			overlap{Path: "export.go", Part: "S1", State: "resolved", First: 4, Last: 8},
		)
		tree, _ = buildPanel(&source, integrationTab, 0)
		matrix = panelTestBlock(t, &tree, integrationTab, "conflict_matrix")
		if len(matrix.Files) != 1 || !matrix.Files[0].Recorded ||
			matrix.Files[0].ResolvedBy != "" || len(matrix.Columns) != 2 || matrix.Columns[1].ID != "S2" {
			t.Fatalf("conflict matrix with a partial plan = %+v", matrix)
		}
		assertDaemonPanelRead(t, &tree, false)

		source.Run.Overlaps = source.Run.Overlaps[:1]
		source.Run.Overlaps[0].State = "resolved"
		tree, _ = buildPanel(&source, integrationTab, 0)
		matrix = panelTestBlock(t, &tree, integrationTab, "conflict_matrix")
		if len(matrix.Files) != 1 || matrix.Files[0].Recorded || matrix.Files[0].ResolvedBy != "S2" {
			t.Fatalf("resolved conflict matrix files = %+v", matrix.Files)
		}

		source.Run.Overlaps = []overlap{
			{Path: "export.go", Part: "S1", State: "resolved", First: 1, Last: 5},
			{Path: "export.go", Part: "S2", State: "resolved", First: 3, Last: 8},
			{Path: "export.go", Part: "S3", State: "resolved", First: 20, Last: 25},
		}
		tree, _ = buildPanel(&source, integrationTab, 0)
		matrix = panelTestBlock(t, &tree, integrationTab, "conflict_matrix")
		if len(matrix.Files) != 1 || matrix.Files[0].ResolvedBy != "S2" || len(matrix.Columns) != 3 {
			t.Fatalf("an edit outside the overlap replaced its resolver: %+v", matrix)
		}
	})
	t.Run("Should put current integration work first and newest landings next", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		setReadyDelivery(&source)
		source.Git.Head = "head-without-trailer"
		source.Run.Parts["S1"] = partRun{State: integrating}
		tree, _ := buildPanel(&source, integrationTab, 0)
		block := tree.Tabs[0].Blocks[1]
		var order []string
		for _, commit := range block.Commits {
			order = append(order, commit.ID)
		}
		if !slices.Equal(order, []string{"S1", "head", "s1"}) || block.Head != source.Git.Head {
			t.Fatalf("commit order = %v, head = %q", order, block.Head)
		}
		assertDaemonPanelRead(t, &tree, false)
	})
}

func samplePanelSnapshot() snapshot {
	parts, complete := parsePlan(twoPartPlan)
	return snapshot{
		Attached:     true,
		Title:        "Exports",
		Attachment:   attachment{Session: "sess-owner", SpecDir: "/project/spec/export"},
		Plan:         parts,
		PlanComplete: complete,
		Sessions:     make(map[string]sessionFacts),
		Run:          parseCheckpoint("- Integration: worktree spec-export, branch feat/export"),
	}
}

func panelTestBlock(t *testing.T, tree *contracts.Panel, tabID, blockType string) contracts.PanelBlock {
	t.Helper()
	for _, tab := range tree.Tabs {
		if tab.ID != tabID {
			continue
		}
		for i := range tab.Blocks {
			if tab.Blocks[i].Type == blockType {
				return tab.Blocks[i]
			}
		}
	}
	t.Fatalf("panel has no %q block on the %q tab", blockType, tabID)
	return contracts.PanelBlock{}
}

func setReadyDelivery(s *snapshot) {
	s.Run.PR, s.Run.Delivery, s.Run.DeliveryHead = 418, forgeDeliveryReady, "head"
	s.Git = integrationFacts{Head: "head", Available: true, Landed: []landedPart{
		{
			ID:     "S1",
			SHA:    "s1",
			Title:  "Save exports",
			Author: "Dev",
			At:     time.Date(2026, time.December, 10, 18, 0, 0, 0, time.UTC),
		},
		{
			ID:     "S2",
			SHA:    "head",
			Title:  "Show exports",
			Author: "Dev",
			At:     time.Date(2026, time.December, 10, 18, 1, 0, 0, time.UTC),
		},
	}}
	s.PR = forgePR{
		State: "OPEN", HeadRefOid: "head", URL: "https://github.com/org/project/pull/418",
		StatusCheckRollup: []forgeCheck{{Name: "Verify", Conclusion: "SUCCESS"}},
	}
}

func assertReadOnlyBlocks(t *testing.T, blocks []contracts.PanelBlock) {
	t.Helper()
	for i := range blocks {
		assertReadOnlyBlock(t, &blocks[i])
	}
}

func assertReadOnlyBlock(t *testing.T, b *contracts.PanelBlock) {
	t.Helper()
	if len(b.Actions) > 0 || len(b.Menu) > 0 || b.Tool != "" || b.Action != nil || b.Submit != nil {
		t.Errorf("block %q exposes a mutation", b.Type)
	}
	switch b.Type {
	case "stage_track", "critical_path", "budget_meter", "dag", "activity_log", "lanes", "branch_graph",
		"conflict_matrix", "findings", "checks", "run_transit":
		if b.Fallback == nil {
			t.Errorf("block %q has no v1 fallback", b.Type)
		}
	}
	assertReadOnlyBlocks(t, b.Blocks)
	assertReadOnlyBlocks(t, b.Primary)
	assertReadOnlyBlocks(t, b.Secondary)
	if b.Fallback != nil {
		assertReadOnlyBlock(t, b.Fallback)
	}
	for i := range b.Tabs {
		assertReadOnlyBlocks(t, b.Tabs[i].Blocks)
	}
	for i := range b.Groups {
		assertReadOnlyRows(t, b.Groups[i].Rows)
	}
}

func assertReadOnlyRows(t *testing.T, rows []contracts.PanelRow) {
	t.Helper()
	for i := range rows {
		row := &rows[i]
		if len(row.Actions) > 0 {
			t.Errorf("row %q exposes a mutation", row.ID)
		}
		assertReadOnlyBlocks(t, row.Detail)
		assertReadOnlyRows(t, row.Children)
	}
}
