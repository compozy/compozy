package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/compozy/compozy/internal/toolmeta"
)

// Tool is the cold desired-state resource spec for a registry tool.
type Tool struct {
	ID      ToolID     `json:"id"`
	Backend BackendRef `json:"backend"`
	*ToolPresentation
	*ToolExecutionMetadata
	Description         string          `json:"description"`
	InputSchema         json.RawMessage `json:"input_schema"`
	OutputSchema        json.RawMessage `json:"output_schema,omitempty"`
	InputSchemaDigest   string          `json:"input_schema_digest"`
	OutputSchemaDigest  string          `json:"output_schema_digest,omitempty"`
	Source              SourceRef       `json:"source"`
	Visibility          Visibility      `json:"visibility"`
	Risk                RiskClass       `json:"risk"`
	ReadOnly            bool            `json:"read_only"`
	Destructive         bool            `json:"destructive"`
	Editable            []EditableField `json:"editable,omitempty"`
	IdempotencyKey      string          `json:"idempotency_key,omitempty"`
	Payment             bool            `json:"payment,omitzero"`
	OpenWorld           bool            `json:"open_world"`
	RequiresInteraction bool            `json:"requires_interaction"`
	ConcurrencySafe     bool            `json:"concurrency_safe"`
	Toolsets            []ToolsetID     `json:"toolsets,omitempty"`
	Tags                []string        `json:"tags,omitempty"`
	SearchHints         []string        `json:"search_hints,omitempty"`
}

// Descriptor is the normalized runtime metadata used for indexing and dispatch.
type Descriptor struct {
	ID      ToolID     `json:"id"`
	Backend BackendRef `json:"backend"`
	*ToolPresentation
	*ToolExecutionMetadata
	Description                 string          `json:"description"`
	InputSchema                 json.RawMessage `json:"input_schema"`
	OutputSchema                json.RawMessage `json:"output_schema,omitempty"`
	InputSchemaDigest           string          `json:"input_schema_digest"`
	OutputSchemaDigest          string          `json:"output_schema_digest,omitempty"`
	Source                      SourceRef       `json:"source"`
	Visibility                  Visibility      `json:"visibility"`
	Risk                        RiskClass       `json:"risk"`
	mcpReadOnlyOverride         bool
	mcpReadOnlyOperatorOverride bool
	ReadOnly                    bool            `json:"read_only"`
	Destructive                 bool            `json:"destructive"`
	Editable                    []EditableField `json:"editable,omitempty"`
	IdempotencyKey              string          `json:"idempotency_key,omitempty"`
	Payment                     bool            `json:"payment,omitzero"`
	OpenWorld                   bool            `json:"open_world"`
	RequiresInteraction         bool            `json:"requires_interaction"`
	ConcurrencySafe             bool            `json:"concurrency_safe"`
	Toolsets                    []ToolsetID     `json:"toolsets,omitempty"`
	Tags                        []string        `json:"tags,omitempty"`
	SearchHints                 []string        `json:"search_hints,omitempty"`
}

// DescriptorEqual reports exact value equality between two descriptors without reflection on schemas.
func DescriptorEqual(a, b *Descriptor) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return descriptorScalarsEqual(a, b) &&
		backendRefEqual(&a.Backend, &b.Backend) &&
		descriptorSlicesEqual(a, b) &&
		toolPresentationEqual(a.ToolPresentation, b.ToolPresentation) &&
		toolExecutionMetadataEqual(a.ToolExecutionMetadata, b.ToolExecutionMetadata)
}

func descriptorScalarsEqual(a, b *Descriptor) bool {
	return a.ID == b.ID &&
		a.Description == b.Description &&
		a.InputSchemaDigest == b.InputSchemaDigest &&
		a.OutputSchemaDigest == b.OutputSchemaDigest &&
		a.Source == b.Source &&
		a.Visibility == b.Visibility &&
		a.Risk == b.Risk &&
		a.mcpReadOnlyOverride == b.mcpReadOnlyOverride &&
		a.mcpReadOnlyOperatorOverride == b.mcpReadOnlyOperatorOverride &&
		a.ReadOnly == b.ReadOnly &&
		a.Destructive == b.Destructive &&
		a.Payment == b.Payment && a.IdempotencyKey == b.IdempotencyKey &&
		a.OpenWorld == b.OpenWorld &&
		a.RequiresInteraction == b.RequiresInteraction &&
		a.ConcurrencySafe == b.ConcurrencySafe
}

