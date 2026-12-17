package acp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	// elicitationModeForm is the only elicitation mode this client renders.
	elicitationModeForm = "form"
	// elicitationOutcome* name the ACP response variants this client answers.
	elicitationOutcomeAccept  = "accept"
	elicitationOutcomeDecline = "decline"
	elicitationOutcomeCancel  = "cancel"
	// elicitationCustomSuffix marks the free-text companion opencode appends to
	// every select field ("Type your own answer"). The option list already
	// carries the answer, so the companion stays unasked.
	elicitationCustomSuffix = "_custom"
	// elicitationNoteSuffix marks the optional free-text note companion codex-acp
	// appends to multiple-choice fields ("Additional answer or note").
	elicitationNoteSuffix = "_note"
	// elicitationCodexNoneOption is the catch-all option codex-acp appends to
	// multiple-choice fields when the operator wants to supply a custom note.
	elicitationCodexNoneOption = "None of the above"
)

var (
	// ErrElicitationUnavailable reports that no operator can answer a provider
	// elicitation for this session, so the agent receives an explicit decline.
	ErrElicitationUnavailable = errors.New("acp: operator elicitation is unavailable")
	// ErrElicitationUnsupported reports a form this client cannot render.
	ErrElicitationUnsupported = errors.New("acp: elicitation form is not representable")
)

// ElicitationAsker delivers a provider form to the operator. It blocks
// until the operator answers, the context ends, or the session cannot answer.
type ElicitationAsker func(ctx context.Context, question toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error)

// wireElicitationCreateParams keeps the session id that the ACP SDK union
// drops, so a clone or foreign session cannot reach the bound operator.
type wireElicitationCreateParams struct {
	SessionID       string                           `json:"sessionId"`
	Mode            string                           `json:"mode"`
	Message         string                           `json:"message"`
	RequestedSchema acpsdk.UnstableElicitationSchema `json:"requestedSchema"`
	Meta            map[string]any                   `json:"_meta,omitempty"`
}

// elicitationQuestion binds one rendered question to the schema keys that
// carry its answer back to the provider. description, title, and message keep
// the provider text that the final question wording selects from.
type elicitationQuestion struct {
	question        toolspkg.ClarifyQuestion
	key             string
	customKey       string
	notePrompt      string
	noneOptionIndex int
	values          []string
	description     string
	title           string
	message         string
}

// handleCreateElicitation serves the agent's inbound elicitation/create
// callback. It renders form elicitation through the operator clarification
// broker and answers decline for anything the operator cannot see.
func (p *AgentProcess) handleCreateElicitation(
	ctx context.Context,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	var request wireElicitationCreateParams
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, acpsdk.NewInvalidParams(map[string]any{EventTypeError: err.Error()})
	}
	if !p.elicitationRequestIsBound(acpsdk.SessionId(request.SessionID)) {
		return p.declineElicitation(ctx, "unbound_session", nil), nil
	}
	if strings.TrimSpace(request.Mode) != elicitationModeForm {
		return p.declineElicitation(ctx, "unsupported_mode", nil), nil
	}
	questions, err := elicitationQuestions(
		request.Message, request.RequestedSchema, request.Meta,
		compozyconfig.IsNativeAgyACPLaunch(p.Command, p.Args),
	)
	if err != nil {
		return p.declineElicitation(ctx, "unsupported_form", err), nil
	}
	answers, outcome := p.askElicitationQuestions(ctx, questions, elicitationIsAsync(request.Meta))
	if outcome != "" {
		return p.elicitationOutcome(ctx, outcome), nil
	}
	content, err := elicitationContent(questions, answers)
	if err != nil {
		return p.declineElicitation(ctx, "invalid_answer", err), nil
	}
	// The answer is a valid Accept. Attach the resumed turn only now, so a
	// content-construction failure that turns into a decline cannot leave an
	// orphaned resume sink/bind behind. This still runs before the Accept
	// response is written, so the sink exists before the adapter steers.
	if elicitationIsAsync(request.Meta) {
		p.notifyAsyncElicitationResolved(ctx, asyncClarifyAnswerText(questions, answers), p.asyncElicitationResolved)
	}
	return acpsdk.UnstableCreateElicitationResponse{
		Accept: &acpsdk.UnstableCreateElicitationAccept{Action: elicitationOutcomeAccept, Content: content},
	}, nil
}

