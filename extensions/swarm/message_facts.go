package swarm

import (
	"context"
	"errors"
	"fmt"
)

// loadMessageFacts adds the facts that come from the feed: headlines, waits, questions, stops and
// operator messages that did not arrive.
func loadMessageFacts(ctx context.Context, q feedQuery, r *statusResult) error {
	if err := loadAssignmentHeadlines(ctx, q, r); err != nil {
		return err
	}
	applyWaits(r.Members, nil)
	if r.State == stateFinished {
		return nil
	}
	var err error
	if r.stops, err = loadStopFacts(ctx, q, r.SwarmID); err != nil {
		return err
	}
	if r.undelivered, err = loadUndelivered(ctx, q, r.SwarmID); err != nil {
		return err
	}
	var first int
	if err := q.QueryRowContext(ctx, openWaitStart, r.SwarmID).Scan(&first); err != nil {
		return fmt.Errorf("swarm %s: find the first open wait: %w", r.SwarmID, err)
	}
	if first == 0 {
		return nil
	}
	messages, err := loadWaitMessages(ctx, q, r.SwarmID, first)
	if err != nil {
		return err
	}
	r.waits = activeWaits(r.Members, messages)
	r.questions = openQuestions(r.Members, messages)
	applyWaits(r.Members, r.waits)
	return loadQuestionHeadlines(ctx, q, r.SwarmID, r.questions)
}

func loadAssignmentHeadlines(ctx context.Context, q feedQuery, r *statusResult) (err error) {
	rows, err := q.QueryContext(ctx, `SELECT m.name, f.headline FROM members m
		JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq = m.done_summary_seq
		WHERE m.swarm_id = ? AND m.assignment_state = 'finished' AND f.headline IS NOT NULL`, r.SwarmID)
	if err != nil {
		return fmt.Errorf("swarm %s: read assignment headlines: %w", r.SwarmID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	headlines := make(map[string]string)
	for rows.Next() {
		var name, headline string
		if err := rows.Scan(&name, &headline); err != nil {
			return err
		}
		headlines[name] = headline
	}
	for i := range r.Members {
		if work := r.Members[i].Assignment; work != nil {
			work.Headline = headlines[r.Members[i].Name]
		}
	}
	return rows.Err()
}
