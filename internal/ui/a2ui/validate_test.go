package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const wireCreateSurfaceJSON = `{
  "version":"1.0",
  "createSurface":{
    "surfaceId":"booking",
    "catalogId":"compozy/ui/v1",
    "components":[
      {"id":"root","component":"Card","child":"body"},
      {"id":"body","component":"Column","children":["text","confirm_label","confirm"]},
      {"id":"text","component":"Text","text":"2 pessoas, 19:00"},
      {"id":"confirm_label","component":"Text","text":"Confirmar"},
      {"id":"confirm","component":"Button","child":"confirm_label","variant":"primary",
       "action":{"event":{"name":"confirm_booking","context":{"party":{"@path":"/party"}}}}}
    ],
    "dataModel":{"party":2}
  }
}`

func wireCreateSurface(t *testing.T) json.RawMessage {
	t.Helper()
	if !json.Valid([]byte(wireCreateSurfaceJSON)) {
		t.Fatalf("wire fixture is not valid JSON")
	}
	return json.RawMessage(wireCreateSurfaceJSON)
}

func mustValidator(t *testing.T) *Validator {
	t.Helper()
	validator, err := NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() error = %v", err)
	}
	return validator
}

func TestApplyBatchAcceptsSpecWireExample(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	applied, state, err := validator.ApplyBatch(nil, []json.RawMessage{wireCreateSurface(t)})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("applied = %d, want 1", len(applied))
	}
	if got, want := applied[0].Envelope.Revision, 1; got != want {
		t.Fatalf("revision = %d, want %d", got, want)
	}
	if got, want := applied[0].Envelope.CatalogID, CatalogID; got != want {
		t.Fatalf("catalog = %q, want %q", got, want)
	}
	surface := state["booking"]
	if surface == nil {
		t.Fatalf("state has no booking surface")
	}
	if got, want := len(surface.Components), 5; got != want {
		t.Fatalf("components = %d, want %d", got, want)
	}
	if payload := surface.Payload(); payload.DataModel == nil {
		t.Fatalf("payload lost the data model")
	}
	if got, want := EventID(0, "booking", 1), "surface:e0:booking:1"; got != want {
		t.Fatalf("EventID = %q, want %q", got, want)
	}
}

func TestApplyBatchRevisionIsMonotonicPerMessage(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	messages := []json.RawMessage{
		wireCreateSurface(t),
		json.RawMessage(`{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/party","value":3}}`),
		json.RawMessage(
			`{"version":"1.0","updateComponents":{"surfaceId":"booking","components":[{"id":"text","component":"Text","text":"3 pessoas"}]}}`,
		),
		json.RawMessage(`{"version":"1.0","deleteSurface":{"surfaceId":"booking"}}`),
	}
	applied, state, err := validator.ApplyBatch(nil, messages)
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	for index, item := range applied {
		if got, want := item.Envelope.Revision, index+1; got != want {
			t.Fatalf("message %d revision = %d, want %d", index, got, want)
		}
	}
	surface := state["booking"]
	if !surface.Deleted {
		t.Fatalf("surface must be deleted after deleteSurface")
	}
	if got, want := surface.Revision, 4; got != want {
		t.Fatalf("final revision = %d, want %d", got, want)
	}
}

func TestApplyBatchRejectsDuplicateCreate(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	message := wireCreateSurface(t)
	_, _, err := validator.ApplyBatch(nil, []json.RawMessage{message, message})
	if !errors.Is(err, ErrIntegrity) {
		t.Fatalf("ApplyBatch() error = %v, want integrity error", err)
	}
	named, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("error is not a named *Error: %v", err)
	}
	if named.Reason != ReasonIntegrityError {
		t.Fatalf("reason = %q, want %q", named.Reason, ReasonIntegrityError)
	}
}

