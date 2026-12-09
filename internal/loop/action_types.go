package loop

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/dsl"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/tools"
)

const (
	defaultActionSessionHandle        = "main"
	actionCancelMaxWait               = 5 * time.Second
	actionCancelWaitGrace             = 100 * time.Millisecond
	harvestKindSync                   = "sync"
	harvestKindEventRange             = "event_range"
	harvestKindAsync                  = "async"
	actionDependencyMetaKey           = "dependency"
	actionKindMetaKey                 = "kind"
	outputSchemaParamKey              = "output_schema"
	jsonSchemaTypeKey                 = "type"
	jsonSchemaObjectType              = "object"
	jsonSchemaPropertiesKey           = "properties"
	jsonSchemaRequiredKey             = "required"
	jsonSchemaAdditionalPropertiesKey = "additionalProperties"
	jsonSchemaAllOfKey                = "allOf"
	jsonSchemaAnyOfKey                = "anyOf"
	jsonSchemaOneOfKey                = "oneOf"
	jsonSchemaDependentSchemasKey     = "dependentSchemas"
	jsonSchemaThenKey                 = "then"
	jsonSchemaStringType              = "string"
	jsonSchemaArrayType               = "array"
	jsonSchemaBooleanType             = "boolean"
	jsonSchemaNumberType              = "number"
	jsonSchemaIntegerType             = "integer"
	jsonSchemaNullType                = "null"
	jsonSchemaTitleKey                = "title"
	jsonSchemaEntityKindKey           = "x-compozy-kind"
	subagentSummaryKey                = "subagents"
	subagentTokensUsedKey             = "tokens_used"
	resultTextKey                     = "text"
	awaitSubagentsCompleteKey         = "subagents_complete"
	awaitTimedOutKey                  = "await_timed_out"
)

var (
	// ErrActionUnknownKind reports a non-reserved action kind missing from RuntimeRegistry.
	ErrActionUnknownKind = errors.New("loop: unknown action kind")
	// ErrActionDependencyMissing reports an unwired action runtime collaborator.
	ErrActionDependencyMissing = errors.New("loop: action dependency missing")
	// ErrActionStalled reports a harvest that must wait for an external result.
	ErrActionStalled = errors.New("loop: action stalled")
	// ErrActionInvalidOutput reports run-agent structured output that failed output_schema validation.
	ErrActionInvalidOutput = errors.New("loop: action output schema validation failed")
	// ErrActionMaterialization reports authored templates that cannot resolve against the runtime namespace.
	ErrActionMaterialization = errors.New("loop: action materialization failed")
	// ErrActionTimeout reports an action turn canceled by the node timeout.
	ErrActionTimeout = errors.New("loop: action timeout")
	// ErrActionResultTooLarge reports a tool result that cannot be consumed without truncation.
	ErrActionResultTooLarge = errors.New("loop: action result too large")
)

const (
	// ReasonCodeUnknownActionKind reports an action kind missing from reserved kinds and RuntimeRegistry.
	ReasonCodeUnknownActionKind ReasonCode = "unknown_action_kind"
	// ReasonCodeActionDependencyMissing reports an unwired runtime collaborator for a reserved action.
	ReasonCodeActionDependencyMissing ReasonCode = "action_dependency_missing"
	// ReasonCodeActionStalled reports a harvest window that produced no designated result.
	ReasonCodeActionStalled ReasonCode = "action_stalled"
	// ReasonCodeInvalidOutput reports run-agent output_schema validation failure.
	ReasonCodeInvalidOutput ReasonCode = "invalid_output"
	// ReasonCodeActionMaterializationFailed reports an authored value that could not be materialized.
	ReasonCodeActionMaterializationFailed ReasonCode = "action_materialization_failed"
	// ReasonCodeActionTimeout reports timeout cancellation of an action turn.
	ReasonCodeActionTimeout ReasonCode = "action_timeout"
	// ReasonCodeActionContractStale reports runtime tool schemas that differ from the Run snapshot.
	ReasonCodeActionContractStale ReasonCode = "action_contract_stale"
	// ReasonCodeActionResultTooLarge reports an action tool result above its effective byte limit.
	ReasonCodeActionResultTooLarge ReasonCode = "action_result_too_large"
)

