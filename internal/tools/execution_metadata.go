package tools

import (
	"slices"

	"github.com/compozy/compozy/internal/remoteproto"
)

// ComputerMode selects the handler for a computer argument. The zero value uses RemoteScope.
type ComputerMode string

// ComputerModeSource keeps the handler on the caller's computer.
const ComputerModeSource ComputerMode = "source"

// ToolExecutionMetadata holds optional dispatch behavior without growing copied descriptors.
type ToolExecutionMetadata struct {
	Editable                   []EditableField   `json:"editable,omitempty"`
	IdempotencyKey             string            `json:"idempotency_key,omitempty"`
	OutputViews                *ResultViews      `json:"output_views,omitempty"`
	ReservedWorkspacePartition bool              `json:"reserved_workspace_partition,omitempty"`
	MaxResultBytes             int64             `json:"max_result_bytes,omitempty"`
	Idempotent                 bool              `json:"idempotent,omitempty"`
	InputErrorCode             ErrorCode         `json:"input_error_code,omitempty"`
	RemoteScope                remoteproto.Scope `json:"remote_scope,omitempty"`
	ComputerMode               ComputerMode      `json:"-"`
	computerInput              *computerInputProjection
}

func (m ToolExecutionMetadata) validateComputerMode(source SourceKind) error {
	if m.RemoteScope != "" && !m.RemoteScope.Valid() {
		return NewValidationError("remote_scope", ReasonPolicyDenied, "must be a declared remote scope")
	}
	if m.ComputerMode == "" {
		return nil
	}
	if m.ComputerMode != ComputerModeSource {
		return NewValidationError("computer_mode", ReasonPolicyDenied, "use source or omit the computer mode")
	}
	if m.RemoteScope != "" || source != SourceBuiltin {
		return NewValidationError(
			"computer_mode", ReasonPolicyDenied, "only a built-in tool without a remote scope can use source mode",
		)
	}
	return nil
}

func NewToolExecutionMetadata(
	idempotent bool,
	inputErrorCode ErrorCode,
	maxResultBytes int64,
	views ...*ResultViews,
) *ToolExecutionMetadata {
	var outputViews *ResultViews
	if len(views) > 0 {
		outputViews = CloneResultViews(views[0])
	}
	if !idempotent && inputErrorCode == "" && maxResultBytes == 0 && outputViews == nil {
		return nil
	}
	return &ToolExecutionMetadata{
		OutputViews:    outputViews,
		Idempotent:     idempotent,
		InputErrorCode: inputErrorCode,
		MaxResultBytes: maxResultBytes,
	}
}

func CloneToolExecutionMetadata(metadata *ToolExecutionMetadata) *ToolExecutionMetadata {
	if metadata == nil {
		return nil
	}
	return metadata.WithApprovalFields(metadata.Editable, metadata.IdempotencyKey)
}

// WithApprovalFields returns an isolated declaration and keeps absent metadata nil.
func (m *ToolExecutionMetadata) WithApprovalFields(fields []EditableField, key string) *ToolExecutionMetadata {
	if m == nil && fields == nil && key == "" {
		return nil
	}
	var result ToolExecutionMetadata
	if m != nil {
		result = *m
		result.OutputViews = CloneResultViews(m.OutputViews)
	}
	result.Editable = slices.Clone(fields)
	result.IdempotencyKey = key
	return &result
}

// ExecutionMetadata returns a nil-safe copy of the optional dispatch metadata.
func (d Descriptor) ExecutionMetadata() ToolExecutionMetadata {
	if d.ToolExecutionMetadata == nil {
		return ToolExecutionMetadata{}
	}
	return *CloneToolExecutionMetadata(d.ToolExecutionMetadata)
}

func (t Tool) ExecutionMetadata() ToolExecutionMetadata {
	if t.ToolExecutionMetadata == nil {
		return ToolExecutionMetadata{}
	}
	return *CloneToolExecutionMetadata(t.ToolExecutionMetadata)
}

func (d *Descriptor) SetMaxResultBytes(limit int64) {
	metadata := d.ExecutionMetadata()
	metadata.MaxResultBytes = limit
	d.ToolExecutionMetadata = &metadata
}

// ResultViews returns an isolated, nil-safe copy of the declared view contracts.
func (d Descriptor) ResultViews() *ResultViews {
	if d.ToolExecutionMetadata == nil {
		return nil
	}
	return CloneResultViews(d.OutputViews)
}

func (t Tool) ResultViews() *ResultViews {
	if t.ToolExecutionMetadata == nil {
		return nil
	}
	return CloneResultViews(t.OutputViews)
}

func (d *Descriptor) SetResultViews(views *ResultViews) {
	metadata := d.ExecutionMetadata()
	metadata.OutputViews = CloneResultViews(views)
	d.ToolExecutionMetadata = &metadata
}

// RequiresStructuredResult uses the compact contract when a tool has multiple result views.
func (d Descriptor) RequiresStructuredResult() bool {
	if views := d.ResultViews(); views != nil {
		return len(views.Compact.Schema) > 0
	}
	return len(d.OutputSchema) > 0
}