func TestApplyBatchRecreateAfterDeleteResumesRevision(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	original := wireCreateSurface(t)
	recreated := wireCreateSurface(t)
	deleteMessage := json.RawMessage(`{"version":"1.0","deleteSurface":{"surfaceId":"booking"}}`)
	applied, _, err := validator.ApplyBatch(nil, []json.RawMessage{
		original,
		deleteMessage,
		recreated,
	})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	if got, want := applied[2].Envelope.Revision, 3; got != want {
		t.Fatalf("recreated revision = %d, want %d", got, want)
	}
}

// TestValidationAcceptsOrdinaryContentNames covers names the protocol reserves elsewhere.
//
// Invariant: a data model or an action schema may carry a name the protocol reserves,
// such as "theme". The exclusion applies to the protocol position only.
// Owner: A2UI message validation; canonical suite: validate_test.go.
func TestValidationAcceptsOrdinaryContentNames(t *testing.T) {
	t.Parallel()

	validator, err := NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() error = %v", err)
	}
	raw := json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","dataModel":{"theme":"dark"},` +
			`"components":[{"id":"root","component":"Column","children":[]}]}}`,
	)
	if _, _, err := validator.Validate(raw); err != nil {
		t.Fatalf("Validate(theme in the data model) error = %v, want the content accepted", err)
	}
}