// ActionExecutor runs one loop action node and converts its raw result into node output.
type ActionExecutor interface {
	Execute(ctx context.Context, node dsl.Node, in ActionExecutionInput) (ActionRawResult, error)
	Harvest(ctx context.Context, raw ActionRawResult, node dsl.Node) (ActionOutput, error)
}

// ActionExecutionInput is the loop-owned execution context for one node instance.
type ActionExecutionInput struct {
	GrantCeiling     string
	WorkspaceID      WorkspaceID
	LoopRunID        RunID
	Generation       int
	NodeID           dsl.NodeID
	ItemIndex        int
	Attempt          int
	CellEpoch        int64
	SessionSharedKey string
	DeathResume      *DeathResumeContext
	RetryFailure     *ClassifiedFailure
	RepairFailures   []ActionRepairFailure
	Namespace        map[string]any
	Contract         *dsl.Contract
	ToolScope        tools.Scope
	Actor            *actor.Context
	CorrelationID    string
	RuntimeSelection *ActionRuntimeSelection
	Environment      *dsl.EnvironmentSpec
	OriginSessionID  string
	*ActionExecutionProvenance
	ProvenanceParentSessionID    string
	GoalContextNudgeRatio        *float64
	UsageReporter                ActionUsageReporter
	PersistedExecutionTokensUsed int64
	GoalSegmentEpoch             int64
	AdmittedParams               dsl.NodeParams
}

// ActionExecutionProvenance keeps optional immutable origin digests compact.
type ActionExecutionProvenance struct {
	OriginCreationProfileRef string
	OriginPolicySpecDigest   string
	OriginCreationDigest     string
}

// SetOriginProvenance replaces the optional immutable origin snapshot.
func (in *ActionExecutionInput) SetOriginProvenance(profileRef string, policyDigest string, creationDigest string) {
	if profileRef == "" && policyDigest == "" && creationDigest == "" {
		in.ActionExecutionProvenance = nil
		return
	}
	in.ActionExecutionProvenance = &ActionExecutionProvenance{
		OriginCreationProfileRef: profileRef,
		OriginPolicySpecDigest:   policyDigest,
		OriginCreationDigest:     creationDigest,
	}
}

// ActionRuntimeSelection carries the runtime inputs shared by runtime-aware action executors.
type ActionRuntimeSelection struct {
	Defaults    RuntimeDefaults
	ConfigRules []RuntimeRule
	RunRules    []RuntimeRule
	Catalog     RuntimeCatalog
	Recorder    ActionAppliedRuntimeRecorder
}

// RuntimeSelectionOrZero returns the configured runtime inputs or their zero-value semantics.
func (in ActionExecutionInput) RuntimeSelectionOrZero() ActionRuntimeSelection {
	if in.RuntimeSelection == nil {
		return ActionRuntimeSelection{}
	}
	return *in.RuntimeSelection
}

// ActorOrZero returns the authenticated actor without copying it through each action helper.
func (in ActionExecutionInput) ActorOrZero() actor.Context {
	if in.Actor == nil {
		return actor.Context{}
	}
	return *in.Actor
}

// ActionRawResult captures backend-specific action output before harvest policy.
type ActionRawResult struct {
	ToolResult      tools.ToolResult
	Structured      json.RawMessage
	Value           any
	Text            string
	WorkspaceID     string
	SessionID       string
	EventStartSeq   int64
	EventEndSeq     int64
	TokensUsed      int64
	ChildLoopRunID  RunID
	Status          string
	RenderedParams  json.RawMessage
	Control         *ActionControl
	ResolvedRuntime *ResolvedRuntime
}

