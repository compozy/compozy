package cli

import (
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

const (
	sessionClarifyCommandUse  = "clarify"
	sessionClarifyChoiceFlag  = "choice"
	sessionClarifyChoicesFlag = "choices"
	sessionClarifyTextFlag    = "text"
)

func newSessionClarifyCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   sessionClarifyCommandUse,
		Short: "Manage live session questions",
	}
	cmd.AddCommand(newSessionClarifyPendingCommand(deps))
	cmd.AddCommand(newSessionClarifyAnswerCommand(deps))
	return cmd
}

func newSessionClarifyPendingCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:     "pending <session-id>",
		Short:   "List live questions awaiting an operator answer",
		Args:    exactOneNonBlankArg(),
		Example: "  compozy session clarify pending sess_123 -o json",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			response, err := client.ListSessionClarifications(cmd.Context(), strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionClarificationsBundle(response))
		},
	}
}

func newSessionClarifyAnswerCommand(deps commandDeps) *cobra.Command {
	var (
		choice  int
		choices string
		text    string
	)
	cmd := &cobra.Command{
		Use:   "answer <session-id> <request-id>",
		Short: "Answer or cancel a session questionnaire",
		Args:  exactTwoNonBlankArgs(),
		Example: `  # Answer with the first offered choice
  compozy session clarify answer sess_123 req_123 --choice 1

  # Answer a multiple question with a set of choices
  compozy session clarify answer sess_123 req_123 --choices 1,3,5

  # Answer a multiple question with a set of choices and a note
  compozy session clarify answer sess_123 req_123 --choices 1,3 --text "and the docs"

  # Answer a free-text question
  compozy session clarify answer sess_123 req_123 --text "Use the staging workspace"

  # Submit a complete questionnaire in order
  compozy session clarify answer sess_123 req_123 --answers '[{"choice_index":0},{"text":"Use staging"}]'

  # Dismiss without answering
  compozy session clarify answer sess_123 req_123 --cancel`,
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := sessionClarificationAnswerRequest(cmd, choice, choices, text)
			if err != nil {
				return err
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			answer, err := client.AnswerSessionClarification(
				withClientAgentShell(cmd.Context(), deps),
				strings.TrimSpace(args[0]),
				strings.TrimSpace(args[1]),
				request,
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionClarificationAnswerBundle(answer))
		},
	}
	cmd.Flags().Bool("cancel", false, "Cancel the entire questionnaire")
	cmd.Flags().String(
		"answers",
		"",
		"Ordered JSON answers with zero-based choice_index, choice_indices set or text",
	)
	cmd.Flags().IntVar(&choice, sessionClarifyChoiceFlag, 0, "One-based choice number")
	cmd.Flags().StringVar(
		&choices,
		sessionClarifyChoicesFlag,
		"",
		"Comma-separated one-based choice numbers for a multiple question",
	)
	cmd.Flags().StringVar(&text, sessionClarifyTextFlag, "", "Free-text answer")
	return cmd
}

func sessionClarificationAnswerRequest(
	cmd *cobra.Command,
	choice int,
	choices string,
	text string,
) (ClarificationAnswerRequest, error) {
	if cmd.Flags().Changed("cancel") || cmd.Flags().Changed("answers") {
		return sessionQuestionnaireAnswerRequest(cmd)
	}
	return sessionSingleAnswerRequest(cmd, choice, choices, text)
}

// sessionQuestionnaireAnswerRequest builds the request of a whole questionnaire:
// either the cancellation of the request or its ordered answers.
func sessionQuestionnaireAnswerRequest(cmd *cobra.Command) (ClarificationAnswerRequest, error) {
	hasCancel := cmd.Flags().Changed("cancel")
	hasAnswers := cmd.Flags().Changed("answers")
	if hasCancel && hasAnswers {
		return ClarificationAnswerRequest{}, cliErrorf("cli: answer forms are mutually exclusive")
	}
	if cmd.Flags().Changed(sessionClarifyChoiceFlag) || cmd.Flags().Changed(sessionClarifyChoicesFlag) ||
		cmd.Flags().Changed(sessionClarifyTextFlag) {
		return ClarificationAnswerRequest{}, cliErrorf("cli: answer forms are mutually exclusive")
	}
	if hasCancel {
		cancel, err := cmd.Flags().GetBool("cancel")
		if err != nil {
			return ClarificationAnswerRequest{}, wrapCLIError("cli: read --cancel", err)
		}
		if !cancel {
			return ClarificationAnswerRequest{}, cliErrorf("cli: --cancel must be true")
		}
		return ClarificationAnswerRequest{Cancel: true}, nil
	}
	raw, err := cmd.Flags().GetString("answers")
	if err != nil {
		return ClarificationAnswerRequest{}, wrapCLIError("cli: read --answers", err)
	}
	return decodeQuestionnaireAnswers(raw)
}

