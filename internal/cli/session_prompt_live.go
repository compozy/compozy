package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/acp"
	"github.com/spf13/cobra"
)

// promptToolNameWidth keeps a long shell command on one line.
const promptToolNameWidth = 100

const (
	promptPermissionLine = "The agent waits for a permission: %s. Answer in the app or run " +
		"`compozy session approve %s --request-id %s --decision allow-once`."
	promptStoppedInTurn = "The turn continues in the session. To read it, run `compozy session history %[1]s`. " +
		"To stop it, run `compozy session prompt-cancel %[1]s`."
	promptStoppedBeforeTurn = "The daemon can still run the message %[1]s. To look for it, run " +
		"`compozy session history %[2]s`. To stop its turn, run `compozy session prompt-cancel %[2]s`."
	promptAnswerIncomplete = "The answer can be incomplete. To read the complete turn of the message %s, run " +
		"`compozy session history %s`."
)

type sessionPromptObserverKey struct{}

// withSessionPromptObserver reports each event of a prompt when it arrives. The record of the prompt
// still has all events.
func withSessionPromptObserver(ctx context.Context, observe func(*AgentEventRecord) error) context.Context {
	return context.WithValue(ctx, sessionPromptObserverKey{}, observe)
}

func observeSessionPromptEvent(ctx context.Context, event *AgentEventRecord) error {
	observe, ok := ctx.Value(sessionPromptObserverKey{}).(func(*AgentEventRecord) error)
	if !ok {
		return nil
	}
	return observe(event)
}

// sessionPromptLiveOutput shows one turn to a person. The answer goes to stdout when it arrives and the
// state of the turn goes to stderr, so a pipe gets only the answer.
type sessionPromptLiveOutput struct {
	cmd       *cobra.Command
	mode      OutputFormat
	sessionID string
	messageID string
	events    int
	openLine  bool
	thinking  bool
	tools     map[string]bool
}

func newSessionPromptLiveOutput(
	cmd *cobra.Command, mode OutputFormat, sessionID, messageID string,
) *sessionPromptLiveOutput {
	return &sessionPromptLiveOutput{
		cmd: cmd, mode: mode, sessionID: sessionID, messageID: messageID, tools: make(map[string]bool),
	}
}

func (o *sessionPromptLiveOutput) context() context.Context {
	if o.mode != OutputHuman {
		return o.cmd.Context()
	}
	return withSessionPromptObserver(o.cmd.Context(), o.observe)
}

// shows reports a prompt with a turn. A queued message, a goal and a side chat have their own output.
func (o *sessionPromptLiveOutput) shows(record *SessionPromptRecord, err error) bool {
	return o.mode == OutputHuman && (err != nil || record.Prompt.Status == "" && len(record.Events) > 0)
}

func (o *sessionPromptLiveOutput) observe(event *AgentEventRecord) error {
	o.events++
	if event.Type == acp.EventTypeAgentMessage {
		return o.writeAnswer(event.Text)
	}
	thinking := event.Type == acp.EventTypeThought
	if thinking && o.thinking {
		return nil
	}
	line := o.statusLine(event)
	if line == "" {
		return nil
	}
	o.thinking = thinking
	if err := o.endAnswerLine(); err != nil {
		return err
	}
	o.cmd.PrintErrln(line)
	return nil
}

func (o *sessionPromptLiveOutput) statusLine(event *AgentEventRecord) string {
	switch event.Type {
	case acp.EventTypeThought:
		return humanLabel("Thinking.")
	case acp.EventTypeToolCall, acp.EventTypeToolResult:
		return o.toolLine(event)
	case acp.EventTypePermission:
		if event.Decision != "" && event.Decision != string(acp.PermissionDecisionPending) {
			return ""
		}
		return fmt.Sprintf(humanLabel(promptPermissionLine),
			singleLineText(cmp.Or(event.Title, event.Resource)), o.sessionID, event.RequestID)
	case acp.EventTypeRuntimeProgress, acp.EventTypeRuntimeWarning, acp.EventTypeRuntimeRecoveryStarted,
		acp.EventTypeRuntimeRecoverySucceeded, acp.EventTypeRuntimeRecoveryExhausted:
		return singleLineText(event.Text)
	case acp.EventTypeDone:
		reason := cmp.Or(string(event.PromptStopReason), event.StopReason)
		if reason == "" || reason == string(acp.PromptStopReasonEndTurn) {
			return ""
		}
		return fmt.Sprintf(humanLabel("The turn stopped: %s."), humanLabel(reason))
	default:
		return ""
	}
}

// toolLine names a tool call one time. An agent sends many updates for one call and can name it late.
func (o *sessionPromptLiveOutput) toolLine(event *AgentEventRecord) string {
	name := shortenHumanTableCell(singleLineText(event.Title), promptToolNameWidth)
	if o.tools[event.ToolCallID] || name == "" && event.Type == acp.EventTypeToolCall {
		return ""
	}
	if event.ToolCallID != "" {
		o.tools[event.ToolCallID] = true
	}
	return fmt.Sprintf(humanLabel("Tool: %s"), cmp.Or(name, stringOrDash(event.ToolCallID)))
}

// writeAnswer removes control characters, because the text of an agent must not control a terminal.
func (o *sessionPromptLiveOutput) writeAnswer(text string) error {
	text = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			return -1
		}
		return char
	}, text)
	if text == "" {
		return nil
	}
	o.thinking = false
	o.openLine = !strings.HasSuffix(text, "\n")
	_, err := io.WriteString(o.cmd.OutOrStdout(), text)
	return err
}

func (o *sessionPromptLiveOutput) endAnswerLine() error {
	if !o.openLine {
		return nil
	}
	return o.writeAnswer("\n")
}

// finish keeps what arrived and, after a failure, tells a person where the turn is. The daemon runs the
// turn without this command.
func (o *sessionPromptLiveOutput) finish(events []AgentEventRecord, err error) error {
	if o.events == 0 {
		// A client without a live stream reports its events only in the record.
		for i := range events {
			if outputErr := o.observe(&events[i]); outputErr != nil {
				return errors.Join(err, outputErr)
			}
		}
	}
	if outputErr := o.endAnswerLine(); outputErr != nil {
		return errors.Join(err, outputErr)
	}
	stopped := errors.Is(o.cmd.Context().Err(), context.Canceled)
	switch {
	case err == nil:
		return nil
	case stopped && o.events > 0:
		o.cmd.PrintErrln(fmt.Sprintf(humanLabel(promptStoppedInTurn), o.sessionID))
	case stopped:
		o.cmd.PrintErrln(fmt.Sprintf(humanLabel(promptStoppedBeforeTurn), o.messageID, o.sessionID))
	case o.events > 0:
		o.cmd.PrintErrln(fmt.Sprintf(humanLabel(promptAnswerIncomplete), o.messageID, o.sessionID))
	}
	if stopped {
		return stoppedByUserError(o.cmd.Context().Err())
	}
	return err
}

func singleLineText(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(char rune) bool {
		return unicode.IsSpace(char) || unicode.IsControl(char)
	}), " ")
}
