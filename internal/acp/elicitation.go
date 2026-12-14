package acp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	// elicitationReasonMetaKey names the stable cause inside a decline's _meta.
	elicitationReasonMetaKey = "reason"
	// elicitationReason* name the asker failures a decline reports.
	elicitationReasonUnavailable = "unavailable"
	elicitationReasonTimeout     = "timeout"
	elicitationReasonFailed      = "ask_failed"
)

var (
	// ErrElicitationUnavailable reports that no operator can answer a provider
	// elicitation for this session, so the agent receives an explicit decline.
	ErrElicitationUnavailable = errors.New("acp: operator elicitation is unavailable")
	// ErrElicitationUnsupported reports a form this client cannot render.
	ErrElicitationUnsupported = errors.New("acp: elicitation form is not representable")
)

// ElicitationAsker delivers one provider question to the operator. It blocks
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
	multiple        bool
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
	questions, dropped, err := elicitationQuestions(
		request.Message, request.RequestedSchema, request.Meta,
		compozyconfig.IsNativeAgyACPLaunch(p.Command, p.Args),
	)
	if err != nil {
		return p.declineElicitation(ctx, "unsupported_form", err), nil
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
		return p.declineElicitation(ctx, reason, cause), nil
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
		p.notifyAsyncElicitationResolved(ctx, asyncClarifyAnswerText(questions, answers))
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

// askElicitationQuestions asks each rendered question in order. It returns a
// non-empty outcome when the operator could not answer the whole form, with the
// named reason and the cause that produced it.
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
	answers := make([]toolspkg.ClarifyAnswer, 0, len(questions))
	for _, question := range questions {
		answer, err := asker(askCtx, question.question)
		if err == nil && answer.Fallback {
			err = context.DeadlineExceeded
		}
		if err != nil {
			outcome := p.elicitationErrorOutcome(ctx, askCtx, err)
			p.logElicitationDeclined(ctx, outcome, "error", err)
			return nil, outcome, elicitationErrorReason(err), err
		}
		// When the operator picks the catch-all option (e.g., "None of the above")
		// without inline text, prompt once for the paired optional note field.
		if question.notePrompt != "" && question.noneOptionIndex >= 0 &&
			answer.Choice != nil && *answer.Choice == question.noneOptionIndex &&
			strings.TrimSpace(answer.Text) == "" {
			noteAnswer, noteErr := asker(askCtx, toolspkg.ClarifyQuestion{Question: question.notePrompt})
			if noteErr == nil && noteAnswer.Fallback {
				noteErr = context.DeadlineExceeded
			}
			if noteErr != nil {
				outcome := p.elicitationErrorOutcome(ctx, askCtx, noteErr)
				p.logElicitationDeclined(ctx, outcome, "error", noteErr)
				return nil, outcome, elicitationErrorReason(noteErr), noteErr
			}
			answer.Text = strings.TrimSpace(noteAnswer.Text)
		}
		answers = append(answers, answer)
	}
	return answers, "", "", nil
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

// declineElicitation answers decline with the named cause and records why the
// operator never saw the form or could not answer it.
func (p *AgentProcess) declineElicitation(ctx context.Context, reason string, cause error) any {
	p.logElicitationDeclined(ctx, reason, "error", cause)
	return p.elicitationOutcome(ctx, elicitationOutcomeDecline, elicitationDeclineMeta(reason, cause))
}

// elicitationDeclineMeta carries the host-side cause in the only field ACP
// reserves on decline. Providers that do not read it still receive a decline;
// the data stays available for those that do.
func elicitationDeclineMeta(reason string, cause error) map[string]any {
	meta := map[string]any{elicitationReasonMetaKey: reason}
	if cause != nil {
		meta["error"] = cause.Error()
	}
	return meta
}

// elicitationOutcome builds the ACP response variant. A canceled request
// context always answers cancel, whatever the caller decided.
func (p *AgentProcess) elicitationOutcome(ctx context.Context, outcome string, meta map[string]any) any {
	if outcome == elicitationOutcomeCancel || ctx.Err() != nil {
		return acpsdk.UnstableCreateElicitationResponse{
			Cancel: &acpsdk.UnstableCreateElicitationCancel{Action: elicitationOutcomeCancel},
		}
	}
	return acpsdk.UnstableCreateElicitationResponse{
		Decline: &acpsdk.UnstableCreateElicitationDecline{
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
func (p *AgentProcess) notifyAsyncElicitationResolved(ctx context.Context, answerText string) {
	if p.asyncElicitationResolved == nil {
		return
	}
	if err := p.asyncElicitationResolved(ctx, p, answerText); err != nil {
		logger := p.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Log(ctx, slog.LevelWarn, "elicitation.async_resume_attach_failed",
			"session_id", p.compozySessionID,
			"acp_session_id", string(p.boundSessionRoute()),
			"error", err.Error(),
		)
	}
}