// sessionSingleAnswerRequest builds the request of one question: a single
// choice, a marked set of choices, or written text.
func sessionSingleAnswerRequest(
	cmd *cobra.Command,
	choice int,
	choices string,
	text string,
) (ClarificationAnswerRequest, error) {
	hasChoice := cmd.Flags().Changed(sessionClarifyChoiceFlag)
	hasChoices := cmd.Flags().Changed(sessionClarifyChoicesFlag)
	hasText := cmd.Flags().Changed(sessionClarifyTextFlag)
	if hasChoice && (hasChoices || hasText) {
		return ClarificationAnswerRequest{}, cliErrorf("cli: --choice cannot be combined with --choices or --text")
	}
	if !hasChoice && !hasChoices && !hasText {
		return ClarificationAnswerRequest{}, cliErrorf("cli: exactly one of --choice, --choices or --text is required")
	}
	if hasChoice {
		if choice < 1 {
			return ClarificationAnswerRequest{}, cliErrorf("cli: --choice must be at least 1")
		}
		wireChoice := choice - 1
		return ClarificationAnswerRequest{ChoiceIndex: &wireChoice}, nil
	}
	if hasChoices {
		indices, err := parseClarifyChoiceSet(choices)
		if err != nil {
			return ClarificationAnswerRequest{}, err
		}
		request := ClarificationAnswerRequest{ChoiceIndices: indices}
		// A multiple question accepts a marked set with a free-text companion.
		// The daemon enforces the question's own ChoicesOnly rule.
		if hasText {
			trimmed := strings.TrimSpace(text)
			if trimmed == "" {
				return ClarificationAnswerRequest{}, cliErrorf("cli: --text cannot be blank")
			}
			request.Text = trimmed
		}
		return request, nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ClarificationAnswerRequest{}, cliErrorf("cli: --text cannot be blank")
	}
	return ClarificationAnswerRequest{Text: text}, nil
}

// parseClarifyChoiceSet converts a comma-separated list of one-based choice
// numbers to the zero-based indices the API accepts.
func parseClarifyChoiceSet(raw string) ([]int, error) {
	parts := strings.Split(raw, ",")
	indices := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, cliErrorf("cli: --choices must be a comma-separated list of numbers")
		}
		choice, err := strconv.Atoi(part)
		if err != nil {
			return nil, wrapCLIError("cli: --choices values must be numbers: %q", err, part)
		}
		if choice < 1 {
			return nil, cliErrorf("cli: --choices values are one-based and must be at least 1")
		}
		index := choice - 1
		if _, duplicate := seen[index]; duplicate {
			return nil, cliErrorf("cli: --choices repeats %d", choice)
		}
		seen[index] = struct{}{}
		indices = append(indices, index)
	}
	return indices, nil
}

func decodeQuestionnaireAnswers(raw string) (ClarificationAnswerRequest, error) {
	var answers []toolspkg.ClarifyItemAnswerRequest
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&answers); err != nil {
		return ClarificationAnswerRequest{}, wrapCLIError("cli: decode --answers", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ClarificationAnswerRequest{}, cliErrorf("cli: --answers must contain one JSON array")
	}
	if len(answers) < 1 || len(answers) > toolspkg.MaxClarifyQuestions {
		return ClarificationAnswerRequest{}, cliErrorf("cli: --answers requires 1 to 20 answers")
	}
	for _, answer := range answers {
		if err := validateClarificationItemAnswer(answer); err != nil {
			return ClarificationAnswerRequest{}, err
		}
	}
	return ClarificationAnswerRequest{Answers: answers}, nil
}

// validateClarificationItemAnswer checks the shape of one questionnaire item
// answer before it reaches the daemon. A marked set answers a multiple
// question, and it may carry a free-text companion; the daemon enforces the
// question's own rules.
func validateClarificationItemAnswer(answer toolspkg.ClarifyItemAnswerRequest) error {
	hasChoice := answer.ChoiceIndex != nil
	hasChoices := len(answer.ChoiceIndices) > 0
	hasText := strings.TrimSpace(answer.Text) != ""
	if hasChoice && hasChoices {
		return cliErrorf("cli: each answer accepts a choice_index or a choice_indices set, not both")
	}
	if hasChoice && *answer.ChoiceIndex < 0 {
		return cliErrorf("cli: each answer requires a nonnegative choice_index")
	}
	for _, index := range answer.ChoiceIndices {
		if index < 0 {
			return cliErrorf("cli: each answer requires nonnegative choice_indices")
		}
	}
	if hasChoices {
		return nil
	}
	if hasChoice == hasText {
		return cliErrorf("cli: each answer requires a nonnegative choice_index, a choice_indices set or nonblank text")
	}
	return nil
}