// ActionOutput is the typed loop-node output written into generation snapshots.
type ActionOutput struct {
	Structured      json.RawMessage
	Value           any
	Text            string
	SessionID       string
	EventStartSeq   int64
	EventEndSeq     int64
	TokensUsed      int64
	ChildLoopRunID  RunID
	Status          string
	ResolvedRuntime *ResolvedRuntime
}

// ActionAppliedRuntimeRecorder persists the runtime actually applied by a successful bind.
type ActionAppliedRuntimeRecorder interface {
	RecordAppliedRuntime(
		ctx context.Context,
		workspaceID WorkspaceID,
		loopRunID RunID,
		generation int,
		nodeID dsl.NodeID,
		itemIndex int,
		resolved ResolvedRuntime,
	) error
}

// ActionEvent is a stable projection of one ACP event harvested by sequence.
type ActionEvent struct {
	Sequence int64           `json:"sequence"`
	Type     string          `json:"type,omitempty"`
	Text     string          `json:"text,omitempty"`
	Content  json.RawMessage `json:"content,omitempty"`
}

// ActionEventRangeRequest asks an injected event reader to harvest one append-only window.
type ActionEventRangeRequest struct {
	SessionID     string
	EventStartSeq int64
	EventEndSeq   int64
	Raw           ActionRawResult
	Node          dsl.Node
}

// ActionEventRangeResult is the structured result of an async event-range harvest.
type ActionEventRangeResult struct {
	Events     []ActionEvent
	Structured json.RawMessage
}

// ActionEventRangeReader reads ACP events by stable sequence.
type ActionEventRangeReader interface {
	ReadActionEventRange(ctx context.Context, req ActionEventRangeRequest) (ActionEventRangeResult, error)
}

// ActionLoopStarter is the run-loop seam implemented by loop.Service.
type ActionLoopStarter interface {
	Start(ctx context.Context, ws WorkspaceID, name string, inputs Inputs, principal actor.Context) (*Run, error)
}

// ActionSessionBinder binds and prompts ACP sessions for run-agent.
type ActionSessionBinder interface {
	BindActionSession(ctx context.Context, req ActionSessionBindRequest) (ActionSessionBinding, error)
	PromptActionSession(
		ctx context.Context,
		binding ActionSessionBinding,
		req ActionPromptRequest,
	) (ActionPromptResult, error)
	CancelActionSession(ctx context.Context, binding ActionSessionBinding) error
}

// ActionSessionBindRequest describes shared-default or isolated run-agent binding.
type ActionSessionBindRequest struct {
	GrantCeiling                   string
	ProfileID                      string
	WorkspaceID                    WorkspaceID
	LoopRunID                      RunID
	Generation                     int
	NodeID                         dsl.NodeID
	ItemIndex                      int
	Agent                          string
	Environment                    *dsl.EnvironmentSpec
	Handle                         string
	SharedKey                      string
	Mode                           string
	OriginSessionID                string
	ProvenanceParentSessionID      string
	TargetBindingEpoch             int64
	CellFence                      *ActionSessionCellFence
	ExpectedControlEpoch           int64
	ExpectedCheckpointPhase        string
	ExpectedExecutionID            string
	ExpectedQueueEntryID           string
	ExpectedPromptID               string
	ExpectedCheckpointBindingEpoch int64
	ExpectedCheckpointSessionID    string
	ExpectedCheckpointHandle       string
	ReseedGrantID                  int64
	BindingAttemptID               string
	DesiredSessionID               string
	PinnedCreationProfileRef       string
	PinnedCreationDigest           string
	StaticPolicySpecDigest         string
	Isolated                       bool
	Runtime                        *RuntimeSpec
	AllowedTools                   []string
	MaxTurns                       int
	ContractBlock                  string
}