// elicitationIsAsync reports whether the provider marked this elicitation as
// outliving the active turn (e.g., Codex request_user_input_async).
func elicitationIsAsync(meta map[string]any) bool {
	codexMeta, ok := meta["codex"].(map[string]any)
	if !ok {
		return false
	}
	return strings.EqualFold(elicitationStringField(codexMeta, "delivery"), "async")
}

// askElicitationQuestions submits the entire provider form atomically.
func (p *AgentProcess) askElicitationQuestions(
	ctx context.Context,
	questions []elicitationQuestion,
	async bool,
) ([]toolspkg.ClarifyAnswer, string) {
	asker := p.elicitationAsker
	if asker == nil {
		p.logElicitationDeclined(ctx, "unavailable")
		return nil, elicitationOutcomeDecline
	}
	askCtx, cancel := p.elicitationContext(ctx, async)
	defer cancel()
	if len(questions) == 0 || len(questions) > toolspkg.MaxClarifyQuestions {
		p.logElicitationDeclined(ctx, "unsupported_form_size", "question_count", len(questions))
		return nil, elicitationOutcomeDecline
	}
	question := elicitationForm(questions, async)
	ask := func(q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, string) {
		answer, err := asker(askCtx, q)
		if err == nil && answer.Fallback {
			err = context.DeadlineExceeded
		}
		if err != nil {
			outcome := p.elicitationErrorOutcome(ctx, askCtx, err)
			p.logElicitationDeclined(ctx, outcome, "error", err)
			return toolspkg.ClarifyAnswer{}, outcome
		}
		if answer.Canceled || askCtx.Err() != nil {
			return toolspkg.ClarifyAnswer{}, elicitationOutcomeCancel
		}
		if answer.Pending {
			return toolspkg.ClarifyAnswer{}, elicitationOutcomeDecline
		}
		return answer, ""
	}
	answer, outcome := ask(question)
	if outcome != "" {
		return nil, outcome
	}
	answers := []toolspkg.ClarifyAnswer{answer}
	if len(questions) > 1 {
		if len(answer.Answers) != len(questions) {
			return nil, elicitationOutcomeDecline
		}
		answers = make([]toolspkg.ClarifyAnswer, 0, len(answer.Answers))
		for _, item := range answer.Answers {
			answers = append(answers, toolspkg.ClarifyAnswer{Choice: item.Choice, Text: item.Text})
		}
	}
	for index, item := range questions {
		answer := &answers[index]
		if !item.needsNote(*answer) {
			continue
		}
		note, outcome := ask(toolspkg.ClarifyQuestion{Question: item.notePrompt, Mode: question.Mode})
		if outcome != "" {
			return nil, outcome
		}
		answer.Text = strings.TrimSpace(note.Text)
	}
	return answers, ""
}

func (q elicitationQuestion) needsNote(answer toolspkg.ClarifyAnswer) bool {
	return q.notePrompt != "" && q.noneOptionIndex >= 0 && answer.Choice != nil &&
		*answer.Choice == q.noneOptionIndex && strings.TrimSpace(answer.Text) == ""
}

func elicitationForm(questions []elicitationQuestion, async bool) toolspkg.ClarifyQuestion {
	question := questions[0].question
	if len(questions) > 1 {
		question = toolspkg.ClarifyQuestion{}
		for _, item := range questions {
			q := item.question
			question.Questions = append(question.Questions, toolspkg.ClarifyItem{
				Question: q.Question, Description: q.Description, Choices: q.Choices,
				ChoicesOnly: q.ChoicesOnly, Recommended: q.Recommended, ChoiceDescriptions: q.ChoiceDescriptions,
			})
		}
	}
	question.Mode = toolspkg.ClarifyModeBlocking
	if async {
		question.Mode = toolspkg.ClarifyModeNonblocking
	}
	return question
}

func (p *AgentProcess) elicitationContext(ctx context.Context, async bool) (context.Context, context.CancelFunc) {
	if async {
		// Async elicitations intentionally outlive the triggering turn; bind them
		// only to the inbound request context so turn completion never drops answers.
		return context.WithCancel(ctx)
	}
	return p.clarificationContext(ctx)
}

func (p *AgentProcess) clarificationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	askCtx, cancel := context.WithCancel(ctx)
	active := p.currentPrompt()
	if active == nil {
		return askCtx, cancel
	}
	stop := context.AfterFunc(active.clarificationContext, cancel)
	if active.clarificationContext.Err() != nil {
		cancel()
	}
	return askCtx, func() {
		stop()
		cancel()
	}
}