func TestValidationReasons(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	tests := []struct {
		name   string
		raw    string
		reason Reason
		path   string
	}{
		{
			name:   "unknown component",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Marquee","text":"x"}]}}`,
			reason: ReasonUnknownComponent,
			path:   "/createSurface/components/0/component",
		},
		{
			name:   "unknown property",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":"x","sparkle":true}]}}`,
			reason: ReasonUnknownProperty,
			path:   "/createSurface/components/0/sparkle",
		},
		{
			name:   "unknown catalog",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","catalogId":"basic","components":[{"id":"root","component":"Text","text":"x"}]}}`,
			reason: ReasonUnknownCatalog,
			path:   "/createSurface/catalogId",
		},
		{
			name:   "unsupported checks",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":"x","@checks":[]}]}}`,
			reason: ReasonUnsupportedFeature,
			path:   "/createSurface/components/0/@checks",
		},
		{
			name:   "unsupported call binding",
			raw:    `{"version":"1.0","updateComponents":{"surfaceId":"s1","components":[{"id":"t","component":"Text","text":{"@call":"formatString","args":{}}}]}}`,
			reason: ReasonUnsupportedFeature,
		},
		{
			name:   "media component",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Image","url":"https://x"}]}}`,
			reason: ReasonUnsupportedFeature,
		},
		{
			name:   "invalid value",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":7}]}}`,
			reason: ReasonInvalidValue,
		},
		{
			name:   "missing surface id",
			raw:    `{"version":"1.0","createSurface":{"components":[]}}`,
			reason: ReasonInvalidMessage,
		},
		{
			name:   "invalid surface id",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"bad id!","components":[{"id":"root","component":"Text","text":"x"}]}}`,
			reason: ReasonInvalidMessage,
			path:   "/createSurface/surfaceId",
		},
		{
			name:   "multiple envelopes",
			raw:    `{"version":"1.0","deleteSurface":{"surfaceId":"s1"},"updateDataModel":{"surfaceId":"s1","value":1}}`,
			reason: ReasonInvalidMessage,
		},
		{
			name:   "wrong version",
			raw:    `{"version":"0.9","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":"x"}]}}`,
			reason: ReasonInvalidValue,
		},
		{
			name:   "bad component id",
			raw:    `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"1bad","component":"Text","text":"x"}]}}`,
			reason: ReasonInvalidValue,
			path:   "/createSurface/components/0/id",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(test.raw)})
			if err == nil {
				t.Fatalf("ApplyBatch() accepted %s", test.name)
			}
			named, ok := errors.AsType[*Error](err)
			if !ok {
				t.Fatalf("error %v is not a named *Error", err)
			}
			if named.Reason != test.reason {
				t.Fatalf("reason = %q, want %q (error: %v)", named.Reason, test.reason, err)
			}
			if test.path != "" && !strings.Contains(err.Error(), test.path) {
				t.Fatalf("error %q does not mention path %q", err, test.path)
			}
		})
	}
}

func TestBudgets(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)

	tooManyComponents := make([]string, 0, MaxComponents+1)
	for index := 0; index <= MaxComponents; index++ {
		tooManyComponents = append(tooManyComponents, fmt.Sprintf(`{"id":"c%d","component":"Text","text":"x"}`, index))
	}
	tooDeep := make([]string, 0, MaxDepth+2)
	for index := 0; index <= MaxDepth+1; index++ {
		child := "null"
		if index < MaxDepth+1 {
			child = fmt.Sprintf(`"n%d"`, index+1)
		}
		if index == MaxDepth+1 {
			tooDeep = append(tooDeep, fmt.Sprintf(`{"id":"n%d","component":"Text","text":"x"}`, index))
			continue
		}
		tooDeep = append(tooDeep, fmt.Sprintf(`{"id":"n%d","component":"Card","child":%s}`, index, child))
	}
	// The chain needs a root so the depth budget, not the root check, is exercised.
	tooDeep[0] = strings.Replace(tooDeep[0], `"n0"`, `"root"`, 1)
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "components",
			raw: fmt.Sprintf(
				`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Column","children":[%s]},%s]}}`,
				strings.TrimSuffix(strings.Repeat(`"c0",`, MaxComponents), ","),
				strings.Join(tooManyComponents, ","),
			),
		},
		{
			name: "depth",
			raw: fmt.Sprintf(
				`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[%s]}}`,
				strings.Join(tooDeep, ","),
			),
		},
		{
			name: "message bytes",
			raw: fmt.Sprintf(
				`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":%q}]}}`,
				strings.Repeat("a", MaxMessageBytes),
			),
		},
		{
			name: "batch messages",
			raw:  `{"version":"1.0"}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			batch := []json.RawMessage{json.RawMessage(test.raw)}
			if test.name == "batch messages" {
				for index := 0; index <= MaxMessages; index++ {
					batch = append(batch, json.RawMessage(`{"version":"1.0","deleteSurface":{"surfaceId":"s1"}}`))
				}
			}
			_, _, err := validator.ApplyBatch(nil, batch)
			if err == nil {
				t.Fatalf("ApplyBatch() accepted the %s budget", test.name)
			}
			if !errors.Is(err, ErrBudgetExceeded) && !errors.Is(err, ErrInvalidMessage) {
				t.Fatalf("error = %v, want a budget or message failure", err)
			}
		})
	}
}

func TestApplyStoredReplaysStagedCreate(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	create := json.RawMessage(`{"version":"1.0","createSurface":{"surfaceId":"s1"}}`)
	update := json.RawMessage(
		`{"version":"1.0","updateComponents":{"surfaceId":"s1","components":[{"id":"root","component":"Text","text":"hello"}]}}`,
	)
	applied, accepted, err := validator.ApplyBatch(nil, []json.RawMessage{create, update})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	if len(applied) != 2 || accepted["s1"].Revision != 2 {
		t.Fatalf("accepted = %#v, want two revisions", applied)
	}
	replayed := map[string]*Surface{}
	for index, raw := range []json.RawMessage{create, update} {
		next, state, err := validator.ApplyStored(replayed, raw)
		if err != nil {
			t.Fatalf("ApplyStored() error = %v", err)
		}
		if next.Envelope.Revision != index+1 {
			t.Fatalf("replayed revision = %d, want %d", next.Envelope.Revision, index+1)
		}
		replayed = state
	}
	if err := validator.ValidateSurfaceState(replayed["s1"]); err != nil {
		t.Fatalf("replayed surface is invalid: %v", err)
	}
	if _, ok := replayed["s1"].Component("root"); !ok {
		t.Fatal("replayed surface lost its root")
	}
}

func TestDeleteSurfaceDropsPayload(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	create := json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","dataModel":{"secret":"x"},"components":[{"id":"root","component":"Text","text":"hello"}]}}`,
	)
	deleteMessage := json.RawMessage(`{"version":"1.0","deleteSurface":{"surfaceId":"s1"}}`)
	_, state, err := validator.ApplyBatch(nil, []json.RawMessage{create, deleteMessage})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	surface := state["s1"]
	if !surface.Deleted || surface.Revision != 2 {
		t.Fatalf("deleted surface = %#v", surface)
	}
	if len(surface.Components) != 0 || surface.DataModel != nil || len(surface.Actions) != 0 {
		t.Fatalf("tombstone retained payload: %#v", surface)
	}
}

