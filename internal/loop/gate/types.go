// Package gate evaluates loop verification gates.
package gate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/tools"
)

const (
	// DefaultBrokenJudgeStreakLimit is the ADR-012 fail-open guard.
	DefaultBrokenJudgeStreakLimit = 3
)

var (
	// ErrInvalidGate reports an authored gate that cannot be evaluated.
	ErrInvalidGate = errors.New("loop gate: invalid gate")
	// ErrMaxRevisionsCeiling reports a gate above the hard revision ceiling.
	ErrMaxRevisionsCeiling = errors.New("loop gate: max_revisions exceeds ceiling")
	// ErrVerdictPolicyRequiresJudge reports a revise policy without a verdict source.
	ErrVerdictPolicyRequiresJudge = errors.New("loop gate: verdict_policy revise_until_clean requires judge or human")
)

// GateEvaluator evaluates one gate criteria bundle and returns its verdict and route.
//
//revive:disable-next-line:exported // GateEvaluator is the TechSpec contract name.
type GateEvaluator interface {
	Evaluate(ctx context.Context, gate Gate, in GateInput) (Verdict, error)
}

// Placement identifies where a gate verdict is consumed.
type Placement string

const (
	// PlacementInBody is a gate control node inside the graph body.
	PlacementInBody Placement = "in_body"
	// PlacementDefinitionOfDone is the loop contract gate between generations.
	PlacementDefinitionOfDone Placement = "definition_of_done"
)

// Gate is the runtime shape of a control gate or definition-of-done gate.
type Gate struct {
	ID            string
	Criteria      []dsl.GateCriterion
	VerdictPolicy dsl.VerdictPolicy
	// OnResult maps verdict result keys to route overrides. Recognized keys are
	// pass, approval, fail, blocked, error, timeout, and invalid_output. Each value
	// is a string action, {route: node_id}, or {action: <action>, terminal_status: <state>}.
	OnResult     map[string]any
	MaxRevisions int
	// Timeout bounds one evaluation of the complete criteria bundle. Zero means no limit.
	Timeout time.Duration
}

// GateFromNode adapts a DSL gate node into the evaluator input.
//
//revive:disable-next-line:exported // GateFromNode is the explicit adapter name for the gate package.
func GateFromNode(node dsl.Node) Gate {
	return Gate{
		ID:            string(node.ID),
		Criteria:      cloneCriteria(node.Criteria),
		VerdictPolicy: node.VerdictPolicy,
		OnResult:      cloneResultRoutes(node.OnResult),
		MaxRevisions:  node.MaxRevisions,
	}
}

// GateFromContract adapts contract verification criteria into a DoD gate.
//
//revive:disable-next-line:exported // GateFromContract is the explicit adapter name for the gate package.
func GateFromContract(id string, contract dsl.Contract, maxRevisions int) Gate {
	var onResult map[string]any
	if contract.ContractLifecycleState != nil {
		onResult = contract.OnResult
	}
	return Gate{
		ID:            strings.TrimSpace(id),
		Criteria:      cloneCriteria(contract.Verification),
		VerdictPolicy: contractVerdictPolicy(contract.Verification),
		OnResult:      cloneResultRoutes(onResult),
		MaxRevisions:  maxRevisions,
	}
}

// GateFromGoalJudge adapts Goal judge criteria into the per-turn judge gate.
// Deterministic-only judges (command/extension) evaluate under fixed_passes.
//
//revive:disable-next-line:exported // GateFromGoalJudge is the explicit adapter name for the gate package.
func GateFromGoalJudge(nodeID string, criteria []dsl.GateCriterion) Gate {
	return Gate{
		ID:            strings.TrimSpace(nodeID) + ":goal-judge",
		Criteria:      cloneCriteria(criteria),
		VerdictPolicy: contractVerdictPolicy(criteria),
	}
}