// elicitationErrorOutcome maps an asker failure to the ACP response variant.
// A canceled turn answers cancel; every other failure answers decline so the
// provider turn keeps its named refusal instead of waiting.
func (p *AgentProcess) elicitationErrorOutcome(ctx, askCtx context.Context, err error) string {
	switch {
	case ctx.Err() != nil, errors.Is(askCtx.Err(), context.Canceled):
		return elicitationOutcomeCancel
	case errors.Is(err, ErrElicitationUnavailable):
		return elicitationOutcomeDecline
	case errors.Is(err, context.Canceled):
		return elicitationOutcomeCancel
	case errors.Is(err, context.DeadlineExceeded), errors.Is(askCtx.Err(), context.DeadlineExceeded):
		return elicitationOutcomeDecline
	default:
		return elicitationOutcomeDecline
	}
}

// declineElicitation answers decline and records why the operator never saw
// the form or could not answer it.
func (p *AgentProcess) declineElicitation(ctx context.Context, reason string, cause error) any {
	p.logElicitationDeclined(ctx, reason, "error", cause)
	return p.elicitationOutcome(ctx, elicitationOutcomeDecline)
}

// elicitationOutcome builds the ACP response variant. A canceled request
// context always answers cancel, whatever the caller decided.
func (p *AgentProcess) elicitationOutcome(ctx context.Context, outcome string) any {
	if outcome == elicitationOutcomeCancel || ctx.Err() != nil {
		return acpsdk.UnstableCreateElicitationResponse{
			Cancel: &acpsdk.UnstableCreateElicitationCancel{Action: elicitationOutcomeCancel},
		}
	}
	return acpsdk.UnstableCreateElicitationResponse{
		Decline: &acpsdk.UnstableCreateElicitationDecline{Action: elicitationOutcomeDecline},
	}
}

// logElicitationDeclined records one declined elicitation with the session ids
// and a stable reason for operators reading daemon logs.
func (p *AgentProcess) logElicitationDeclined(ctx context.Context, reason string, attrs ...any) {
	logger := p.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Log(ctx, slog.LevelInfo, "elicitation.declined", append([]any{
		"session_id", p.compozySessionID,
		"acp_session_id", string(p.boundSessionRoute()),
		"reason", reason,
	}, attrs...)...)
}

// asyncClarifyAnswerText renders accepted async-clarify answers into plain
// text. It resolves a choice to the same displayed value elicitationContent
// sends the provider, and appends a choice note when present. The session
// host stores it as the recovery message so a transport-failure restart can
// restate the operator's answer instead of sending an empty prompt (#2220).
func asyncClarifyAnswerText(questions []elicitationQuestion, answers []toolspkg.ClarifyAnswer) string {
	parts := make([]string, 0, len(answers))
	for i, answer := range answers {
		if answer.Fallback {
			continue
		}
		var value string
		switch {
		case answer.Choice != nil && i < len(questions) &&
			*answer.Choice >= 0 && *answer.Choice < len(questions[i].values):
			value = strings.TrimSpace(questions[i].values[*answer.Choice])
			if note := strings.TrimSpace(answer.Text); note != "" {
				value = strings.TrimSpace(value + " " + note)
			}
		default:
			value = strings.TrimSpace(answer.Text)
		}
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, "\n")
}

// notifyAsyncElicitationResolved lets the session layer attach a run binding
// and event sink for the turn the provider starts on its own after an async
// clarify answer (Codex request_user_input_async steers a new codex-acp turn
// from the elicitation response). The hook runs before the response is sent.
// A hook failure is logged but never blocks the answer: dropping the answer
// would regress the delivery the async elicitation contract exists to preserve.
func (p *AgentProcess) notifyAsyncElicitationResolved(
	ctx context.Context,
	answerText string,
	attach asyncResumeHandler,
) bool {
	if attach == nil {
		return false
	}
	if err := attach(ctx, p, answerText); err != nil {
		logger := p.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Log(ctx, slog.LevelWarn, "elicitation.async_resume_attach_failed",
			"session_id", p.compozySessionID,
			"acp_session_id", string(p.boundSessionRoute()),
			"error", err.Error(),
		)
		return false
	}
	return true
}
