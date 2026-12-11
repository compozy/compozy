package contract

import "github.com/compozy/compozy/internal/loop/execution"

// LoopExecutionsResponse is one keyset-paginated list of Loop executions.
type LoopExecutionsResponse = execution.List

// LoopExecutionResponse is one single-execution inspection record.
type LoopExecutionResponse = execution.Detail

// LoopExecutionResultResponse is one exact bounded byte page from a Loop execution result.
type LoopExecutionResultResponse = execution.ResultPage

// LoopExecutionSummaryResponse holds daily worker and Goal-segment outcome counts.
type LoopExecutionSummaryResponse = execution.Summary

// LoopExecutionError reports a typed Loop execution lookup error.
type LoopExecutionError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// FinishedSessionDayPayload counts normally finished user sessions for one UTC day.
type FinishedSessionDayPayload struct {
	Date     string `json:"date"`
	Finished int    `json:"finished"`
}

// FinishedSessionsSummaryResponse aggregates finished normal sessions by day.
type FinishedSessionsSummaryResponse struct {
	Days []FinishedSessionDayPayload `json:"days"`
}
