package skills

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestBuildCatalogReturnsEmptyStringWhenNoSkills(t *testing.T) {
	t.Parallel()

	testCases := map[string][]*Skill{
		"nil":   nil,
		"empty": {},
	}

	for name, skills := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := BuildCatalog(skills); got != "" {
				t.Fatalf("BuildCatalog() = %q, want empty string", got)
			}
		})
	}
}

func TestBuildCatalogFormatsCatalogSortedEscapedAndWithUsageInstructions(t *testing.T) {
	t.Parallel()

	skills := []*Skill{
		{
			Meta: SkillMeta{
				Name:        "zeta",
				Description: "Last skill",
			},
			Enabled: true,
		},
		{
			Meta: SkillMeta{
				Name:        `alpha"<&>`,
				Description: `Use < & > and "quotes" safely`,
			},
			Enabled: true,
		},
	}

	got := BuildCatalog(skills)

	want := strings.Join([]string{
		"<available-skills>",
		`  <skill name="alpha&quot;&lt;&amp;&gt;">Use &lt; &amp; &gt; and "quotes" safely</skill>`,
		`  <skill name="zeta">Last skill</skill>`,
		"</available-skills>",
		"",
		"Resolve canonical `compozy__skill_view` through the active harness, then call the returned tool reference to load full instructions for any skill.",
		"Use the returned tool reference for canonical `compozy__skill_view` to read a specific skill resource file when the skill references one.",
		"Do not invoke `compozy skill view` or read skill files directly from a managed session. If current tool policy denies canonical `compozy__skill_view`, report that the skill cannot be loaded; `compozy skill view` is an operator-shell command only.",
	}, "\n")

	if got != want {
		t.Fatalf("BuildCatalog() mismatch\nwant:\n%s\n\ngot:\n%s", want, got)
	}
}

func TestBuildCurrentCatalogFormatsAuthoritativeTurnScopedCatalog(t *testing.T) {
	t.Parallel()

	got := BuildCurrentCatalog([]*Skill{
		{
			Meta: SkillMeta{
				Name:        "qa-marker-skill",
				Description: "Turn-scoped marker.",
			},
			Enabled: true,
		},
	})

	want := strings.Join([]string{
		"<current-available-skills>",
		`  <skill name="qa-marker-skill">Turn-scoped marker.</skill>`,
		"</current-available-skills>",
		"",
		"The <current-available-skills> block above is the authoritative current skill state for this turn.",
		"If it differs from any earlier <available-skills> startup snapshot, trust the current block.",
		"Resolve canonical `compozy__skill_view` through the active harness, then call the returned tool reference to load full instructions for any skill.",
		"Use the returned tool reference for canonical `compozy__skill_view` to read a specific skill resource file when the skill references one.",
		"Do not invoke `compozy skill view` or read skill files directly from a managed session. If current tool policy denies canonical `compozy__skill_view`, report that the skill cannot be loaded; `compozy skill view` is an operator-shell command only.",
	}, "\n")

	if got != want {
		t.Fatalf("BuildCurrentCatalog() mismatch\nwant:\n%s\n\ngot:\n%s", want, got)
	}
}

