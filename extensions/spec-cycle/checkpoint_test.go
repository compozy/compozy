package speccycle

import (
	"os/exec"
	"path/filepath"
	"slices"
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
	t.Run("Should parse the plan by column identity", func(t *testing.T) {
		t.Parallel()
		plan, complete := parsePlan(twoPartPlan)
		if !complete || len(plan) != 2 || plan[1].Title != "Show exports" ||
			!slices.Equal(plan[1].Dependencies, []string{"S1"}) || planWaves(plan)["S2"] != 2 {
			t.Fatalf("plan = %+v, complete = %v", plan, complete)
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
			run.DeliveryHead != "sha" || run.Budget != 12000 || len(run.Reviewers) != 1 || run.Reviewers[0].State != "complete" ||
			len(run.Repairs) != 1 || len(run.Journeys) != 1 || len(run.Overlaps) != 1 {
			t.Fatalf("run = %+v", run)
		}
	})
}

func TestSpecCycleFindings(t *testing.T) {
	t.Parallel()
	t.Run("Should link overlapping locations across reviewers and preserve dispositions", func(t *testing.T) {
		t.Parallel()
		first := parseFindings(`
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
		other := parseFindings(`
# Blockers
## R1: Repeated delivery
Location: internal/export.go:38-42
`, "reviewer-b")
		all := append(first, other...)
		markAgreement(all)
		if len(all) != 3 || all[0].value.Disposition != "verified" || all[0].value.Evidence == "" ||
			all[0].value.OverlapKey == "" || all[0].value.OverlapKey != all[2].value.OverlapKey ||
			all[1].value.OverlapKey != "" || all[1].value.Severity != "nit" {
			t.Fatalf("findings = %+v", all)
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
		git("commit", "--allow-empty", "-m", "Work for an older spec", "-m", "Spec-Slice: other/S1")
		git("commit", "--allow-empty", "-m", "Save export records", "-m", "Spec-Slice: export/S1")
		observed := readIntegration(t.Context(), attachment{Root: root, SpecDir: filepath.Join(root, "export")},
			checkpoint{Branch: "feat/export"})
		if !observed.Available || len(observed.Landed) != 1 || observed.Landed[0].SHA != observed.Head ||
			observed.Landed[0].ID != "S1" {
			t.Fatalf("integration = %+v", observed)
		}
	})
}
