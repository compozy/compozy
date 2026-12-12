package skills

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// Use both public renderers as the per-turn prompt assembler does.
func BenchmarkRuntimeSkillCatalogs(b *testing.B) {
	const budget = 16_000
	for _, count := range []int{12, 96, 128} {
		b.Run(fmt.Sprintf("Skills%d", count), func(b *testing.B) {
			skills := make([]*Skill, count)
			for i := range skills {
				description := strings.Repeat("Read project guidance for testing, iteration and delivery. ", 2+i%4)
				if i%5 == 0 {
					description = "Follow <steps> & verify 日本語. " + description
				}
				skills[i] = &Skill{
					Enabled: true,
					Meta:    SkillMeta{Name: fmt.Sprintf("skill-%03d", count-i), Description: description},
				}
			}
			startup := BuildCatalogWithinBudget(skills, budget)
			current := BuildCurrentCatalogWithinBudget(skills, budget)
			for _, result := range []string{startup, current} {
				if utf8.RuneCountInString(result) > budget || strings.Count(result, "<skill name=") != count {
					b.Fatal("a skill was dropped or the prompt exceeded its budget")
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				if BuildCatalogWithinBudget(skills, budget) != startup ||
					BuildCurrentCatalogWithinBudget(skills, budget) != current {
					b.Fatal("catalog changed across identical reads")
				}
			}
		})
	}
}
