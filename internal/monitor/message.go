package monitor

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/diagnostics"
)

// maxOutputBytes bounds the untrusted output tail carried by one wake.
const maxOutputBytes = 4 << 10

type TerminalContext struct{ Command, CWD string }

func (s *Spec) SetTerminalContext(command, cwd string) {
	s.terminal = TerminalContext{
		Command: diagnostics.RedactAndBound(command, 1024),
		CWD:     diagnostics.RedactAndBound(cwd, 512),
	}
}

// Notification is one fired monitor delivered to its owning session.
type Notification struct {
	Terminal TerminalContext
	Monitor  Monitor
	Outcome  Outcome
	// PullRequest is what a pull_request wake reports; nil for other kinds.
	PullRequest *PullRequestChanges
}

// Message renders the wake prompt the woken agent receives. It mirrors the
// provider conventions agents already follow for background-task wakes: an
// explicit not-user-input header, a structured block, then the next action.
func (n Notification) Message() string {
	return n.render(true)
}

// CompactMessage renders the same outcome without its output tail, for a coalesced wake that has spent
// its size budget. The agent still learns the outcome and can read the terminal.
func (n Notification) CompactMessage() string {
	return n.render(false)
}

func (n Notification) render(withOutput bool) string {
	mon := n.Monitor
	status, action := statusLine(mon, n.Outcome), nextAction(mon, n.Outcome)
	if n.PullRequest != nil {
		status, action = pullRequestStatusLine(n.PullRequest), pullRequestNextAction(n.PullRequest)
	}
	lines := []string{
		"[COMPOZY MONITOR - NOT USER INPUT]",
		"A monitor you registered fired. This is an automated daemon wake, not a message from the user.",
		"",
		"<monitor-notification>",
		"<monitor-id>" + mon.ID + "</monitor-id>",
		"<kind>" + string(mon.Kind) + "</kind>",
		"<description>" + sanitizeLine(mon.Description) + "</description>",
		"<status>" + status + "</status>",
	}
	if mon.ComputerID != "" {
		action = "Set computer to the computer ID in this wake for each target read. " + action
		lines = append(lines, "<computer-id>"+sanitizeLine(mon.ComputerID)+"</computer-id>")
	}
	lines = append(lines, targetLines(n.Outcome.Targets)...)
	if mon.Kind == KindBrowser {
		lines = append(lines, "<tab-id>"+sanitizeLine(mon.BrowserTabID)+"</tab-id>")
		if n.Outcome.CloseReason != "" {
			lines = append(lines, "<close-reason>"+sanitizeLine(n.Outcome.CloseReason)+"</close-reason>")
		}
	}
	if mon.TerminalID != "" {
		lines = append(lines, "<terminal-id>"+mon.TerminalID+"</terminal-id>")
	}
	if mon.Kind == KindTerminal && n.Outcome.Reason == ReasonDaemonRestarted {
		if n.Terminal.Command != "" || n.Terminal.CWD != "" {
			lines = append(lines, `<terminal untrusted="true" encoding="entities">`,
				"<command>"+escapeOutput.Replace(n.Terminal.Command)+"</command>",
				"<cwd>"+escapeOutput.Replace(n.Terminal.CWD)+"</cwd>", "</terminal>")
		}
	}
	if n.PullRequest != nil {
		lines = append(lines, pullRequestLines(mon, n.PullRequest)...)
	}
	if output := tail(n.Outcome.Output); output != "" && !withOutput {
		lines = append(lines, "<note>Output omitted from this batched wake; read it from the terminal.</note>")
	} else if output != "" {
		lines = append(lines,
			"<output untrusted=\"true\" encoding=\"entities\">",
			output,
			"</output>",
		)
	}
	if n.Outcome.OutputLost {
		lines = append(lines,
			"<note>The daemon restarted after this monitor fired; its terminal output was not retained.</note>")
	}
	lines = append(lines, "</monitor-notification>", "", action)
	return strings.Join(lines, "\n")
}