// RuntimeValue returns the requested runtime or the zero-value intent when none was supplied.
func (r ActionSessionBindRequest) RuntimeValue() RuntimeSpec {
	if r.Runtime == nil {
		return RuntimeSpec{}
	}
	cloned := *r.Runtime
	cloned.ACPOptions = dsl.CloneACPOptionSelections(r.Runtime.ACPOptions)
	return cloned
}

// ActionSessionCellFence identifies the live ordinary-action cell allowed to activate a session binding.
type ActionSessionCellFence struct {
	Epoch       int64
	ExecutionID string
}

// ActionSessionCreationError carries provider-effect certainty without importing session internals.
type ActionSessionCreationError struct {
	EffectKnownFalse bool
	Code             string
	Err              error
}

// Error implements error.
func (e *ActionSessionCreationError) Error() string {
	if e == nil || e.Err == nil {
		return "action session creation failed"
	}
	return e.Err.Error()
}

// Unwrap preserves the provider/session creation cause.
func (e *ActionSessionCreationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ActionSessionRetryRequest asks the binder to persist one Goal-owned retry decision.
type ActionSessionRetryRequest struct {
	BindRequest           ActionSessionBindRequest
	FailedBinding         ActionSessionBinding
	FailureCode           string
	ExpectedPromptAttempt int
	RetryWithFreshSession bool
}

// ActionSessionBinding is the durable session binding returned by the runtime.
type ActionSessionBinding struct {
	WorkspaceID        WorkspaceID
	LoopRunID          RunID
	SessionID          string
	Handle             string
	SharedKey          string
	ControlEpoch       int64
	BindingEpoch       int64
	BindingAttemptID   string
	CreationProfileRef string
	PolicySpecDigest   string
	CreationDigest     string
	State              string
	Ownership          string
	Isolated           bool
	RequestedRuntime   RuntimeSpec
	AppliedRuntime     RuntimeSpec
	SpeedResolution    *speedpkg.Resolution
}

type ActionPromptDelivery string

const (
	ActionPromptDeliveryNormal      ActionPromptDelivery = ""
	ActionPromptDeliveryMaintenance ActionPromptDelivery = "maintenance"
)

type ActionCompactionOutcome struct {
	CompactionID string
	Status       string
}

// ActionPromptRequest is one work-order turn inside a bound run-agent session.
type ActionPromptRequest struct {
	Delivery             ActionPromptDelivery
	PromptID             string
	Message              string
	Kind                 string
	Owner                ActionPromptOwner
	UsageBaseTokens      int64
	UsageBaseReported    bool
	ContextUsageSequence *int64
	ContextUsageUsed     *int64
	UsageReporter        ActionUsageReporter
}

// ActionPromptResult captures one ACP prompt turn.
type ActionPromptResult struct {
	Compaction       *ActionCompactionOutcome
	PromptID         string
	Outcome          ActionPromptOutcome
	Text             string
	Structured       json.RawMessage
	EventStartSeq    int64
	EventEndSeq      int64
	TokensUsed       int64
	TokensReported   bool
	StopReason       ActionStopReason
	FenceDisposition ActionDisposition
	ReasonCode       ReasonCode
}

// ActionSubagentSummary is the bounded, transcript-free status of one host-mediated subagent.
type ActionSubagentSummary struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	TokensUsed int64  `json:"tokens_used"`
	Terminal   bool   `json:"-"`
	Completed  bool   `json:"-"`
}

// ActionSubagentUpdate signals a committed change to a parent session's host-mediated subagents.
type ActionSubagentUpdate struct {
	Subagent ActionSubagentSummary
	Removed  bool
}

// ActionSubagentAwaiter observes host-mediated subagents of a run-agent session.
type ActionSubagentAwaiter interface {
	ListHostSubagents(
		ctx context.Context,
		workspaceID WorkspaceID,
		parentSessionID string,
	) ([]ActionSubagentSummary, error)
	SubscribeHostSubagents(ctx context.Context, parentSessionID string) (<-chan ActionSubagentUpdate, func(), error)
	IsSessionStopped(ctx context.Context, sessionID string) (bool, error)
}