func TestBuildCatalogWithinBudgetPreservesEverySkillIdentityAndStructure(t *testing.T) {
	t.Parallel()

	skills := make([]*Skill, 96)
	for index := range skills {
		skills[index] = &Skill{
			Meta: SkillMeta{
				Name:        fmt.Sprintf("skill-%03d", index),
				Description: strings.Repeat("description ", 24),
			},
			Enabled: true,
		}
	}

	tests := []struct {
		name      string
		openTag   string
		closeTag  string
		unbounded func([]*Skill) string
		bounded   func([]*Skill, int) string
	}{
		{
			name:      "Should preserve a complete startup catalog while shortening descriptions",
			openTag:   "<available-skills>",
			closeTag:  "</available-skills>",
			unbounded: BuildCatalog,
			bounded:   BuildCatalogWithinBudget,
		},
		{
			name:      "Should preserve a complete current catalog while shortening descriptions",
			openTag:   currentCatalogOpen,
			closeTag:  currentCatalogClose,
			unbounded: BuildCurrentCatalog,
			bounded:   BuildCurrentCatalogWithinBudget,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			t.Run("Should sort raw names and fit escaped descriptions exactly", func(t *testing.T) {
				t.Parallel()

				input := []*Skill{
					{
						Enabled: true,
						Meta:    SkillMeta{Name: "&", Description: strings.Repeat("&", catalogDescriptionLimit)},
					},
					{Enabled: true, Meta: SkillMeta{Name: `"`, Description: "a<b>c"}},
				}
				full := test.unbounded(input)
				rows := `  <skill name="&quot;">a&lt;b&gt;c</skill>` + "\n" +
					`  <skill name="&amp;">` + strings.Repeat("&amp;", catalogDescriptionLimit) + "</skill>"
				if !strings.Contains(full, rows) {
					t.Fatalf("unexpected row order or escaping in %q", full)
				}
				budget := utf8.RuneCountInString(full)
				if got := test.bounded(input, budget); got != full {
					t.Fatalf("exact fit changed the catalog to %q", got)
				}
				short := strings.Replace(full, strings.Repeat("&amp;", 4)+"</skill>", "...</skill>", 1)
				if got := test.bounded(input, budget-1); got != short {
					t.Fatalf("one rune below full budget got %q, want %q", got, short)
				}
			})

			// Compare every boundary against actual rendered text. Short
			// descriptions expose their last escaped runes all at once.
			descriptions := []string{
				"",
				"<",
				">&",
				"🚀\n&",
				"文<>&",
				"a界b<c&d>",
				strings.Repeat("é", 196) + "<&>x",
				strings.Repeat("🚀", 199) + "&",
				strings.Repeat("文", 270) + "<ignored>",
				strings.Repeat("y", 204),
			}
			mixed := make([]*Skill, len(descriptions))
			for i, description := range descriptions {
				mixed[i] = &Skill{
					Enabled: true,
					Meta:    SkillMeta{Name: fmt.Sprintf(` z&"名<%d> `, len(descriptions)-i), Description: description},
				}
			}
			var candidates []string
			for limit := 0; limit <= catalogDescriptionLimit; limit++ {
				short := make([]*Skill, len(mixed))
				for i, skill := range mixed {
					adjusted := *skill
					adjusted.Meta.Description = truncateCatalogDescriptionToLimit(descriptions[i], limit)
					short[i] = &adjusted
				}
				candidates = append(candidates, test.unbounded(short))
			}
			maxRunes := utf8.RuneCountInString(candidates[catalogDescriptionLimit])
			index := -1
			want := ""
			for budget := utf8.RuneCountInString(candidates[0]) - 1; budget <= maxRunes+1; budget++ {
				for index+1 < len(candidates) && utf8.RuneCountInString(candidates[index+1]) <= budget {
					index++
					want = candidates[index]
				}
				if got := test.bounded(mixed, budget); got != want {
					t.Fatalf("budget %d, expected limit %d: got %q, want %q", budget, index, got, want)
				}
			}

			const budget = 16_000
			if got := test.bounded(mixed, budget); got != candidates[catalogDescriptionLimit] {
				t.Fatalf("roomy budget changed the mixed catalog to %q", got)
			}
			unbounded := test.unbounded(skills)
			if got := utf8.RuneCountInString(unbounded); got <= budget {
				t.Fatalf("unbounded catalog runes = %d, want more than %d", got, budget)
			}

			got := test.bounded(skills, budget)
			if got == "" {
				t.Fatal("bounded catalog is empty, want every skill identity")
			}
			if runes := utf8.RuneCountInString(got); runes > budget {
				t.Fatalf("bounded catalog runes = %d, want <= %d", runes, budget)
			}
			if !strings.HasPrefix(got, test.openTag+"\n") || !strings.Contains(got, "\n"+test.closeTag+"\n\n") {
				t.Fatalf("bounded catalog has incomplete boundaries: %q", got)
			}
			for index := range skills {
				name := fmt.Sprintf(`name="skill-%03d"`, index)
				if !strings.Contains(got, name) {
					t.Fatalf("bounded catalog missing identity %q", name)
				}
			}
		})
	}
}

