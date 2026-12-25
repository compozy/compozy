package speccycle

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const twoPartPlan = `
| Slice | Layer | Depends on | Scope | Spec refs |
| --- | --- | --- | --- | --- |
| S1 | Backend | none | Save exports | US-001 |
| S2 | Frontend | S1 | Show exports | US-002 |
`

func TestSpecCycleCheckpoints(t *testing.T) {
	t.Parallel()
	t.Run("Should expand dependency ranges and preserve the test mapping table", func(t *testing.T) {
		t.Parallel()
		for _, separator := range []string{"-", "–", "—"} {
			deps, valid := parsePlanDependencies("S1" + separator + "S3")
			if !valid || !slices.Equal(deps, []string{"S1", "S2", "S3"}) {
				t.Fatalf("dependencies = %v, valid = %v", deps, valid)
			}
		}
		plan, complete := parsePlan(twoPartPlan + "\n| Slice | Tests |\n| --- | --- |\n| S1 | UT-001–UT-014 |\n")
		if !complete || len(plan) != 2 || !plan[0].TestsKnown || strings.TrimSpace(plan[0].Tests) != "UT-001–UT-014" ||
			plan[1].TestsKnown {
			t.Fatalf("plan = %+v, complete = %v", plan, complete)
		}
	})

	t.Run("Should read tests from the main table and retain pipes in code spans", func(t *testing.T) {
		t.Parallel()
		plan, complete := parsePlan(
			"| Slice | Layer | Depends on | Scope | Spec refs | Test IDs |\n| S1 | backend | none | Use `list|read` | US-001 | UT-001 to UT-003 |\n",
		)
		if !complete || len(plan) != 1 || plan[0].Title != "Use `list|read`" || !plan[0].TestsKnown ||
			overviewTestCount(overviewIDs(plan[0].Tests)).Unit != 3 {
			t.Fatalf("plan = %+v, complete = %v", plan, complete)
		}
	})
	t.Run("Should preserve columns after unmatched backticks and bound numeric ranges", func(t *testing.T) {
		t.Parallel()
		plan, complete := parsePlan(strings.Replace(twoPartPlan, "Save exports", "Save a literal `", 1))
		if !complete || len(plan) != 2 || !slices.Equal(plan[1].Dependencies, []string{"S1"}) {
			t.Fatalf("plan = %+v", plan)
		}
		if _, valid := parsePlanDependencies("S9223372036854775807–S9223372036854775807"); valid {
			t.Fatal("oversized slice range accepted")
		}
		if ids := overviewIDs("UT-9223372036854775807–UT-9223372036854775807"); len(ids) != 1 {
			t.Fatalf("IDs = %v", ids)
		}
	})
	t.Run("Should distinguish explicit zero tests from unknown cells", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			cell  string
			known bool
		}{{"none", true}, {"n/a", true}, {"-", true}, {"—", true}, {"UT-001", true}, {"TBD", false}, {"Integrated QA walk", false}} {
			plan, complete := parsePlan(twoPartPlan + "\n| Slice | Tests |\n| S1 | " + tc.cell + " |\n")
			if !complete || plan[0].TestsKnown != tc.known {
				t.Fatalf("cell %q: %+v", tc.cell, plan)
			}
		}
	})
	t.Run("Should parse the plan by column identity", func(t *testing.T) {
		t.Parallel()
		plan, complete := parsePlan(twoPartPlan)
		if !complete || len(plan) != 2 || plan[1].Title != "Show exports" ||
			!slices.Equal(plan[1].Dependencies, []string{"S1"}) || planWaves(plan)["S2"] != 2 {
			t.Fatalf("plan = %+v, complete = %v", plan, complete)
		}
	})

	t.Run("Should accept empty dependency spellings and mixed separators", func(t *testing.T) {
		t.Parallel()
		for _, token := range []string{"", "-", "—", "N/A", "None"} {
			deps, valid := parsePlanDependencies(token)
			if !valid || len(deps) != 0 {
				t.Fatalf("dependency %q produced %v, valid = %v", token, deps, valid)
			}
		}
		if deps, valid := parsePlanDependencies("S1; S2, `S3`"); !valid ||
			!slices.Equal(deps, []string{"S1", "S2", "S3"}) {
			t.Fatalf("dependencies = %v, valid = %v", deps, valid)
		}
	})
	t.Run("Should preserve the first occurrence of each dependency in order", func(t *testing.T) {
		t.Parallel()
		deps, valid := parsePlanDependencies("S3, S1, S3, S2, S1, invalid")
		if valid || !slices.Equal(deps, []string{"S3", "S1", "S2"}) {
			t.Fatalf("dependencies = %v, valid = %t", deps, valid)
		}
	})
	t.Run("Should apply amendments to existing parts at the cap", func(t *testing.T) {
		t.Parallel()
		var checkpoint strings.Builder
		for i := 1; i <= 2*maxParts+1; i++ {
			if _, err := fmt.Fprintf(&checkpoint, "- S%d | sess-part | running\n", i); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := checkpoint.WriteString("- S1 | sess-part | blocked Choose an export format"); err != nil {
			t.Fatal(err)
		}
		run := parseCheckpoint(checkpoint.String())
		if len(run.Parts) != 2*maxParts || run.Parts["S1"].State != partBlocked {
			t.Fatalf("parts = %d, S1 = %+v", len(run.Parts), run.Parts["S1"])
		}
	})

	t.Run("Should retain parts and drop unresolved or cyclic edges", func(t *testing.T) {
		t.Parallel()
		plan, complete := parsePlan(`
| Slice | Layer | Depends on | Scope |
| --- | --- | --- | --- |
| S1 | Backend | S2, S9 | Save exports |
| S2 | Frontend | S1 | Show exports |
`)
		if complete || len(plan) != 2 || len(plan[0].Dependencies) != 0 || len(plan[1].Dependencies) != 0 {
			t.Fatalf("plan = %+v, complete = %v", plan, complete)
		}
	})

	t.Run("Should read an existing run without delivery fields", func(t *testing.T) {
		t.Parallel()
		run := parseCheckpoint(`
- Owner: sess-owner
- Integration: worktree spec-export, branch feat/export
- S1 | sess-one | worktree one | source 44d01bc | integrated 91ab3f2
- S2 | sess-two | worktree two | source 8e22f70 | integrating
`)
		if run.Owner != "sess-owner" || run.Worktree != "spec-export" || run.Branch != "feat/export" ||
			run.Parts["S1"].Integrated != "91ab3f2" || run.Parts["S2"].State != "integrating" || run.Plan != "" {
			t.Fatalf("run = %+v", run)
		}
	})

	t.Run("Should parse explicit plan review repair and handoff records", func(t *testing.T) {
		t.Parallel()
		run := parseCheckpoint(`
- Owner: sess-owner
- Plan: accepted
- S2 | sess-two | blocked Missing access: export schema
- Reviewer: sess-review | findings review.md | running
- Reviewer: sess-review | findings review.md | complete
- Repair: review | S2 | 2026-12-10T14:27:00Z | Fix duplicate exports
- PR: 418
- Delivery: ready | head sha
- Journey: Download an export | passed
- Overlap: internal/export.go | S2 | 28-32 | resolved
- Budget tokens: 12000
`)
		if run.Plan != "accepted" || run.PR != 418 || run.Parts["S2"].Reason != "Missing access: export schema" ||
			run.DeliveryHead != "sha" || run.Budget != 12000 ||
			len(run.Reviewers) != 1 || run.Reviewers[0].State != "complete" ||
			len(run.Repairs) != 1 || len(run.Journeys) != 1 || len(run.Overlaps) != 1 {
			t.Fatalf("run = %+v", run)
		}
	})
}

