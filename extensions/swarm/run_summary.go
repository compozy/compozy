package swarm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	runIntervalLimit = 200
	runJoinGap       = 30 * time.Second
)

// runInterval is a time range of one participant in Unix milliseconds.
type runInterval struct {
	Lane     string
	From, To int64
}

type timeSplit struct {
	Work, Waiting, Idle int64
}

// summarizeRun joins the turns of each lane over a short gap, and increases the gap until at most
// limit intervals remain. Each lane keeps its first start and its last end, so a run with more lanes
// than limit has one interval for each lane.
func summarizeRun(turns []runInterval, limit int) []runInterval {
	merged := mergeIntervals(turns, runJoinGap.Milliseconds())
	excess := len(merged) - limit
	if excess <= 0 {
		return merged
	}
	var gaps []int64
	for i := 1; i < len(merged); i++ {
		if merged[i].Lane == merged[i-1].Lane {
			gaps = append(gaps, merged[i].From-merged[i-1].To)
		}
	}
	if len(gaps) == 0 {
		return merged
	}
	slices.Sort(gaps)
	return mergeIntervals(merged, gaps[min(excess, len(gaps))-1])
}

// mergeIntervals returns the intervals by lane and start, without two that overlap or that are
// at most gap apart.
func mergeIntervals(intervals []runInterval, gap int64) []runInterval {
	sorted := slices.Clone(intervals)
	slices.SortFunc(sorted, func(a, b runInterval) int {
		return cmp.Or(cmp.Compare(a.Lane, b.Lane), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	merged := sorted[:0]
	for _, next := range sorted {
		if last := len(merged) - 1; last >= 0 && merged[last].Lane == next.Lane && next.From-merged[last].To <= gap {
			merged[last].To = max(merged[last].To, next.To)
			continue
		}
		merged = append(merged, next)
	}
	return merged
}

// splitTime divides the presence of each member. A turn during a wait is work.
func splitTime(presence, turns, waits []runInterval) timeSplit {
	var split timeSplit
	for _, member := range mergeIntervals(presence, 0) {
		work := clipIntervals(turns, member)
		busy := clipIntervals(slices.Concat(turns, waits), member)
		worked, occupied := totalTime(work), totalTime(busy)
		split.Work += worked
		split.Waiting += occupied - worked
		split.Idle += member.To - member.From - occupied
	}
	return split
}

func clipIntervals(intervals []runInterval, bounds runInterval) []runInterval {
	var clipped []runInterval
	for _, interval := range intervals {
		interval.From, interval.To = max(interval.From, bounds.From), min(interval.To, bounds.To)
		if interval.Lane == bounds.Lane && interval.From < interval.To {
			clipped = append(clipped, interval)
		}
	}
	return mergeIntervals(clipped, 0)
}

func totalTime(intervals []runInterval) int64 {
	var total int64
	for _, interval := range intervals {
		total += interval.To - interval.From
	}
	return total
}

// loadRunTurns reads all turns of the run. An open turn ends when its member or the swarm ended, or now.
func loadRunTurns(ctx context.Context, q feedQuery, id string, now time.Time) (turns []runInterval, err error) {
	rows, err := q.QueryContext(ctx, `SELECT t.member_name, t.started_at,
		COALESCE(t.ended_at, m.retired_at, s.finished_at, '')
		FROM turn_spans t JOIN members m ON m.swarm_id = t.swarm_id AND m.name = t.member_name
		JOIN swarms s ON s.id = t.swarm_id
		WHERE t.swarm_id = ? AND t.started_at IS NOT NULL`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read turns of the run: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var lane, started, ended string
		if err := rows.Scan(&lane, &started, &ended); err != nil {
			return nil, err
		}
		from, to := panelTime(started), now
		if ended != "" {
			to = panelTime(ended)
		}
		if from.IsZero() {
			continue
		}
		turns = append(
			turns,
			runInterval{Lane: lane, From: from.UnixMilli(), To: max(from.UnixMilli(), to.UnixMilli())},
		)
	}
	return turns, rows.Err()
}