func descriptorSlicesEqual(a, b *Descriptor) bool {
	return rawBytesEqual(a.InputSchema, b.InputSchema) &&
		rawBytesEqual(a.OutputSchema, b.OutputSchema) &&
		comparableSlicesEqual(a.Editable, b.Editable) && comparableSlicesEqual(a.Toolsets, b.Toolsets) &&
		comparableSlicesEqual(a.Tags, b.Tags) &&
		comparableSlicesEqual(a.SearchHints, b.SearchHints)
}

func rawBytesEqual(a, b json.RawMessage) bool {
	return (a == nil) == (b == nil) && bytes.Equal(a, b)
}

func comparableSlicesEqual[S ~[]E, E comparable](a, b S) bool {
	return (a == nil) == (b == nil) && slices.Equal(a, b)
}

// DescriptorsEqual reports exact element-wise equality between two descriptor slices.
func DescriptorsEqual(a, b []Descriptor) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		if !DescriptorEqual(&a[i], &b[i]) {
			return false
		}
	}
	return true
}

func backendRefEqual(a, b *BackendRef) bool {
	return a.Kind == b.Kind &&
		a.ExtensionID == b.ExtensionID &&
		a.Handler == b.Handler &&
		a.MCPServer == b.MCPServer &&
		a.MCPTool == b.MCPTool &&
		a.NativeName == b.NativeName &&
		(a.RequiresCapabilities == nil) == (b.RequiresCapabilities == nil) &&
		slices.Equal(a.RequiresCapabilities, b.RequiresCapabilities)
}

func toolPresentationEqual(a, b *ToolPresentation) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func toolExecutionMetadataEqual(a, b *ToolExecutionMetadata) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.ReservedWorkspacePartition != b.ReservedWorkspacePartition ||
		a.MaxResultBytes != b.MaxResultBytes ||
		a.Idempotent != b.Idempotent ||
		a.InputErrorCode != b.InputErrorCode ||
		a.RemoteScope != b.RemoteScope ||
		a.ComputerMode != b.ComputerMode {
		return false
	}
	if a.OutputViews != b.OutputViews && !reflect.DeepEqual(a.OutputViews, b.OutputViews) {
		return false
	}
	if a.computerInput != b.computerInput && !reflect.DeepEqual(a.computerInput, b.computerInput) {
		return false
	}
	return true
}

// Descriptor converts a cold resource into the runtime descriptor shape.
func (t Tool) Descriptor() Descriptor {
	return Descriptor{
		ID:                    t.ID,
		Backend:               t.Backend,
		ToolPresentation:      CloneToolPresentation(t.ToolPresentation),
		Description:           t.Description,
		InputSchema:           cloneRawMessage(t.InputSchema),
		OutputSchema:          cloneRawMessage(t.OutputSchema),
		InputSchemaDigest:     t.InputSchemaDigest,
		OutputSchemaDigest:    t.OutputSchemaDigest,
		Source:                t.Source,
		Visibility:            t.Visibility,
		Risk:                  t.Risk,
		ToolExecutionMetadata: CloneToolExecutionMetadata(t.ToolExecutionMetadata),
		ReadOnly:              t.ReadOnly,
		Destructive:           t.Destructive,
		Payment:               t.Payment,
		Editable:              slices.Clone(t.Editable),
		IdempotencyKey:        t.IdempotencyKey,
		OpenWorld:             t.OpenWorld,
		RequiresInteraction:   t.RequiresInteraction,
		ConcurrencySafe:       t.ConcurrencySafe,
		Toolsets:              cloneToolsets(t.Toolsets),
		Tags:                  cloneStrings(t.Tags),
		SearchHints:           cloneStrings(t.SearchHints),
	}
}