// GateInput carries runtime state required to evaluate and route a gate.
//
//revive:disable-next-line:exported // GateInput is the TechSpec contract name.
type GateInput struct {
	GrantCeiling             string
	JudgeParentSessionID     string
	LoopRunID                string
	Placement                Placement
	Contract                 *dsl.Contract
	Revision                 int
	BrokenJudgeStreak        int
	BrokenJudgeStreakLimit   int
	BestScore                *float64
	HumanDecisions           map[string]HumanDecision
	TrustedWorkspaceRoot     string
	ToolScope                tools.Scope
	ToolCallCorrelationID    string
	ToolSensitiveInputFields []string
	JudgeRuntime             dsl.RuntimeSpec
	JudgeUsageReporter       JudgeUsageReporter
	JudgeEvidence            JudgeEvidence
}

// JudgeEvidence is the authoritative completed candidate supplied to an agent judge.
type JudgeEvidence struct {
	Text       string
	Structured json.RawMessage
}

// HumanDecision captures one human gate decision made through a trusted actor context.
type HumanDecision struct {
	Decision HumanDecisionKind
	Actor    actorpkg.Context
	Note     string
}

// HumanDecisionKind is the closed approval vocabulary for human criteria.
type HumanDecisionKind string

const (
	// HumanDecisionApprove resumes the passing path.
	HumanDecisionApprove HumanDecisionKind = "approve"
	// HumanDecisionRequestChanges routes to revise or next generation.
	HumanDecisionRequestChanges HumanDecisionKind = "request_changes"
	// HumanDecisionReject routes to terminal halt.
	HumanDecisionReject HumanDecisionKind = "reject"
)

// VerdictOutcome is the canonical criterion and aggregate verdict taxonomy.
type VerdictOutcome string

const (
	// VerdictOutcomeApproved accepts the gate.
	VerdictOutcomeApproved VerdictOutcome = "approved"
	// VerdictOutcomeRejected rejects the gate and requests revision.
	VerdictOutcomeRejected VerdictOutcome = "rejected"
	// VerdictOutcomeAwaitingApproval parks the gate until a human decision arrives.
	VerdictOutcomeAwaitingApproval VerdictOutcome = "awaiting_approval"
	// VerdictOutcomeBlocked reports an explicit external blocker.
	VerdictOutcomeBlocked VerdictOutcome = "blocked"
	// VerdictOutcomeError reports a checker execution error.
	VerdictOutcomeError VerdictOutcome = "error"
	// VerdictOutcomeTimeout reports a checker timeout.
	VerdictOutcomeTimeout VerdictOutcome = "timeout"
	// VerdictOutcomeInvalidOutput reports a responsive checker with unusable output.
	VerdictOutcomeInvalidOutput VerdictOutcome = "invalid_output"
)

// Valid reports whether the outcome belongs to the closed gate verdict vocabulary.
func (o VerdictOutcome) Valid() bool {
	switch o {
	case VerdictOutcomeApproved,
		VerdictOutcomeRejected,
		VerdictOutcomeAwaitingApproval,
		VerdictOutcomeBlocked,
		VerdictOutcomeError,
		VerdictOutcomeTimeout,
		VerdictOutcomeInvalidOutput:
		return true
	default:
		return false
	}
}

// CriterionResult is the observable per-criterion outcome for SSE/UI consumers.
type CriterionResult struct {
	ID                  string              `json:"id"`
	Type                dsl.CriterionType   `json:"type"`
	Prompt              string              `json:"prompt,omitempty"`
	Outcome             VerdictOutcome      `json:"outcome"`
	Passed              bool                `json:"passed"`
	Broken              bool                `json:"broken,omitzero"`
	ExitCode            *int                `json:"exit_code,omitzero"`
	Stdout              string              `json:"stdout,omitempty"`
	Stderr              string              `json:"stderr,omitempty"`
	Score               *float64            `json:"score,omitzero"`
	Evidence            json.RawMessage     `json:"evidence,omitempty"`
	BlockingIssues      []BlockingIssue     `json:"blocking_issues,omitempty"`
	Warnings            []DiagnosticWarning `json:"warnings,omitempty"`
	Payload             json.RawMessage     `json:"payload,omitempty"`
	judgeTokensUsed     int64
	judgeTokensReported bool
}

// BlockingIssue is the structured blocker ID shape from ADR-022.
type BlockingIssue struct {
	ID   string `json:"id"`
	Note string `json:"note"`
}

// DiagnosticWarning is a non-terminal evaluator diagnostic.
type DiagnosticWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RouteAction is the closed routing vocabulary produced by the evaluator.
type RouteAction string

