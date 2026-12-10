package speccycle

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestSpecCyclePanelStates(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name               string
		setup              func(*snapshot)
		phase, block, text string
		badge              int
	}{
		{name: "Should show attaching state", setup: func(s *snapshot) { *s = snapshot{} },
			phase: "Spec", block: "stage_track", text: "Waiting for the conductor to attach"},
		{name: "Should show authoring state", setup: func(s *snapshot) { s.Plan, s.PlanComplete = nil, false },
			phase: "Spec", block: "stage_track", text: "writing the spec"},
		{name: "Should show proposed plan as an operator stop", setup: func(s *snapshot) { s.Run.Plan = "proposed" },
			phase: "Plan", block: "dag", text: "Review the build plan", badge: 1},
		{name: "Should show build without intervention", setup: func(*snapshot) {},
			phase: "Build", block: "critical_path", text: "being built"},
		{name: "Should show a child decision as an operator stop", setup: func(s *snapshot) {
			s.Run.Parts["S2"] = partRun{Session: "sess-part", State: "blocked", Reason: "Choose the export format."}
		}, phase: "Build", block: "dag", text: "Choose the export format.", badge: 1},
		{name: "Should show a terminal builder failure without intervention", setup: func(s *snapshot) {
			s.Run.Parts["S2"] = partRun{State: failed}
		}, phase: "Build", block: "stage_track", text: "Work stopped"},
		{name: "Should display conflict ranges as conductor work", setup: func(s *snapshot) {
			s.Git.Conflicts = []string{"export.go"}
			s.Run.Overlaps = []overlap{{Path: "export.go", Part: "S2", State: "open", First: 4, Last: 8}}
		}, phase: "Combine", block: "conflict_matrix", text: "Handled by conductor"},
		{name: "Should display review findings as conductor work", setup: func(s *snapshot) {
			s.Run.Reviewers = []reviewerRun{{Session: "sess-review", State: running}}
			s.Findings = parseFindings("# Blockers\n## B1: Duplicate export", "sess-review")
		}, phase: "Review", block: "findings", text: "Duplicate export"},
		{name: "Should show a failed check without an operator stop", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.StatusCheckRollup[0].Conclusion = "FAILURE"
		}, phase: "Ship", block: "checks", text: "A check failed"},
		{name: "Should show checks in progress", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.StatusCheckRollup[0].Conclusion, s.PR.StatusCheckRollup[0].Status = "", "IN_PROGRESS"
		}, phase: "Ship", block: "checks", text: "Checks are running"},
		{name: "Should show merge authorization only for verified current work", setup: setReadyDelivery,
			phase: "Ship", block: "run_transit", text: "Ready for you to merge", badge: 1},
		{name: "Should expose the merge stop when human review is required", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.ReviewDecision = "REVIEW_REQUIRED"
		}, phase: "Ship", block: "run_transit", text: "Ready for you to merge", badge: 1},
		{name: "Should keep a sent back landing blocked", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Parts["S2"] = partRun{State: partBlocked, Reason: "Choose the export format."}
		}, phase: "Build", block: "branch_graph", text: "Choose the export format.", badge: 1},
		{name: "Should keep merge authorization during partial plan parsing", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PlanComplete = false
		}, phase: "Ship", block: "run_transit", text: "Ready for you to merge", badge: 1},
		{name: "Should keep merge authorization paused during outstanding repairs", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Parts["S2"] = partRun{State: partRepairing}
		}, phase: "Ship", block: "run_transit", text: "verifying the work"},
		{name: "Should clear merge attention when the integration head changes", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Git.Head = "new-head"
		}, phase: "Ship", block: "run_transit", text: "have not reached the pull request"},
		{name: "Should leave requested changes with the conductor", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.ReviewDecision = "CHANGES_REQUESTED"
		}, phase: "Ship", block: "run_transit", text: "waiting for review"},
		{name: "Should leave pending bots with the conductor", setup: func(s *snapshot) {
			setReadyDelivery(s)
			bot := forgeReview{State: "PENDING"}
			bot.Author.Login = "reviewer[bot]"
			s.PR.LatestReviews = []forgeReview{bot}
		}, phase: "Ship", block: "checks", text: "Automated reviews"},
		{name: "Should show ongoing verification of product journeys", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.Journeys = []milestone{{Label: "Download an export", State: checkPending}}
		}, phase: "Ship", block: "checks", text: "verifying the product journeys"},
		{name: "Should show a closed pull request without attention", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.State = "CLOSED"
		}, phase: "Ship", block: "run_transit", text: "The pull request is closed"},
		{name: "Should show a merged run without attention", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR.State = "MERGED"
		}, phase: "Ship", block: "run_transit", text: "The pull request was merged"},
		{name: "Should show no forge without inferring readiness", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.PR = forgePR{}
		}, phase: "Ship", block: "run_transit", text: "Pull request status is unavailable"},
		{name: "Should show local merge authorization from a verified branch", setup: func(s *snapshot) {
			setReadyDelivery(s)
			s.Run.PR, s.Run.Delivery, s.PR = 0, "local-ready", forgePR{}
		}, phase: "Ship", block: "run_transit", text: "Ready for you to merge the local branch", badge: 1},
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
			for _, tab := range tree.Tabs {
				assertReadOnlyBlocks(t, tab.Blocks)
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
}

func TestSpecCyclePanelIntegration(t *testing.T) {
	t.Parallel()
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

func setReadyDelivery(s *snapshot) {
	s.Run.PR, s.Run.Delivery, s.Run.DeliveryHead = 418, "ready", "head"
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
	s.PR = forgePR{State: "OPEN", HeadRefOid: "head", URL: "https://github.com/org/project/pull/418",
		StatusCheckRollup: []forgeCheck{{Name: "Verify", Conclusion: "SUCCESS"}},
	}
}

func assertReadOnlyBlocks(t *testing.T, blocks []contracts.PanelBlock) {
	t.Helper()
	for i := range blocks {
		b := &blocks[i]
		if len(b.Actions) > 0 || b.Tool != "" || b.Action != nil || b.Submit != nil {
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
	}
}
