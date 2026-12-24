package swarm

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// waitMessage has the facts of one feed message that can start or end a wait or a question.
type waitMessage struct {
	seq      int
	at       string
	author   string
	role     string
	kind     string
	mentions []string
	cites    []int
	replyTo  int
	text     string // Only for a blocked message.
}

// waitEdge is one member that waits for another. The message number and the target identify it.
type waitEdge struct {
	Seq    int
	Member string
	Target string
	Since  string
	// Until is empty for an active wait, and for a member that is leaving now.
	Until string
	ended bool
	text  string
}

func activeWaits(members []memberSummary, messages []waitMessage) []waitEdge {
	return slices.DeleteFunc(traceWaits(members, messages), func(edge waitEdge) bool { return edge.ended })
}

// traceWaits returns each wait of the messages in feed order, also the waits that ended.
func traceWaits(members []memberSummary, messages []waitMessage) []waitEdge {
	roster := make(map[string]*memberSummary, len(members))
	for i := range members {
		roster[members[i].Name] = &members[i]
	}
	var edges []waitEdge
	var open []int
	for i := range messages {
		message := &messages[i]
		if message.kind != kindBlocked {
			open = slices.DeleteFunc(open, func(index int) bool {
				if edges[index].endedBy(message) {
					edges[index].ended, edges[index].Until = true, message.at
				}
				return edges[index].ended
			})
			continue
		}
		for _, target := range message.mentions {
			if roster[target] == nil || roster[message.author] == nil || target == message.author {
				continue
			}
			open = append(open, len(edges))
			edges = append(edges, waitEdge{
				Seq: message.seq, Member: message.author, Target: target, Since: message.at, text: message.text,
			})
		}
	}
	for _, index := range open {
		edge := &edges[index]
		for _, member := range []*memberSummary{roster[edge.Member], roster[edge.Target]} {
			if !memberLeft(member.State) {
				continue
			}
			if left := member.retiredAt; left != nil &&
				(!edge.ended || panelTime(*left).Before(panelTime(edge.Until))) {
				edge.Until = *left
			}
			edge.ended = true
		}
	}
	return edges
}

func (e *waitEdge) endedBy(message *waitMessage) bool {
	switch message.author {
	case e.Member:
		return true
	case e.Target:
		return message.replyTo == e.Seq || slices.Contains(message.mentions, e.Member)
	default:
		return false
	}
}

// applyWaits puts the active waits on the roster. The newest wait of a member is its evidence.
func applyWaits(members []memberSummary, edges []waitEdge) {
	for i := range members {
		m := &members[i]
		m.BlockedOn, m.blockedSeq, m.blockedAt, m.blockedText = nil, 0, "", ""
		for _, edge := range edges {
			if edge.Member != m.Name {
				continue
			}
			if !slices.Contains(m.BlockedOn, edge.Target) {
				m.BlockedOn = append(m.BlockedOn, edge.Target)
			}
			m.blockedSeq, m.blockedAt, m.blockedText = int64(edge.Seq), edge.Since, edge.text
		}
	}
}

// openWaitStart returns the first message that can hold an active wait or an open question, or 0.
const openWaitStart = `SELECT COALESCE(MIN(m.seq), 0) FROM messages m
	JOIN members a ON a.swarm_id = m.swarm_id AND a.name = m.author_name AND a.state IN ('live', 'adding')
	WHERE m.swarm_id = ?1 AND (
		(m.kind = 'blocked' AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = m.swarm_id
			AND f.author_name = m.author_name AND f.seq > m.seq AND f.kind <> 'blocked'))
		OR (m.kind = 'question' AND 'operator' IN (SELECT value FROM json_each(m.mentions_json))
			AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = m.swarm_id
				AND f.author_name = m.author_name AND f.seq > m.seq AND f.kind = 'done')))`

// loadWaitMessages reads the feed facts from message first, in feed order.
func loadWaitMessages(ctx context.Context, q feedQuery, id string, first int) (messages []waitMessage, err error) {
	rows, err := q.QueryContext(ctx, `SELECT seq, time, author_name, author_kind, kind, mentions_json, cites_json,
		COALESCE(reply_to, 0), CASE WHEN kind = 'blocked' THEN text ELSE '' END
		FROM messages WHERE swarm_id = ? AND seq >= ? AND kind <> 'system' ORDER BY seq`, id, first)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read waits from message %d: %w", id, first, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var message waitMessage
		var mentions, cites string
		if err := rows.Scan(&message.seq, &message.at, &message.author, &message.role, &message.kind,
			&mentions, &cites, &message.replyTo, &message.text); err != nil {
			return nil, err
		}
		if err := errors.Join(
			jsonv2.Unmarshal([]byte(mentions), &message.mentions),
			jsonv2.Unmarshal([]byte(cites), &message.cites),
		); err != nil {
			return nil, err
		}
		// Each report addresses the lead. Only a written mention means that the member waits for it.
		if message.kind == kindBlocked && !mentionsLead(message.text) {
			message.mentions = slices.DeleteFunc(message.mentions, func(name string) bool { return name == roleLead })
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func mentionsLead(text string) bool {
	return slices.ContainsFunc(references.FindAllStringIndex(text, -1), func(span []int) bool {
		return referenceBoundary(text, span[0], span[1]) &&
			strings.TrimPrefix(text[span[0]:span[1]], "@") == roleLead
	})
}

// waitIntervals gives the time of each wait. An active wait lasts until now.
func waitIntervals(edges []waitEdge, now time.Time) []runInterval {
	intervals := make([]runInterval, 0, len(edges))
	for _, edge := range edges {
		from, to := panelTime(edge.Since), now
		if edge.Until != "" {
			to = panelTime(edge.Until)
		}
		if from.IsZero() || !to.After(from) {
			continue
		}
		intervals = append(intervals, runInterval{Lane: edge.Member, From: from.UnixMilli(), To: to.UnixMilli()})
	}
	return intervals
}