func TestBuildCatalogTruncatesUnicodeDescriptionsAtRuneBoundary(t *testing.T) {
	t.Parallel()

	description := strings.Repeat("界", catalogDescriptionLimit+5)
	got := BuildCatalog([]*Skill{
		{
			Meta: SkillMeta{
				Name:        "unicode",
				Description: description,
			},
			Enabled: true,
		},
	})

	wantDescription := strings.Repeat("界", catalogDescriptionLimit-len(catalogEllipsis)) + catalogEllipsis
	wantLine := `  <skill name="unicode">` + wantDescription + `</skill>`

	if !strings.Contains(got, wantLine) {
		t.Fatalf("BuildCatalog() missing unicode truncated line %q in %q", wantLine, got)
	}

	if utf8.RuneCountInString(wantDescription) != catalogDescriptionLimit {
		t.Fatalf(
			"unicode truncated description rune count = %d, want %d",
			utf8.RuneCountInString(wantDescription),
			catalogDescriptionLimit,
		)
	}
}

func TestBuildCatalogDoesNotTruncateUnicodeDescriptionsBelowRuneLimit(t *testing.T) {
	t.Parallel()

	description := strings.Repeat("界", catalogDescriptionLimit-2)
	got := BuildCatalog([]*Skill{
		{
			Meta: SkillMeta{
				Name:        "unicode-within-limit",
				Description: description,
			},
			Enabled: true,
		},
	})

	wantLine := `  <skill name="unicode-within-limit">` + description + `</skill>`
	if !strings.Contains(got, wantLine) {
		t.Fatalf("BuildCatalog() missing untruncated unicode line %q in %q", wantLine, got)
	}
}

func TestBuildCatalogExcludesDisabledSkills(t *testing.T) {
	t.Parallel()

	t.Run("Should exclude disabled skills", func(t *testing.T) {
		got := BuildCatalog([]*Skill{
			{
				Meta: SkillMeta{
					Name:        "enabled",
					Description: "Visible skill",
				},
				Enabled: true,
			},
			{
				Meta: SkillMeta{
					Name:        "disabled",
					Description: "Hidden skill",
				},
				Enabled: false,
			},
		})

		if strings.Contains(got, `name="disabled"`) {
			t.Fatalf("BuildCatalog() included disabled skill: %q", got)
		}
		if !strings.Contains(got, `name="enabled"`) {
			t.Fatalf("BuildCatalog() missing enabled skill: %q", got)
		}
	})
}

