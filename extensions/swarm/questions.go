package swarm

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

// feedQuestion is a question to the operator without an answer. Its message number identifies it.
type feedQuestion struct {
	Seq    int
	Author string
	Since  string
	// headline is empty when the message has no sentence.
	headline string
}

// questionOpen is the status of a feed item that waits for the answer of the operator.
const questionOpen = "open"

func questionStatus(open []feedQuestion, seq int) string {
	if slices.ContainsFunc(open, func(q feedQuestion) bool { return q.Seq == seq }) {
		return questionOpen
	}
	return ""
}

func openQuestions(members []memberSummary, messages []waitMessage) []feedQuestion {
	present := make(map[string]bool, len(members))
	for _, m := range members {
		present[m.Name] = !memberLeft(m.State)
	}
	var open []feedQuestion
	for i := range messages {
		message := &messages[i]
		if message.role == roleOperator {
			open = answerQuestions(open, message)
			continue
		}
		open = slices.DeleteFunc(open, func(q feedQuestion) bool {
			return q.Author == message.author && (message.kind == kindDone || message.replyTo == q.Seq)
		})
		if message.kind == kindQuestion && present[message.author] &&
			slices.Contains(message.mentions, roleOperator) {
			open = append(open, feedQuestion{Seq: message.seq, Author: message.author, Since: message.at})
		}
	}
	return open
}

// answerQuestions applies one operator message. A plain mention of an author is an answer only
// when that author has one open question, because the message does not say which one it answers.
func answerQuestions(open []feedQuestion, message *waitMessage) []feedQuestion {
	if message.replyTo != 0 || len(message.cites) > 0 {
		return slices.DeleteFunc(open, func(q feedQuestion) bool {
			return message.replyTo == q.Seq || slices.Contains(message.cites, q.Seq)
		})
	}
	count := make(map[string]int)
	for _, q := range open {
		count[q.Author]++
	}
	return slices.DeleteFunc(open, func(q feedQuestion) bool {
		return count[q.Author] == 1 && slices.Contains(message.mentions, q.Author)
	})
}

func loadQuestionHeadlines(ctx context.Context, q feedQuery, id string, open []feedQuestion) (err error) {
	if len(open) == 0 {
		return nil
	}
	numbers := make([]int, 0, len(open))
	for _, question := range open {
		numbers = append(numbers, question.Seq)
	}
	encoded, err := jsonv2.Marshal(numbers)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, `SELECT seq, COALESCE(headline, ''), text FROM messages
		WHERE swarm_id = ? AND seq IN (SELECT value FROM json_each(?))`, id, string(encoded))
	if err != nil {
		return fmt.Errorf("swarm %s: read open questions: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var seq int
		var headline, text string
		if err := rows.Scan(&seq, &headline, &text); err != nil {
			return err
		}
		for i := range open {
			if open[i].Seq == seq {
				open[i].headline = storedHeadline(headline, text)
			}
		}
	}
	return rows.Err()
}
