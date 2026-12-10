package command

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"compact", "a", "deploy-2", "run_task", strings.Repeat("a", 106)} {
		if err := ValidateName(name); err != nil {
			t.Fatalf("ValidateName(%q) error = %v", name, err)
		}
	}
	for _, name := range []string{
		"", "Compact", "a b", "a.b", "-run", "/compact", "run\n",
		strings.Repeat("a", 107),
	} {
		if err := ValidateName(name); !errors.Is(err, ErrInvalidName) {
			t.Fatalf("ValidateName(%q) error = %v, want ErrInvalidName", name, err)
		}
	}
}

func TestCatalogLookup(t *testing.T) {
	t.Parallel()
	catalog, err := BuildCatalog(
		DefaultBuiltins(),
		[]AgentSpec{{Name: "compact", SourceID: "coder"}, {Name: "goal", SourceID: "coder"}},
		[]SkillSpec{{
			Name: "review", Available: true,
			Source: Source{Kind: "workspace", Scope: "workspace"},
		}, {
			Name: "stale", Available: false,
			Source: Source{Kind: "workspace", Scope: "workspace"},
		}},
	)
	if err != nil {
		t.Fatalf("BuildCatalog() error = %v", err)
	}

	t.Run("Should resolve a bare name and its canonical token", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"compact", "/compact"} {
			descriptor, ok := catalog.Lookup(name)
			if !ok || descriptor.Lane != LaneAgent {
				t.Fatalf("Lookup(%q) = (%#v, %t), want agent compact", name, descriptor, ok)
			}
		}
	})

	t.Run("Should keep the builtin shadow over an agent duplicate", func(t *testing.T) {
		t.Parallel()
		descriptor, ok := catalog.Lookup("goal")
		if !ok || descriptor.Lane != LaneBuiltin {
			t.Fatalf("Lookup(goal) = (%#v, %t), want builtin", descriptor, ok)
		}
	})

	t.Run("Should hide the reserved run builtin from the visible catalog", func(t *testing.T) {
		t.Parallel()
		if descriptor, ok := catalog.Lookup("run"); ok {
			t.Fatalf("Lookup(run) = %#v, want absent", descriptor)
		}
		if builtin, ok := ReservedBuiltin("run"); !ok || builtin.Available {
			t.Fatalf("ReservedBuiltin(run) = (%#v, %t), want unavailable", builtin, ok)
		}
	})

	t.Run("Should resolve skills by token", func(t *testing.T) {
		t.Parallel()
		descriptor, ok := catalog.Lookup("review")
		if !ok || descriptor.Lane != LaneSkill {
			t.Fatalf("Lookup(review) = (%#v, %t), want skill", descriptor, ok)
		}
	})

	t.Run("Should report withheld names without exposing unavailable skill rows", func(t *testing.T) {
		t.Parallel()
		if descriptor, ok := catalog.Lookup("stale"); ok {
			t.Fatalf("Lookup(stale) = %#v, want absent", descriptor)
		}
		if !catalog.IsWithheld("stale") || !catalog.IsWithheld("/run") {
			t.Fatal("stale skill and reserved run must be withheld")
		}
		if catalog.IsWithheld("review") || catalog.IsWithheld("compact") {
			t.Fatal("visible commands must not be withheld")
		}
	})
}