func TestBuildCatalogHonorsActivationGates(t *testing.T) {
	t.Parallel()

	t.Run("Should keep inactive skills listable while excluding their advertised tokens", func(t *testing.T) {
		t.Parallel()

		gated := &Skill{
			Meta:    SkillMeta{Name: "linux-only", Description: "Linux-only instructions"},
			Enabled: true,
			ActivationGates: ActivationGates{
				Platforms: []string{"linux"},
			},
		}
		evaluateSkillActivation(gated, ActivationContext{Platform: "darwin"})
		ungated := &Skill{
			Meta:       SkillMeta{Name: "portable", Description: "Portable instructions"},
			Enabled:    true,
			Activation: SkillActivation{Active: true},
		}

		catalog := BuildCatalog([]*Skill{gated, ungated})
		if strings.Contains(catalog, "linux-only") {
			t.Fatalf("BuildCatalog() = %q, want gated skill tokens excluded", catalog)
		}
		if !strings.Contains(catalog, "portable") {
			t.Fatalf("BuildCatalog() = %q, want ungated skill advertised", catalog)
		}
		if gated.Activation.Active {
			t.Fatalf("gated.Activation = %#v, want inactive", gated.Activation)
		}
		if got, want := gated.Activation.Reasons[0].Gate, ActivationGatePlatforms; got != want {
			t.Fatalf("gated reason = %q, want %q", got, want)
		}
	})

	t.Run("Should activate required tools on the next evaluation", func(t *testing.T) {
		t.Parallel()

		skill := &Skill{
			Meta:    SkillMeta{Name: "tool-gated", Description: "Needs a tool"},
			Enabled: true,
			ActivationGates: ActivationGates{
				RequiresTools: []string{"compozy__skill_view"},
			},
		}
		evaluateSkillActivation(skill, ActivationContext{Platform: "linux"})
		if skill.Activation.Active {
			t.Fatalf("first Activation = %#v, want inactive", skill.Activation)
		}

		evaluateSkillActivation(skill, ActivationContext{
			Platform: "linux",
			Tools:    []string{"compozy__skill_view"},
		})
		if !skill.Activation.Active || len(skill.Activation.Reasons) != 0 {
			t.Fatalf("second Activation = %#v, want active", skill.Activation)
		}
	})

	t.Run("Should preserve ungated catalog behavior after evaluation", func(t *testing.T) {
		t.Parallel()

		skill := &Skill{
			Meta:    SkillMeta{Name: "portable", Description: "Runs without activation gates"},
			Enabled: true,
		}
		before := BuildCatalog([]*Skill{skill})

		providerCalled := false
		registry := &Registry{activationContext: func(
			context.Context,
			ActivationTarget,
		) (ActivationContext, error) {
			providerCalled = true
			return ActivationContext{}, nil
		}}
		if _, err := registry.projectSkillActivation(t.Context(), []*Skill{skill}, ActivationTarget{}); err != nil {
			t.Fatalf("projectSkillActivation() error = %v", err)
		}
		after := BuildCatalog([]*Skill{skill})

		if before != after {
			t.Fatalf("ungated catalog changed after evaluation\nbefore=%q\nafter=%q", before, after)
		}
		if !skill.Activation.Active || len(skill.Activation.Reasons) != 0 {
			t.Fatalf("Activation = %#v, want active without reasons", skill.Activation)
		}
		if providerCalled {
			t.Fatal("ungated projection called activation context provider")
		}
	})

	t.Run("Should compose gate families with AND and values with their declared cardinality", func(t *testing.T) {
		t.Parallel()

		skill := &Skill{
			Meta:    SkillMeta{Name: "composed", Description: "Exercises every gate family"},
			Enabled: true,
			ActivationGates: ActivationGates{
				Platforms:            []string{"linux", "darwin"},
				Environments:         []string{"container", "ci"},
				RequiresTools:        []string{"compozy__skill_view", "compozy__skill_list"},
				RequiresCapabilities: []string{"review.code", "test.run"},
			},
		}
		evaluateSkillActivation(skill, ActivationContext{
			Platform:     "darwin",
			Environments: []string{"ci"},
			Tools:        []string{"compozy__skill_list", "compozy__skill_view"},
			Capabilities: []string{"test.run", "review.code"},
		})
		if !skill.Activation.Active {
			t.Fatalf("Activation = %#v, want OR platform/environment and all required values active", skill.Activation)
		}

		evaluateSkillActivation(skill, ActivationContext{
			Platform:     "darwin",
			Environments: []string{"ci"},
			Tools:        []string{"compozy__skill_view"},
			Capabilities: []string{"review.code"},
		})
		if skill.Activation.Active {
			t.Fatalf("Activation = %#v, want missing tool and capability inactive", skill.Activation)
		}
		wantGates := []ActivationGate{ActivationGateRequiresTools, ActivationGateRequiresCapabilities}
		gotGates := make([]ActivationGate, 0, len(skill.Activation.Reasons))
		for _, reason := range skill.Activation.Reasons {
			gotGates = append(gotGates, reason.Gate)
		}
		if !slices.Equal(gotGates, wantGates) {
			t.Fatalf("reason gates = %#v, want stable %#v", gotGates, wantGates)
		}
	})

	t.Run("Should fail an environment gate closed without an authoritative context", func(t *testing.T) {
		t.Parallel()

		skill := &Skill{
			Meta:    SkillMeta{Name: "container-only", Description: "Requires environment context"},
			Enabled: true,
			ActivationGates: ActivationGates{
				Environments: []string{"container"},
			},
		}
		evaluateSkillActivation(skill, ActivationContext{Platform: "linux"})
		if skill.Activation.Active || len(skill.Activation.Reasons) != 1 {
			t.Fatalf("Activation = %#v, want one fail-closed reason", skill.Activation)
		}
		if got, want := skill.Activation.Reasons[0].Code, ActivationReasonEnvironmentContextUnavailable; got != want {
			t.Fatalf("reason code = %q, want %q", got, want)
		}
	})
}