func TestSpecCycleFindings(t *testing.T) {
	t.Parallel()
	t.Run("Should link overlapping locations across reviewers and preserve dispositions", func(t *testing.T) {
		t.Parallel()
		all, truncated := parseFindings(`
# Blockers
## B1 [verified]: Duplicate export
Location: internal/export.go:31-39
Summary: The response repeats an export.
Evidence: Two entries had the same ID.
Requirement: US-001
# Nits
- N1: Rename the local variable
  Location: internal/export.go:70
# Evidence
- not-a-finding: Evidence only
`, "reviewer-a")
		other, otherTruncated := parseFindings(`
# Blockers
## R1: Repeated delivery
Location: internal/export.go:38-42
`, "reviewer-b")
		all = append(all, other...)
		markAgreement(all)
		if truncated || otherTruncated || len(all) != 3 || all[0].value.Disposition != "verified" ||
			all[0].value.Evidence == "" ||
			all[0].value.OverlapKey == "" ||
			all[0].value.OverlapKey != all[2].value.OverlapKey ||
			all[1].value.OverlapKey != "" ||
			all[1].value.Severity != "nit" {
			t.Fatalf("findings = %+v", all)
		}
	})
	t.Run("Should parse bulleted details for each finding", func(t *testing.T) {
		t.Parallel()
		findings, truncated := parseFindings(`
# Blockers
- B1: Repeated entry
  - Location: internal/export.go:7
  - Summary: The entries repeat.
  - Evidence: The IDs match.
  - Requirement: US-001
- B2: Missing entry
  - Location: internal/export.go:10
  - Summary: The export is incomplete.
  - Evidence: An entry is absent.
  - Requirement: US-002
`, "sess-review")
		if truncated || len(findings) != 2 {
			t.Fatalf("findings = %+v", findings)
		}
		for i, finding := range findings {
			if finding.value.Location == "" || finding.value.Summary == "" || finding.value.Evidence == "" ||
				finding.value.Ref != fmt.Sprintf("US-%03d", i+1) {
				t.Fatalf("finding = %+v", finding.value)
			}
		}
	})
}