func TestExpandedTreeBudget(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	repeat := func(id string) string {
		children := make([]string, 0, 10)
		for range 10 {
			children = append(children, fmt.Sprintf("%q", id))
		}
		return strings.Join(children, ",")
	}
	nested := fmt.Sprintf(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[
			{"id":"root","component":"Column","children":[%s]},
			{"id":"a","component":"Column","children":[%s]},
			{"id":"b","component":"Column","children":[%s]},
			{"id":"c","component":"Text","text":"x"}]}}`,
		repeat("a"),
		repeat("b"),
		repeat("c"),
	)
	if _, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(nested)}); !errors.Is(
		err,
		ErrBudgetExceeded,
	) {
		t.Fatalf("repeated children error = %v, want budget exceeded", err)
	}

	items := make([]string, 0, MaxExpandedNodes+1)
	for index := 0; index <= MaxExpandedNodes; index++ {
		items = append(items, fmt.Sprintf(`{"name":"%d"}`, index))
	}
	templated := fmt.Sprintf(
		`{"version":"1.0","createSurface":{"surfaceId":"s1","dataModel":{"items":[%s]},"components":[
			{"id":"root","component":"Column","children":{"componentId":"item","path":"/items"}},
			{"id":"item","component":"Text","text":{"@path":"name"}}]}}`,
		strings.Join(items, ","),
	)
	if _, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(templated)}); !errors.Is(
		err,
		ErrBudgetExceeded,
	) {
		t.Fatalf("template fan-out error = %v, want budget exceeded", err)
	}
}

func TestCheckTreeRejectsDanglingChildAndCycle(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	tests := []string{
		`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Column","children":["missing"]}]}}`,
		`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"root","component":"Column","children":["a"]},{"id":"a","component":"Column","children":["root"]}]}}`,
		`{"version":"1.0","createSurface":{"surfaceId":"s1","components":[{"id":"a","component":"Text","text":"x"}]}}`,
	}
	for _, raw := range tests {
		_, _, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(raw)})
		if !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("ApplyBatch(%s) error = %v, want invalid value", raw, err)
		}
	}
}

func TestTableAndChartShapeValidation(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	table := `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[
		{"id":"root","component":"Table","columns":[{"key":"name","label":"Name"},{"key":"party","label":"Party"}],
		 "rows":[{"id":"r1","cells":["Ana"]}]}
	]}}`
	if _, _, err := validator.ApplyBatch(
		nil,
		[]json.RawMessage{json.RawMessage(table)},
	); !errors.Is(
		err,
		ErrInvalidValue,
	) {
		t.Fatalf("ApplyBatch(table) error = %v, want invalid value", err)
	}
	chart := `{"version":"1.0","createSurface":{"surfaceId":"s1","components":[
		{"id":"root","component":"Chart","kind":"bar","series":[{"name":"a","values":[1,2]},{"name":"b","values":[1]}]}
	]}}`
	if _, _, err := validator.ApplyBatch(
		nil,
		[]json.RawMessage{json.RawMessage(chart)},
	); !errors.Is(
		err,
		ErrInvalidValue,
	) {
		t.Fatalf("ApplyBatch(chart) error = %v, want invalid value", err)
	}
}
