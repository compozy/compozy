package automation

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

type templateScopeKey struct{}

func WithTemplateScope(ctx context.Context, profileID, workspaceID string) context.Context {
	return context.WithValue(
		ctx,
		templateScopeKey{},
		source.CatalogScope{ProfileID: profileID, WorkspaceID: workspaceID},
	)
}

func templateOperators() []string {
	return []string{"equals", "not_equals", "contains", "not_contains", "starts_with", "in", "exists", "gt", "lt"}
}

func (t TriggerTemplate) Validate() error {
	if t.ID == "" || len(t.Fields) == 0 || len(t.Operators) == 0 || len(t.Sample) > 4096 || t.Sample.Kind() != '{' {
		return errors.New("a trigger template needs an ID, fields, operators and a sample object of at most 4096 bytes")
	}
	var sample map[string]any
	if err := json.Unmarshal(t.Sample, &sample); err != nil {
		return err
	}
	for _, field := range t.Fields {
		if _, ok := lookupEnvelopeDataPath(sample, field); !ok || strings.TrimSpace(field) == "" {
			return errors.New("the trigger sample must include each filter field")
		}
	}
	for _, op := range t.Operators {
		if !slices.Contains(templateOperators(), op) {
			return errors.New("the trigger template has an unknown filter operator")
		}
	}
	return nil
}
