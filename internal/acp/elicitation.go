package acp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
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
	// elicitationReasonMetaKey names the stable cause inside a refusal's _meta.
	elicitationReasonMetaKey = "reason"
	// elicitationReason* name the causes of a form without an operator answer.
	elicitationReasonUnavailable     = "unavailable"
	elicitationReasonTimeout         = "timeout"
	elicitationReasonFailed          = "ask_failed"
	elicitationReasonUnboundSession  = "unbound_session"
	elicitationReasonUnsupportedMode = "unsupported_mode"
	elicitationReasonUnsupportedForm = "unsupported_form"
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

// wireElicitationCreateParams keeps the session scope and provider fields.
// Verify the bound session before a form can reach the operator.
type wireElicitationCreateParams struct {
	SessionID string `json:"sessionId"`
	// ToolCallID names the provider tool that asks. The form of an MCP server
	// has no tool call.
	ToolCallID      string                 `json:"toolCallId"`
	Mode            string                 `json:"mode"`
	Message         string                 `json:"message"`
	RequestedSchema *wireElicitationSchema `json:"requestedSchema"`
	Meta            map[string]any         `json:"_meta,omitempty"`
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
	boolean         bool
	approval        bool
	multiple        bool
	description     string
	title           string
	message         string
}

// handleCreateElicitation serves the agent's inbound elicitation/create
// callback. It renders form elicitation through the operator clarification
// broker. A form that no operator answered never reads as an operator refusal,
// except for a question tool, where a cancel aborts the tool.
func (p *AgentProcess) handleCreateElicitation(
	ctx context.Context,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	var request wireElicitationCreateParams
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, acpsdk.NewInvalidParams(map[string]any{EventTypeError: err.Error()})
	}
	nativeAgy := compozyconfig.IsNativeAgyACPLaunch(p.Command, p.Args)
	questionTool := nativeAgy || elicitationIsQuestionTool(request)
	if !p.elicitationRequestIsBound(acpsdk.SessionId(request.SessionID)) {
		return p.refuseElicitation(ctx, questionTool, elicitationReasonUnboundSession, nil), nil
	}
	if strings.TrimSpace(request.Mode) != elicitationModeForm {
		return p.refuseElicitation(ctx, questionTool, elicitationReasonUnsupportedMode, nil), nil
	}
	if request.RequestedSchema == nil {
		return nil, acpsdk.NewInvalidParams(map[string]any{EventTypeError: "a form requires requestedSchema"})
	}
	questions, dropped, err := elicitationQuestions(request.Message, *request.RequestedSchema, request.Meta, nativeAgy)
	if err != nil {
		return p.refuseElicitation(
			ctx, questionTool, elicitationReasonUnsupportedForm, err,
			"properties", slices.Sorted(maps.Keys(request.RequestedSchema.Properties)),
		), nil
	}
	if !questionTool {
		showElicitationMessage(questions)
	}
	if len(dropped) > 0 {
		// The supported fields still reach the operator; record what the form lost
		// so an operator can diagnose a provider field this client cannot render.
		p.logElicitationDropped(ctx, dropped)
	}
	answers, outcome, reason, cause := p.askElicitationQuestions(ctx, questions, elicitationIsAsync(request.Meta))
	if outcome != "" {
		if outcome == elicitationOutcomeCancel {
			return p.elicitationOutcome(ctx, outcome, nil), nil
		}
		return p.refuseElicitation(ctx, questionTool, reason, cause), nil
	}
	if elicitationRefused(questions, answers) {
		return p.elicitationOutcome(ctx, elicitationOutcomeDecline, nil), nil
	}
	content, err := elicitationContent(questions, answers)
	if err != nil {
		return p.refuseElicitation(ctx, questionTool, "invalid_answer", err), nil
	}
	// The answer is a valid Accept. Attach the resumed turn only now, so a
	// content-construction failure that turns into a decline cannot leave an
	// orphaned resume sink/bind behind. This still runs before the Accept
	// response is written, so the sink exists before the adapter steers.
	if elicitationIsAsync(request.Meta) {
		p.notifyAsyncElicitationResolved(ctx, asyncClarifyAnswerText(questions, answers), p.asyncElicitationResolved)
	}
	return acpsdk.CreateElicitationResponse{
		Accept: &acpsdk.CreateElicitationAccept{Action: elicitationOutcomeAccept, Content: content},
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

// askElicitationQuestions submits the entire provider form atomically. It
// returns a non-empty outcome when the operator could not answer the whole
// form, with the named reason and the cause that produced it.
func (p *AgentProcess) askElicitationQuestions(
	ctx context.Context,
	questions []elicitationQuestion,
	async bool,
) ([]toolspkg.ClarifyAnswer, string, string, error) {
	asker := p.elicitationAsker
	if asker == nil {
		p.logElicitationDeclined(ctx, "unavailable")
		return nil, elicitationOutcomeDecline, elicitationReasonUnavailable, ErrElicitationUnavailable
	}
	askCtx, cancel := p.elicitationContext(ctx, async)
	defer cancel()
	if len(questions) == 0 || len(questions) > toolspkg.MaxClarifyQuestions {
		p.logElicitationDeclined(ctx, "unsupported_form_size", "question_count", len(questions))
		return nil, elicitationOutcomeDecline, elicitationReasonUnsupportedForm, nil
	}
	question := elicitationForm(questions, async)
	ask := func(q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, string, string, error) {
		answer, err := asker(askCtx, q)
		if err == nil && answer.Fallback {
			err = context.DeadlineExceeded
		}
		if err != nil {
			outcome := p.elicitationErrorOutcome(ctx, askCtx, err)
			p.logElicitationDeclined(ctx, outcome, "error", err)
			return toolspkg.ClarifyAnswer{}, outcome, elicitationErrorReason(err), err
		}
		if answer.Canceled || askCtx.Err() != nil {
			return toolspkg.ClarifyAnswer{}, elicitationOutcomeCancel, "canceled", nil
		}
		if answer.Pending {
			return toolspkg.ClarifyAnswer{}, elicitationOutcomeDecline, "pending", nil
		}
		return answer, "", "", nil
	}
	answer, outcome, reason, cause := ask(question)
	if outcome != "" {
		return nil, outcome, reason, cause
	}
	answers := []toolspkg.ClarifyAnswer{answer}
	if len(questions) > 1 {
		if len(answer.Answers) != len(questions) {
			return nil, elicitationOutcomeDecline, "invalid_answer", nil
		}
		answers = make([]toolspkg.ClarifyAnswer, 0, len(answer.Answers))
		for _, item := range answer.Answers {
			answers = append(answers, toolspkg.ClarifyAnswer{
				Choice:        item.Choice,
				ChoiceIndices: item.ChoiceIndices,
				Text:          item.Text,
			})
		}
	}
	for index, item := range questions {
		answer := &answers[index]
		if !item.needsNote(*answer) {
			continue
		}
		note, outcome, reason, cause := ask(toolspkg.ClarifyQuestion{Question: item.notePrompt, Mode: question.Mode})
		if outcome != "" {
			return nil, outcome, reason, cause
		}
		answer.Text = strings.TrimSpace(note.Text)
	}
	return answers, "", "", nil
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
				Multiple: q.Multiple, TruncatedChoices: q.TruncatedChoices,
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

// elicitationErrorReason names the asker failure a decline reports. The name
// stays stable so a provider reading the decline's _meta can tell an
// unavailable operator channel from a timed-out question.
func elicitationErrorReason(err error) string {
	switch {
	case errors.Is(err, ErrElicitationUnavailable):
		return elicitationReasonUnavailable
	case errors.Is(err, context.DeadlineExceeded):
		return elicitationReasonTimeout
	default:
		return elicitationReasonFailed
	}
}

// refuseElicitation answers a form without an operator answer, with the named
// cause, and records why the operator never saw the form or could not answer it.
func (p *AgentProcess) refuseElicitation(
	ctx context.Context,
	questionTool bool,
	reason string,
	cause error,
	attrs ...any,
) any {
	p.logElicitationDeclined(ctx, reason, append([]any{"error", cause}, attrs...)...)
	outcome := elicitationOutcomeDecline
	if !questionTool && elicitationIsUnanswered(reason) {
		outcome = elicitationOutcomeCancel
	}
	return p.elicitationOutcome(ctx, outcome, elicitationRefusalMeta(reason, cause))
}

// elicitationIsUnanswered reports the causes where no operator decided. An MCP
// server reads decline as the user's refusal, so these causes answer cancel.
func elicitationIsUnanswered(reason string) bool {
	switch reason {
	case elicitationReasonUnavailable, elicitationReasonTimeout, elicitationReasonFailed,
		elicitationReasonUnboundSession, elicitationReasonUnsupportedMode, elicitationReasonUnsupportedForm:
		return true
	default:
		return false
	}
}

// elicitationRefusalMeta carries the host-side cause in the field ACP reserves
// for it. A provider that does not read the field still receives the outcome.
func elicitationRefusalMeta(reason string, cause error) acpsdk.Meta {
	var meta acpsdk.Meta
	if err := meta.Set(elicitationReasonMetaKey, reason); err != nil {
		return nil
	}
	if cause != nil {
		if err := meta.Set("error", cause.Error()); err != nil {
			return meta
		}
	}
	return meta
}

// elicitationOutcome builds the ACP response variant. A canceled request
// context always answers cancel, whatever the caller decided.
func (p *AgentProcess) elicitationOutcome(ctx context.Context, outcome string, meta acpsdk.Meta) any {
	if outcome == elicitationOutcomeCancel || ctx.Err() != nil {
		return acpsdk.CreateElicitationResponse{
			Cancel: &acpsdk.CreateElicitationCancel{
				Action: elicitationOutcomeCancel,
				Meta:   meta,
			},
		}
	}
	return acpsdk.CreateElicitationResponse{
		Decline: &acpsdk.CreateElicitationDecline{
			Action: elicitationOutcomeDecline,
			Meta:   meta,
		},
	}
}

func (p *AgentProcess) logElicitationDropped(ctx context.Context, dropped []string) {
	logger := p.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Log(ctx, slog.LevelWarn, "elicitation.fields_dropped",
		"session_id", p.compozySessionID,
		"acp_session_id", string(p.boundSessionRoute()),
		"properties", dropped,
	)
}

// logElicitationDeclined records one form without an answer, with the session
// ids and a stable reason. A form this client cannot show is a warning, because
// the operator has no other sign of it.
func (p *AgentProcess) logElicitationDeclined(ctx context.Context, reason string, attrs ...any) {
	logger := p.logger
	if logger == nil {
		logger = slog.Default()
	}
	level := slog.LevelInfo
	if reason == elicitationReasonUnsupportedForm || reason == elicitationReasonUnsupportedMode {
		level = slog.LevelWarn
	}
	logger.Log(ctx, level, "elicitation.declined", append([]any{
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
// A marked choice set renders the selected provider values the provider
// receives, so a resume that loses the transport still carries the selection.
func asyncClarifyAnswerText(questions []elicitationQuestion, answers []toolspkg.ClarifyAnswer) string {
	parts := make([]string, 0, len(answers))
	for i, answer := range answers {
		if answer.Fallback {
			continue
		}
		var value string
		switch {
		case i < len(questions) && len(answer.ChoiceIndices) > 0:
			value = asyncClarifyChoiceSetText(questions[i], answer)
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

// asyncClarifyChoiceSetText renders a marked choice set with the provider
// values elicitationContent sends, in the provider's declared order, followed
// by the companion note when the answer carries one.
func asyncClarifyChoiceSetText(question elicitationQuestion, answer toolspkg.ClarifyAnswer) string {
	indices := append([]int(nil), answer.ChoiceIndices...)
	slices.Sort(indices)
	values := make([]string, 0, len(indices))
	for _, index := range indices {
		if index < 0 || index >= len(question.values) {
			continue
		}
		values = append(values, strings.TrimSpace(question.values[index]))
	}
	value := strings.Join(values, ", ")
	if note := strings.TrimSpace(answer.Text); note != "" {
		value = strings.TrimSpace(value + " " + note)
	}
	return value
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
