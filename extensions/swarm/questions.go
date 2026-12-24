package swarm

import "slices"

// feedQuestion is a question to the operator without an answer. Its message number identifies it.
type feedQuestion struct {
	Seq    int
	Author string
	Since  string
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