func TestCatalogProviderPromptSectionReturnsEmptyStringWhenWorkspaceHasNoSkills(t *testing.T) {
	t.Parallel()

	provider := NewCatalogProvider(newTestRegistry(t, RegistryConfig{}))

	got, err := provider.PromptSection(t.Context(), &workspacepkg.ResolvedWorkspace{})
	if err != nil {
		t.Fatalf("PromptSection() error = %v", err)
	}
	if got != "" {
		t.Fatalf("PromptSection() = %q, want empty string", got)
	}
}

func TestCatalogProviderPromptSectionUsesWorkspaceScopedSkills(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	userDir := filepath.Join(root, "user")
	workspaceOne := filepath.Join(root, "workspace-one")
	workspaceTwo := filepath.Join(root, "workspace-two")

	writeSkillFile(t, userDir, filepath.Join("global", skillFileName), skillWithDescription("global", "Global skill"))
	writeSkillFile(
		t,
		filepath.Join(workspaceOne, ".compozy", "skills"),
		filepath.Join("alpha", skillFileName),
		skillWithDescription("alpha", "Workspace one skill"),
	)
	writeSkillFile(
		t,
		filepath.Join(workspaceTwo, ".compozy", "skills"),
		filepath.Join("beta", skillFileName),
		skillWithDescription("beta", "Workspace two skill"),
	)

	registry := newTestRegistry(t, RegistryConfig{
		GlobalSkillRoots: testGlobalSkillRoots(userDir),
	})
	if err := registry.LoadAll(t.Context()); err != nil {
		t.Fatalf("LoadAll() error = %v", err)
	}

	provider := NewCatalogProvider(registry)

	got, err := provider.PromptSection(t.Context(), resolvedWorkspacePtr(
		"ws_catalog_one",
		workspaceOne,
		resolvedSkillPath(filepath.Join(workspaceOne, ".compozy", "skills", "alpha"), "workspace"),
	))
	if err != nil {
		t.Fatalf("PromptSection() error = %v", err)
	}

	want := strings.Join([]string{
		"<available-skills>",
		`  <skill name="alpha">Workspace one skill</skill>`,
		`  <skill name="global">Global skill</skill>`,
		"</available-skills>",
		"",
		"Resolve canonical `compozy__skill_view` through the active harness, then call the returned tool reference to load full instructions for any skill.",
		"Use the returned tool reference for canonical `compozy__skill_view` to read a specific skill resource file when the skill references one.",
		"Do not invoke `compozy skill view` or read skill files directly from a managed session. If current tool policy denies canonical `compozy__skill_view`, report that the skill cannot be loaded; `compozy skill view` is an operator-shell command only.",
	}, "\n")

	if got != want {
		t.Fatalf("PromptSection() mismatch\nwant:\n%s\n\ngot:\n%s", want, got)
	}

	if strings.Contains(got, "beta") {
		t.Fatalf("PromptSection() leaked workspace-two skill into workspace-one catalog: %q", got)
	}
}
