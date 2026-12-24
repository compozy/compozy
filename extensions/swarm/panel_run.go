package swarm

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	roleRun       = "run"
	roleTimeSplit = "time_split"
	runTimeline   = "run"
	runTimeSplit  = "time-split"
)

// runFacts summarizes the full run. It has no work intervals before the first turn.
type runFacts struct {
	From, To int64
	Work     []runInterval
	Split    timeSplit
	// Waits has each wait of the run, also the ones that ended.
	Waits []waitEdge
}

// loadRunFacts counts an active turn, a wait and the presence of a member until the current minute.
// So an open panel gets at most one change of these blocks in a minute without other news.
func loadRunFacts(ctx context.Context, q feedQuery, r *statusResult, now time.Time) (runFacts, error) {
	start := panelTime(r.createdAt)
	end := now.Truncate(time.Minute)
	var finished string
	var firstWait int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(s.finished_at, ''), COALESCE((SELECT MIN(seq) FROM messages
		WHERE swarm_id = s.id AND kind = 'blocked'), 0) FROM swarms s WHERE s.id = ?`, r.SwarmID).
		Scan(&finished, &firstWait)
	if err != nil {
		return runFacts{}, fmt.Errorf("swarm %s: read the time of the run: %w", r.SwarmID, err)
	}
	if finished != "" {
		end = panelTime(finished)
	}
	turns, err := loadRunTurns(ctx, q, r.SwarmID, end)
	if err != nil || len(turns) == 0 {
		return runFacts{}, err
	}
	run := runFacts{From: turns[0].From, To: end.UnixMilli()}
	if !start.IsZero() {
		run.From = min(run.From, start.UnixMilli())
	}
	for _, turn := range turns {
		run.From, run.To = min(run.From, turn.From), max(run.To, turn.To)
	}
	run.To = max(run.To, run.From+1)
	var waits []runInterval
	if firstWait > 0 {
		messages, err := loadWaitMessages(ctx, q, r.SwarmID, firstWait)
		if err != nil {
			return runFacts{}, err
		}
		run.Waits = traceWaits(r.Members, messages)
		waits = waitIntervals(run.Waits, time.UnixMilli(run.To))
	}
	run.Work = summarizeRun(turns, runIntervalLimit)
	run.Split = splitTime(memberPresence(r.Members, run), turns, waits)
	return run, nil
}

func memberPresence(members []memberSummary, run runFacts) []runInterval {
	var presence []runInterval
	for i := range members {
		m := &members[i]
		if m.Kind == roleLead || !rosterVisible(*m) {
			continue
		}
		interval := runInterval{Lane: m.Name, From: max(m.addStartedMS, run.From), To: run.To}
		if m.retiredAt != nil {
			interval.To = min(interval.To, panelTime(*m.retiredAt).UnixMilli())
		}
		if interval.To > interval.From {
			presence = append(presence, interval)
		}
	}
	return presence
}

// runBlock has one lane for each participant. The caller gives an ID, because two tabs show the run.
func runBlock(r *statusResult, id string) (contracts.PanelBlock, bool) {
	if len(r.run.Work) == 0 {
		return contracts.PanelBlock{}, false
	}
	working := make(map[string]bool)
	block := contracts.PanelBlock{
		ID: id, Role: roleRun, Title: r.locale.text("swarm_run"),
		Range: &contracts.PanelRange{From: r.run.From, To: r.run.To},
	}
	for i := range r.Members {
		m := &r.Members[i]
		if !rosterVisible(*m) {
			continue
		}
		working[m.Name] = r.State != stateFinished && m.Activity == activityWorking
		block.Lanes = append(block.Lanes, contracts.PanelNode{
			ID: m.Name, Title: m.Name, SessionID: m.SessionID, Group: m.Group,
		})
	}
	for _, work := range r.run.Work {
		span := contracts.PanelSpan{
			ID: work.Lane + "-" + strconv.FormatInt(work.From, 10), Lane: work.Lane,
			From: work.From, To: work.To, Tone: kindDone,
		}
		if working[work.Lane] && work.To >= r.run.To {
			span.Tone = activityWorking
		}
		block.Spans = append(block.Spans, span)
	}
	return panel.Timeline(block), true
}

func timeSplitBlock(r *statusResult) (contracts.PanelBlock, bool) {
	split := r.run.Split
	total := split.Work + split.Waiting + split.Idle
	if len(r.run.Work) == 0 || total == 0 {
		return contracts.PanelBlock{}, false
	}
	block := contracts.PanelBlock{ID: runTimeSplit, Role: roleTimeSplit, Total: float64(total)}
	var texts []string
	for _, part := range []struct {
		id, tone string
		value    int64
	}{
		{"work", panelToneSuccess, split.Work},
		{"waiting", panelToneNeutral, split.Waiting},
		{memberIdle, panelToneNeutral, split.Idle},
	} {
		label, duration := r.locale.text("swarm_time_"+part.id), durationText(part.value)
		block.Segments = append(block.Segments, contracts.PanelSegment{
			ID: part.id, Value: float64(part.value), Tone: part.tone, Label: label, Formatted: duration,
		})
		texts = append(texts, label+" "+duration)
	}
	block.Text = strings.Join(texts, " · ")
	return panel.Progress(block), true
}

func durationText(milliseconds int64) string {
	seconds := milliseconds / 1000
	switch {
	case seconds >= 3600:
		return fmt.Sprintf("%dh %dm", seconds/3600, seconds%3600/60)
	case seconds >= 60:
		return fmt.Sprintf("%dm", seconds/60)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}
