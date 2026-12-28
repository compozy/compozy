package speccycle

import (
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

func TestOverviewSlices(t *testing.T) {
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

}
