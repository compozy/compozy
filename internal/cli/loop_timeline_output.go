package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func loopEventsOutputBundle(page contract.LoopTimelineResponse, entries []looppkg.TimelineEntry) outputBundle {
	copyPage := page
	copyPage.Entries = entries
	bundle := listBundle(
		copyPage,
		entries,
		"Loop events",
		[]string{sequenceHeader, loopRoundHeader, cliEventHeader},
		"loop_events",
		[]string{"seq", resourceKindKey, loopGenerationKey, loopNodeIDJSONKey, cliOutputTitleKey, "at"},
		OutputHuman.loopEventRow,
		loopEventTOONRow,
	)
	bundle.human = func() (string, error) {
		rows := make([][]string, 0, len(entries))
		for _, entry := range entries {
			rows = append(rows, OutputHuman.loopEventRow(entry))
		}
		return renderLoopReadTable([]string{sequenceHeader, loopRoundHeader, "EVENT"}, rows), nil
	}
	return bundle
}

func (format OutputFormat) loopEventRow(entry looppkg.TimelineEntry) []string {
	round := "—"
	if entry.Generation > 0 {
		round = "g" + strconv.FormatInt(entry.Generation, 10)
	}
	title := entry.Title
	if format == OutputHuman && usePortuguese() {
		title = humanLoopEventTitle(entry)
	}
	return []string{strconv.FormatInt(entry.Seq, 10), round, title}
}

func loopEventTOONRow(entry looppkg.TimelineEntry) []string {
	return []string{
		strconv.FormatInt(entry.Seq, 10),
		string(entry.Kind),
		strconv.FormatInt(entry.Generation, 10),
		string(entry.NodeID),
		entry.Title,
		entry.At.Format("2006-01-02T15:04:05Z07:00"),
	}
}

func loopTimelinePositionError(message string) error {
	const pattern = "position %d is beyond this run's history (head: %d)"
	var position, head int64
	if _, err := fmt.Sscanf(message, pattern, &position, &head); err == nil &&
		fmt.Sprintf(pattern, position, head) == message {
		return cliErrorf(pattern, position, head)
	}
	return errors.New(message)
}

func humanLoopEventTitle(entry looppkg.TimelineEntry) string {
	title := entry.Title
	if loopFollowHeartbeatKind(entry.Kind) {
		if label, total, ok := strings.CutLast(title, " ×"); ok {
			if count, err := strconv.ParseInt(total, 10, 64); err == nil {
				return OutputHuman.domainLabel(loopEventDomain, label) + " ×" + humanNumber(count)
			}
		}
	}
	switch entry.Kind {
	case looppkg.RunEventGateVerdict, looppkg.RunEventNeedsApproval:
		return humanLoopApprovalTitle(title)
	case looppkg.RunEventGenerationStarted:
		if entry.Generation > 0 && title == fmt.Sprintf("Round %d started", entry.Generation) {
			return fmt.Sprintf(humanLabel("Round %s started"), humanNumber(entry.Generation))
		}
	case looppkg.RunEventStatusChanged:
		if status, ok := strings.CutPrefix(title, "Run is now "); ok {
			return fmt.Sprintf(humanLabel("Run is now %s"), humanLoopValue(status))
		}
	case looppkg.RunEventRunForked:
		if id, ok := strings.CutPrefix(title, "Run forked to "); ok {
			return fmt.Sprintf(humanLabel("Run forked to %s"), id)
		}
	}
	if entry.NodeID != "" {
		if state, ok := strings.CutPrefix(title, "Step "+string(entry.NodeID)+" "); ok {
			if label, found := portugueseOutput()["loop_step."+state]; found {
				return fmt.Sprintf(label, entry.NodeID)
			}
		}
	}
	return OutputHuman.domainLabel(loopEventDomain, title)
}

const loopEventDomain = "loop_event."

func humanLoopApprovalTitle(title string) string {
	rest, ok := strings.CutPrefix(title, "Approval ")
	if !ok {
		return OutputHuman.domainLabel(loopEventDomain, title)
	}
	id, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return title
	}
	if rest == id+" is waiting" {
		return fmt.Sprintf(humanLabel("Approval %s is waiting"), id)
	}
	if verdict, ok := strings.CutPrefix(rest, id+": "); ok {
		return fmt.Sprintf(humanLabel("Approval %s: %s"), id, OutputHuman.domainLabel("loop_verdict.", verdict))
	}
	return title
}