// Tool returns the cold resource shape for a runtime descriptor.
func (d Descriptor) Tool() Tool {
	return Tool{
		ID:                    d.ID,
		Backend:               d.Backend,
		ToolPresentation:      CloneToolPresentation(d.ToolPresentation),
		ToolExecutionMetadata: CloneToolExecutionMetadata(d.ToolExecutionMetadata),
		Description:           d.Description,
		InputSchema:           cloneRawMessage(d.InputSchema),
		OutputSchema:          cloneRawMessage(d.OutputSchema),
		InputSchemaDigest:     d.InputSchemaDigest,
		OutputSchemaDigest:    d.OutputSchemaDigest,
		Source:                d.Source,
		Visibility:            d.Visibility,
		Risk:                  d.Risk,
		ReadOnly:              d.ReadOnly,
		Destructive:           d.Destructive,
		Payment:               d.Payment,
		Editable:              slices.Clone(d.Editable),
		IdempotencyKey:        d.IdempotencyKey,
		OpenWorld:             d.OpenWorld,
		RequiresInteraction:   d.RequiresInteraction,
		ConcurrencySafe:       d.ConcurrencySafe,
		Toolsets:              cloneToolsets(d.Toolsets),
		Tags:                  cloneStrings(d.Tags),
		SearchHints:           cloneStrings(d.SearchHints),
	}
}

// Validate ensures the descriptor is dispatchable metadata.
func (d Descriptor) Validate() error {
	metadata := d.ExecutionMetadata()
	if err := metadata.validateComputerMode(d.Source.Kind); err != nil {
		return err
	}
	if metadata.InputErrorCode != "" && metadata.InputErrorCode != ErrorCodeInvalidRequest {
		return NewValidationError("input_error_code", ReasonSchemaInvalid, "must be invalid_request or omitted")
	}
	if err := d.ID.Validate(); err != nil {
		return err
	}
	if err := d.Backend.Validate("backend"); err != nil {
		return err
	}
	if err := d.Source.Validate("source"); err != nil {
		return err
	}
	if err := d.Visibility.Validate("visibility"); err != nil {
		return err
	}
	if err := d.Risk.Validate("risk"); err != nil {
		return err
	}
	presentation := d.Presentation()
	if err := toolmeta.ValidateDescriptorMetadata(presentation.FriendlyVerb, presentation.Preview); err != nil {
		return NewValidationError("presentation", ReasonSchemaInvalid, err.Error())
	}
	v := schemaValidator{enforceMaxLength: metadata.InputErrorCode != ""}
	if err := v.validateJSONObject("input_schema", d.InputSchema, true); err != nil {
		return err
	}
	if err := ValidateJSONObject("output_schema", d.OutputSchema, false); err != nil {
		return err
	}
	if err := ValidateApprovalDeclaration(d.InputSchema, d.Editable, d.IdempotencyKey); err != nil {
		return err
	}
	if err := validateResultViews(d); err != nil {
		return err
	}
	if d.ExecutionMetadata().MaxResultBytes < 0 {
		return NewValidationError(
			"max_result_bytes",
			ReasonResultBudgetExceeded,
			"must be greater than or equal to zero",
		)
	}
	if d.ReadOnly && (d.Destructive || d.OpenWorld || d.Payment) {
		return NewValidationError(
			"read_only",
			ReasonPolicyDenied,
			"read-only tools cannot be destructive or open-world",
		)
	}
	for i, toolset := range d.Toolsets {
		if err := toolset.Validate(); err != nil {
			return wrapField(err, fmt.Sprintf("toolsets[%d]", i))
		}
	}
	return nil
}

// Validate ensures the cold resource can normalize into a descriptor.
func (t Tool) Validate() error {
	return t.Descriptor().Validate()
}

type descriptorFields Descriptor

type descriptorJSON struct {
	descriptorFields
	Access          Access `json:"access"`
	CheckInWritable bool   `json:"check_in_writable"`
}

func (d Descriptor) jsonValue() descriptorJSON {
	return descriptorJSON{
		descriptorFields: descriptorFields(d),
		Access:           AccessOf(d),
		CheckInWritable:  d.CheckInWritable(),
	}
}

func (d Descriptor) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.jsonValue())
}

// MarshalToolViews produces the same bytes as json.Marshal(views) without
// encoding each descriptor to a separate buffer and scanning it again.
// The outer descriptor field shadows the embedded one at the same position.
func MarshalToolViews(views []ToolView) ([]byte, error) {
	type viewJSON struct {
		Descriptor descriptorJSON `json:"descriptor"`
		*ToolView
	}
	var rows []viewJSON
	if views != nil {
		rows = make([]viewJSON, len(views))
	}
	for i := range views {
		rows[i] = viewJSON{Descriptor: views[i].Descriptor.jsonValue(), ToolView: &views[i]}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return nil, fmt.Errorf("tools: encode tool views: %w", err)
	}
	return data, nil
}