const (
	// RouteContinue advances past an in-body gate.
	RouteContinue RouteAction = "continue"
	// RouteRevise re-enters the body revision path.
	RouteRevise RouteAction = "revise"
	// RouteHalt stops the loop.
	RouteHalt RouteAction = "halt"
	// RouteEscalate parks for human approval.
	RouteEscalate RouteAction = "escalate"
	// RouteDone marks a definition-of-done gate complete.
	RouteDone RouteAction = "done"
	// RouteNextGeneration schedules the next generation.
	RouteNextGeneration RouteAction = "next_generation"
)

// RouteDecision is the routing result for the gate placement.
type RouteDecision struct {
	Placement      Placement   `json:"placement"`
	Action         RouteAction `json:"action"`
	Target         string      `json:"target,omitempty"`
	TerminalStatus string      `json:"terminal_status,omitempty"`
	ReasonCode     string      `json:"reason_code,omitempty"`
}

// Verdict is the aggregate gate verdict.
type Verdict struct {
	Outcome        VerdictOutcome    `json:"outcome"`
	Criteria       []CriterionResult `json:"criteria"`
	BlockingIssues []BlockingIssue   `json:"blocking_issues,omitempty"`
	// Payload carries the first aggregate verdict-source evidence or payload.
	Payload json.RawMessage `json:"payload,omitempty"`
	// Broken marks fail-open transport failure; consumers must use Route for control flow.
	Broken                 bool                `json:"broken,omitzero"`
	Warnings               []DiagnosticWarning `json:"warnings,omitempty"`
	Route                  RouteDecision       `json:"route"`
	NextBrokenJudgeStreak  int                 `json:"next_broken_judge_streak,omitzero"`
	BlockingIssueSignature []string            `json:"blocking_issue_signature,omitempty"`
}

// CommandRunner executes command criteria.
type CommandRunner interface {
	RunCommand(ctx context.Context, req CommandRequest) (CommandResult, error)
}

// CommandRequest is one command criterion invocation.
type CommandRequest struct {
	LoopRunID   string
	ProfileID   string
	WorkspaceID string
	GateID      string
	CriterionID string
	Command     string
	Expect      string
	Contains    string
}

// CommandResult captures the deterministic command result.
type CommandResult struct {
	ExitCode int
	// Stdout and Stderr hold the last part of each stream when the runner limits the output.
	Stdout string
	Stderr string
	// StdoutTruncated and StderrTruncated report that the runner discarded the start of a stream.
	StdoutTruncated bool
	StderrTruncated bool
	// StdoutContained reports that a discarded part of stdout held CommandRequest.Contains.
	StdoutContained bool
}

// JudgeRunner executes agent-judge criteria.
type JudgeRunner interface {
	Judge(ctx context.Context, req JudgeRequest) (JudgeResponse, error)
}

// JudgeRequest is the rendered agent-judge invocation.
type JudgeRequest struct {
	GrantCeiling    string
	ParentSessionID string
	LoopRunID       string
	GateID          string
	CriterionID     string
	Attempt         int
	CorrelationID   string
	ProfileID       string
	WorkspaceID     string
	Agent           string
	Runtime         dsl.RuntimeSpec
	Rubric          string
	Contract        dsl.Contract
}

// JudgeResponse is the raw judge response payload.
type JudgeResponse struct {
	Raw            string
	TokensUsed     int64
	TokensReported bool
}

// JudgeUsageReporter receives one aggregate cumulative token total for a gate evaluation.
type JudgeUsageReporter interface {
	ReportJudgeTokensUsed(int64)
}

// JudgeUsageReporterFunc adapts a function to JudgeUsageReporter.
type JudgeUsageReporterFunc func(int64)

// ReportJudgeTokensUsed implements JudgeUsageReporter.
func (f JudgeUsageReporterFunc) ReportJudgeTokensUsed(tokens int64) {
	if f != nil {
		f(tokens)
	}
}

// ToolCaller is the tools/call subset used by extension gate checks.
type ToolCaller interface {
	Call(ctx context.Context, scope tools.Scope, req tools.CallRequest) (tools.ToolResult, error)
}
