package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A nested template resolves its path inside the item it renders, so every
// group contributes its own fan-out. Counting only the outer template would
// admit a tree that renders far more occurrences than the budget allows.
func TestCheckTreeCountsNestedTemplateFanOut(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	groups := make([]string, 0, 100)
	for index := 0; index < 100; index++ {
		items := make([]string, 0, 11)
		for item := 0; item < 11; item++ {
			items = append(items, `{"name":"x"}`)
		}
		groups = append(groups, fmt.Sprintf(`{"items":[%s]}`, strings.Join(items, ",")))
	}
	nested := fmt.Sprintf(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","dataModel":{"groups":[%s]},"components":[
			{"id":"root","component":"Column","children":{"componentId":"group","path":"/groups"}},
			{"id":"group","component":"Column","children":{"componentId":"item","path":"items"}},
			{"id":"item","component":"Text","text":{"@path":"name"}}]}}`,
		strings.Join(groups, ","),
	)
	if _, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(nested)}); !errors.Is(
		err,
		ErrBudgetExceeded,
	) {
		t.Fatalf("nested template fan-out error = %v, want budget exceeded", err)
	}
}

// A nested template inside the budget stays admissible: the scope resolution
// must not turn every nested template into a refusal.
func TestCheckTreeAcceptsNestedTemplateWithinBudget(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	groups := make([]string, 0, 3)
	for index := 0; index < 3; index++ {
		groups = append(groups, `{"items":[{"name":"a"},{"name":"b"}]}`)
	}
	nested := fmt.Sprintf(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","dataModel":{"groups":[%s]},"components":[
			{"id":"root","component":"Column","children":{"componentId":"group","path":"/groups"}},
			{"id":"group","component":"Column","children":{"componentId":"item","path":"items"}},
			{"id":"item","component":"Text","text":{"@path":"name"}}]}}`,
		strings.Join(groups, ","),
	)
	if _, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(nested)}); err != nil {
		t.Fatalf("nested template within budget error = %v", err)
	}
}