func TestSpecCycleIntegrationRecords(t *testing.T) {
	t.Parallel()
	t.Run("Should accept exact spec trailers and preserve squash order", func(t *testing.T) {
		t.Parallel()
		out := "new\x001765000002\x00Dev\x00Show exports\x00export/S2\x00\n" +
			"wrong\x001765000001\x00Dev\x00A different change\x00other/S2\x00\n" +
			"old\x001765000000\x00Dev\x00Save exports\x00export/S1\x00\n"
		got := parseIntegrationLog(out, "export/")
		if len(got) != 2 || got[0].ID != "S1" || got[1].SHA != "new" {
			t.Fatalf("landed = %+v", got)
		}
	})
	t.Run("Should locate the checkout for the exact integration ref", func(t *testing.T) {
		t.Parallel()
		out := "worktree /project\x00HEAD abc\x00branch refs/heads/main\x00\x00" +
			"worktree /worktrees/spec export\x00HEAD def\x00branch refs/heads/feat/export\x00\x00"
		if got := integrationPath(out, "refs/heads/feat/export", "/project"); got != "/worktrees/spec export" {
			t.Fatalf("integration path = %q", got)
		}
	})
}

func TestSpecCycleGitSource(t *testing.T) {
	t.Parallel()
	t.Run("Should read the integration ref and ignore commits from other specs", func(t *testing.T) {
		t.Parallel()
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git is unavailable")
		}
		root := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			args = append([]string{"-c", "user.name=Test Builder", "-c", "user.email=git-test@example.com",
				"-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + t.TempDir()}, args...)
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = root
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v (%s)", args, err, output)
			}
		}
		git("init", "-b", "feat/export")
		git("commit", "--allow-empty", "-m", "Work already in the base", "-m", "Spec-Slice: export/S2")
		git("branch", "main")
		git("config", "branch.feat/export.gh-merge-base", "main")
		git("commit", "--allow-empty", "-m", "Work for another spec", "-m", "Spec-Slice: other/S1")
		git("commit", "--allow-empty", "-m", "Save export records", "-m", "Spec-Slice: export/S1")
		cache := &integrationCache{}
		specDir := filepath.Join(root, "export")
		run := &checkpoint{Worktree: "spec-export", Branch: "feat/export"}
		observed := cache.read(t.Context(), root, specDir, run)
		if !observed.Available || len(observed.Landed) != 1 || observed.Landed[0].SHA != observed.Head ||
			observed.Landed[0].ID != "S1" {
			t.Fatalf("integration = %+v", observed)
		}

		git("branch", "-f", "main", observed.Head)
		run.Parts = map[string]partRun{"S1": {Integrated: observed.Head}}
		reopened := (&integrationCache{}).read(t.Context(), root, specDir, run)
		if !reopened.Available || !slices.Equal(reopened.Landed, observed.Landed) {
			t.Fatalf("integration after base advanced = %+v, want %+v", reopened, observed)
		}

		run.Branch = "feat/movable"
		staging := t.TempDir()
		original, moved := filepath.Join(staging, "original"), filepath.Join(staging, "moved")
		git("worktree", "add", "-b", run.Branch, original, observed.Head)
		before := cache.read(t.Context(), root, specDir, run)
		git("worktree", "move", original, moved)
		after := cache.read(t.Context(), root, specDir, run)
		if !before.Available || !after.Available || before.Head != after.Head ||
			filepath.Base(before.Path) != "original" || filepath.Base(after.Path) != "moved" {
			t.Fatalf("integration checkout before move = %+v, after move = %+v", before, after)
		}
		if err := os.RemoveAll(moved); err != nil {
			t.Fatal(err)
		}
		unreadable := cache.read(t.Context(), root, specDir, run)
		if unreadable.Available || unreadable.Head != after.Head {
			t.Fatalf("missing checkout provided current integration evidence: %+v", unreadable)
		}
	})
}