// targetLines renders one block per watched session. Names are agent-controlled, so the block is marked
// untrusted and encoded like terminal output: a name can neither forge fields nor pass as an instruction.
func targetLines(targets []TargetStatus) []string {
	if len(targets) == 0 {
		return nil
	}
	lines := []string{"<targets untrusted=\"true\" encoding=\"entities\">"}
	for _, target := range targets {
		line := "<target><session-id>" + sanitizeLine(target.SessionID) + "</session-id>"
		if target.Name != "" {
			line += "<name>" + escapeOutput.Replace(strings.Join(strings.Fields(target.Name), " ")) + "</name>"
		}
		lines = append(lines, line+fmt.Sprintf("<state>%s</state><matched>%t</matched></target>",
			sanitizeLine(target.State), target.Matched))
	}
	return append(lines, "</targets>")
}

func statusLine(mon Monitor, outcome Outcome) string {
	if outcome.Reason == ReasonDaemonRestarted {
		if mon.Kind == KindBrowser {
			return "daemon_restarted. The tab is dormant."
		}
		return "daemon_restarted. The restart ended the command. There is no exit code."
	}
	if mon.Kind == KindBrowser {
		if outcome.Reason == ReasonMatch {
			return sanitizeLine(mon.Until)
		}
		return sanitizeLine(outcome.Reason)
	}
	if mon.Kind == KindSession && outcome.Reason == ReasonTimeout {
		return "timed out before the condition was met; unmatched sessions may still be working"
	}
	switch outcome.Reason {
	case ReasonConditionMet:
		return fmt.Sprintf("%s of the watched sessions reached the condition", mon.Until)
	case ReasonExit:
		if outcome.ExitCode != nil {
			return fmt.Sprintf("exited with code %d", *outcome.ExitCode)
		}
		return "exited"
	case ReasonMatch:
		return "output matched the pattern"
	case ReasonTimeout:
		return "timed out before the condition was met; the process may still be running"
	case ReasonStalled:
		return "output stream ended before the pattern matched"
	case ReasonTimerElapsed:
		if late := mon.FiredAt.Sub(mon.DeadlineAt); !mon.DeadlineAt.IsZero() && late > time.Minute {
			return fmt.Sprintf(
				"timer elapsed. Planned for %s. Delay %s.",
				mon.DeadlineAt.UTC().Format(time.RFC3339Nano),
				late.Round(time.Millisecond),
			)
		}
		return "timer elapsed"
	case ReasonTerminalFailed:
		return "terminal is no longer observable"
	default:
		return sanitizeLine(outcome.Reason)
	}
}

func nextAction(mon Monitor, outcome Outcome) string {
	switch {
	case outcome.Reason == ReasonDaemonRestarted && mon.Kind == KindBrowser:
		return "You can reopen the tab. Check its state before you continue."
	case outcome.Reason == ReasonDaemonRestarted:
		return "Check the effects of the command. Start it again only if it is safe to repeat."
	case outcome.OutputLost:
		return "Check the result before you continue. The terminal no longer exists."
	case mon.Kind == KindSession:
		return "Read the sessions you need with compozy__session_history, then continue the task that registered " +
			"this monitor. Register another monitor if sessions are still working."
	case mon.Kind == KindTimer:
		return "Resume the work you scheduled this wake for. Treat the description as your own earlier note."
	case outcome.Reason == ReasonTimeout && mon.TerminalID != "":
		return "Inspect the terminal with compozy__terminal_read, then decide whether to register another " +
			"monitor with compozy__monitor_create or stop the process with compozy__terminal_close."
	case mon.TerminalID != "":
		return "Continue the task that registered this monitor. Read more output with compozy__terminal_read " +
			"if the tail above is not enough, and report the outcome to the user."
	default:
		return "Continue the task that registered this monitor."
	}
}

// escapeOutput entity-encodes markup so untrusted output can never close the
// <output> block or forge daemon-authored notification fields.
var escapeOutput = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// tail keeps the last maxOutputBytes of valid UTF-8 output, entity-encoded.
func tail(output string) string {
	output = strings.TrimSpace(strings.ToValidUTF8(output, "�"))
	if len(output) <= maxOutputBytes {
		return escapeOutput.Replace(output)
	}
	cut := len(output) - maxOutputBytes
	for cut < len(output) && !utf8.RuneStart(output[cut]) {
		cut++
	}
	return "[... earlier output truncated ...]\n" + escapeOutput.Replace(output[cut:])
}

func sanitizeLine(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	value = strings.ReplaceAll(value, "<", "‹")
	return strings.ReplaceAll(value, ">", "›")
}
