package daemon

import (
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func newPendingClarification(
	scope toolspkg.Scope, id string, question toolspkg.ClarifyQuestion, asked, deadline time.Time,
) toolspkg.ClarifyPending {
	title := question.Question
	if len(question.Questions) > 0 {
		title = question.Questions[0].Question
	}
	return toolspkg.ClarifyPending{
		RequestID: id, WorkspaceID: scope.WorkspaceID, SessionID: scope.SessionID, AgentName: scope.AgentName,
		AskedAt: asked, Deadline: deadline, Mode: question.Mode, Question: title, Description: question.Description,
		Choices: question.Choices, ChoicesOnly: question.ChoicesOnly, Recommended: question.Recommended,
		ChoiceDescriptions: question.ChoiceDescriptions, Questions: question.Questions,
		Multiple: question.Multiple, TruncatedChoices: question.TruncatedChoices,
	}
}

func (b *clarifyBridge) expireDetachedClarification(handle *clarifyHandle) {
	timer := time.NewTimer(time.Until(handle.pending.Deadline))
	defer timer.Stop()
	select {
	case <-handle.result:
	case <-timer.C:
		b.completeAutomatic(handle, toolspkg.ClarifyStatusTimedOut, toolspkg.ClarifyAnswer{Fallback: true}, nil)
	}
}