func clarificationColumns(item ClarificationPendingRecord, format OutputFormat) (string, string) {
	label := item.Question
	if item.Description != "" {
		label += " — " + item.Description
	}
	choices := strings.Join(item.Choices, " | ")
	if len(item.Questions) > 0 {
		questions := make([]string, len(item.Questions))
		options := make([]string, 0, len(item.Questions))
		for i, question := range item.Questions {
			number := strconv.Itoa(i+1) + ". "
			questions[i] = number + question.Question
			if question.Description != "" {
				questions[i] += " — " + question.Description
			}
			if len(question.Choices) > 0 {
				options = append(options, number+strings.Join(question.Choices, " | "))
			}
		}
		label, choices = strings.Join(questions, " / "), strings.Join(options, " / ")
	}
	if item.Mode == toolspkg.ClarifyModeNonblocking {
		label = format.label("[Optional] ") + label
	}
	return label, choices
}

func sessionClarificationsBundle(response ClarificationsRecord) outputBundle {
	return listBundle(
		response,
		response.Clarifications,
		"Pending Session Questions",
		[]string{"REQUEST ID", cliAgentHeader, "QUESTION", "CHOICES", "DEADLINE"},
		"clarifications",
		[]string{sessionRequestIDKey, "agent_name", "question", "choices", "deadline"},
		func(item ClarificationPendingRecord) []string {
			label, choices := clarificationColumns(item, OutputHuman)
			return []string{
				item.RequestID,
				item.AgentName,
				label,
				stringOrDash(choices),
				stringOrDash(humanTimePtr(item.Deadline)),
			}
		},
		func(item ClarificationPendingRecord) []string {
			label, choices := clarificationColumns(item, OutputToon)
			return []string{
				item.RequestID,
				item.AgentName,
				label,
				choices,
				formatTimePtr(item.Deadline),
			}
		},
	)
}

func sessionClarificationAnswerBundle(answer ClarificationAnswerRecord) outputBundle {
	return outputBundle{
		jsonValue: answer,
		human: func() (string, error) {
			fields := []keyValue{
				{Label: cliOutcomeValue, Value: stringOrDash(humanLabel(answer.Outcome))},
				{Label: "Request", Value: stringOrDash(answer.RequestID)},
			}
			if answer.Canceled {
				return renderHumanSection("Session Question Canceled", fields), nil
			}
			fields = append(fields,
				keyValue{Label: "Choice", Value: clarificationHumanChoice(answer)},
				keyValue{Label: "Text", Value: stringOrDash(answer.Text)},
				keyValue{Label: "Resolved Answer", Value: stringOrDash(answer.ResolvedAnswer)},
				keyValue{Label: "Fallback", Value: humanBool(answer.Fallback)},
			)
			return renderHumanSection("Session Question Answered", fields), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"clarification_answer",
				[]string{
					cliOutcomeKey,
					sessionRequestIDKey,
					"choice",
					sessionClarifyChoicesFlag,
					sessionClarifyTextFlag,
					"resolved_answer",
					"fallback",
				},
				[]string{
					answer.Outcome,
					answer.RequestID,
					clarificationWireChoice(answer),
					clarificationWireChoices(answer),
					answer.Text,
					answer.ResolvedAnswer,
					strconv.FormatBool(answer.Fallback),
				},
			), nil
		},
	}
}

func clarificationHumanChoice(answer ClarificationAnswerRecord) string {
	if len(answer.ChoiceIndices) > 0 {
		values := make([]string, 0, len(answer.ChoiceIndices))
		for _, index := range answer.ChoiceIndices {
			values = append(values, strconv.Itoa(index+1))
		}
		return strings.Join(values, ", ")
	}
	if answer.Choice == nil {
		return "-"
	}
	return strconv.Itoa(*answer.Choice + 1)
}

func clarificationWireChoice(answer ClarificationAnswerRecord) string {
	if answer.Choice == nil {
		return ""
	}
	return strconv.Itoa(*answer.Choice)
}

func clarificationWireChoices(answer ClarificationAnswerRecord) string {
	if len(answer.ChoiceIndices) == 0 {
		return ""
	}
	values := make([]string, 0, len(answer.ChoiceIndices))
	for _, index := range answer.ChoiceIndices {
		values = append(values, strconv.Itoa(index))
	}
	return strings.Join(values, ",")
}
