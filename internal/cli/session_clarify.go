package cli

import (
	"encoding/json"
	"errors"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

const (
	sessionClarifyCommandUse = "clarify"
	sessionClarifyChoiceFlag = "choice"
	sessionClarifyTextFlag   = "text"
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
		choice int
		text   string
	)
	cmd := &cobra.Command{
		Use:   "answer <session-id> <request-id>",
		Short: "Answer one live session question",
		Args:  exactTwoNonBlankArgs(),
		Example: `  # Answer with the first offered choice
  compozy session clarify answer sess_123 req_123 --choice 1

  # Answer a free-text question
  compozy session clarify answer sess_123 req_123 --text "Use the staging workspace"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := sessionClarificationAnswerRequest(cmd, choice, text)
			if err != nil {
				return err
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			answer, err := client.AnswerSessionClarification(
				cmd.Context(),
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
	cmd.Flags().String("answers", "", "Ordered JSON answers with zero-based choice_index or text")
	cmd.Flags().IntVar(&choice, sessionClarifyChoiceFlag, 0, "One-based choice number")
	cmd.Flags().StringVar(&text, sessionClarifyTextFlag, "", "Free-text answer")
	return cmd
}

func sessionClarificationAnswerRequest(
	cmd *cobra.Command,
	choice int,
	text string,
) (ClarificationAnswerRequest, error) {
	hasCancel := cmd.Flags().Changed("cancel")
	hasAnswers := cmd.Flags().Changed("answers")
	if hasCancel || hasAnswers {
		if (hasCancel && hasAnswers) || cmd.Flags().Changed(sessionClarifyChoiceFlag) || cmd.Flags().Changed(sessionClarifyTextFlag) {
			return ClarificationAnswerRequest{}, errors.New("cli: answer forms are mutually exclusive")
		}
		if hasCancel {
			cancel, _ := cmd.Flags().GetBool("cancel")
			if !cancel {
				return ClarificationAnswerRequest{}, errors.New("cli: --cancel must be true")
			}
			return ClarificationAnswerRequest{Cancel: true}, nil
		}
		raw, _ := cmd.Flags().GetString("answers")
		var answers []toolspkg.ClarifyItemAnswerRequest
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&answers); err != nil {
			return ClarificationAnswerRequest{}, err
		}
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			return ClarificationAnswerRequest{}, errors.New("cli: --answers must contain one JSON array")
		}
		if len(answers) < 1 || len(answers) > 20 {
			return ClarificationAnswerRequest{}, errors.New("cli: --answers requires 1 to 20 answers")
		}
		for _, answer := range answers {
			if (answer.ChoiceIndex != nil) == (strings.TrimSpace(answer.Text) != "") || (answer.ChoiceIndex != nil && *answer.ChoiceIndex < 0) {
				return ClarificationAnswerRequest{}, errors.New("cli: each answer requires a nonnegative choice_index or nonblank text")
			}
		}
		return ClarificationAnswerRequest{Answers: answers}, nil
	}
	hasChoice := cmd.Flags().Changed(sessionClarifyChoiceFlag)
	hasText := cmd.Flags().Changed(sessionClarifyTextFlag)
	if hasChoice == hasText {
		return ClarificationAnswerRequest{}, errors.New("cli: exactly one of --choice or --text is required")
	}
	if hasChoice {
		if choice < 1 {
			return ClarificationAnswerRequest{}, errors.New("cli: --choice must be at least 1")
		}
		wireChoice := choice - 1
		return ClarificationAnswerRequest{ChoiceIndex: &wireChoice}, nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ClarificationAnswerRequest{}, errors.New("cli: --text cannot be blank")
	}
	return ClarificationAnswerRequest{Text: text}, nil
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
			return []string{
				item.RequestID,
				item.AgentName,
				item.Question,
				stringOrDash(strings.Join(item.Choices, " | ")),
				stringOrDash(formatTimePtr(item.Deadline)),
			}
		},
		func(item ClarificationPendingRecord) []string {
			return []string{
				item.RequestID,
				item.AgentName,
				item.Question,
				strings.Join(item.Choices, " | "),
				formatTimePtr(item.Deadline),
			}
		},
	)
}

func sessionClarificationAnswerBundle(answer ClarificationAnswerRecord) outputBundle {
	return outputBundle{
		jsonValue: answer,
		human: func() (string, error) {
			return renderHumanSection("Session Question Answered", []keyValue{
				{Label: cliOutcomeValue, Value: stringOrDash(answer.Outcome)},
				{Label: "Request", Value: stringOrDash(answer.RequestID)},
				{Label: "Choice", Value: clarificationHumanChoice(answer)},
				{Label: "Text", Value: stringOrDash(answer.Text)},
				{Label: "Resolved Answer", Value: stringOrDash(answer.ResolvedAnswer)},
				{Label: "Fallback", Value: strconv.FormatBool(answer.Fallback)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"clarification_answer",
				[]string{
					cliOutcomeKey,
					sessionRequestIDKey,
					"choice",
					sessionClarifyTextFlag,
					"resolved_answer",
					"fallback",
				},
				[]string{
					answer.Outcome,
					answer.RequestID,
					clarificationWireChoice(answer),
					answer.Text,
					answer.ResolvedAnswer,
					strconv.FormatBool(answer.Fallback),
				},
			), nil
		},
	}
}

func clarificationHumanChoice(answer ClarificationAnswerRecord) string {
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
