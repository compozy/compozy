package worktree

import (
	"encoding/hex"
	"strings"
	"testing"
)

// Canonical suite: worktree naming and recorded-namespace behavior.
func TestNaming(t *testing.T) {
	t.Parallel()

	t.Run("Should derive one slug for the branch and directory", func(t *testing.T) {
		t.Parallel()
		got := DeriveNames("Docs Refresh!")
		if got.Branch != "docs-refresh" || got.Directory != "docs-refresh" {
			t.Fatalf("DeriveNames() = %#v, want docs-refresh for both fields", got)
		}
	})

	t.Run("Should keep the letter under each accent", func(t *testing.T) {
		t.Parallel()
		for value, want := range map[string]string{
			"Correção do login":     "correcao-do-login",
			"Revisa\u0303o à noite": "revisao-a-noite",
			"Über_Straße":           "uber-stra-e",
		} {
			if got := DeriveNames(value); got.Branch != want || got.Directory != want {
				t.Fatalf("DeriveNames(%q) = %#v, want %q", value, got, want)
			}
		}
	})

	t.Run("Should give projects without a Latin letter separate folders", func(t *testing.T) {
		t.Parallel()
		first := projectDirectory(Workspace{ID: "ws_a1", Name: "登录"})
		second := projectDirectory(Workspace{ID: "ws_b2", Name: "支付"})
		if first != "ws-a1" || second != "ws-b2" {
			t.Fatalf("projectDirectory() = %q and %q, want the project ids", first, second)
		}
		if named := projectDirectory(Workspace{ID: "ws_c3", Name: "Correção"}); named != "correcao" {
			t.Fatalf("projectDirectory(named) = %q, want correcao", named)
		}
	})

	t.Run("Should use a deterministic fallback for invalid input", func(t *testing.T) {
		t.Parallel()
		first := DeriveNames("///___")
		second := DeriveNames("///___")
		if first != second || first.Branch != fallbackSlug {
			t.Fatalf("DeriveNames() = %#v and %#v, want deterministic %q", first, second, fallbackSlug)
		}
	})

	t.Run("Should use every adjective and noun without repeating a pair", func(t *testing.T) {
		t.Parallel()
		seen := make(map[string]bool)
		for i := range len(nameAdjectives) * len(nameNouns) {
			candidate := availableName(i, nil)
			if seen[candidate] || candidate != SanitizeName(candidate) {
				t.Fatalf("invalid or repeated pair %q", candidate)
			}
			seen[candidate] = true
		}
		if got := GenerateName(nil); !seen[got] {
			t.Fatalf("unexpected pair %q", got)
		}
	})

	t.Run("Should suffix a generated name when its base is taken", func(t *testing.T) {
		t.Parallel()
		base := availableName(0, nil)
		got := availableName(0, func(candidate string) bool { return candidate == base })
		if got != base+"-2" {
			t.Fatalf("GenerateName() = %q, want %q", got, base+"-2")
		}
	})

	t.Run("Should derive distinct per-run branch suffixes", func(t *testing.T) {
		t.Parallel()
		first := RunBranchName("run/", "fix-flaky-e2e", "run-1")
		second := RunBranchName("run/", "fix-flaky-e2e", "run-2")
		if !strings.HasPrefix(first, "run/fix-flaky-e2e-") || first == second {
			t.Fatalf("RunBranchName() = %q and %q, want distinct names in run/", first, second)
		}
	})

	t.Run("Should classify reclamation from the recorded namespace", func(t *testing.T) {
		t.Parallel()
		if !ReclamationEligible("run/task-abc", "run/", true) {
			t.Fatal("ReclamationEligible() = false, want true for recorded namespace")
		}
		if ReclamationEligible("wt/task-abc", "run/", true) {
			t.Fatal("ReclamationEligible() = true, want no retroactive eligibility")
		}
	})

	t.Run("Should mint opaque worktree IDs with the domain prefix", func(t *testing.T) {
		t.Parallel()
		first, err := generateID("wt")
		if err != nil {
			t.Fatalf("generateID() error = %v", err)
		}
		second, err := generateID("wt")
		if err != nil {
			t.Fatalf("generateID(second) error = %v", err)
		}
		if !strings.HasPrefix(first, "wt_") || first == second {
			t.Fatalf("generateID() = %q and %q, want distinct wt_ IDs", first, second)
		}
		if _, err := hex.DecodeString(strings.TrimPrefix(first, "wt_")); err != nil {
			t.Fatalf("generateID() entropy = %q, want hex: %v", first, err)
		}
	})
}
