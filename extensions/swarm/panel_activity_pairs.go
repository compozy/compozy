package swarm

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const activityPairLimit = 128

// pairsCursor counts only the messages of the first page. So a new message does not change the order of the pages.
type pairsCursor struct {
	through int64
	offset  int
}

func (c pairsCursor) String() string {
	return strconv.FormatInt(c.through, 10) + ":" + strconv.Itoa(c.offset)
}

func parsePairsCursor(cursor string) (pairsCursor, error) {
	first, rest, _ := strings.Cut(cursor, ":")
	through, throughErr := strconv.ParseInt(first, 10, 64)
	offset, offsetErr := strconv.Atoi(rest)
	parsed := pairsCursor{through: through, offset: offset}
	if throughErr != nil || offsetErr != nil || through < 1 || offset < 1 || parsed.String() != cursor {
		return pairsCursor{}, wrongPartCursor()
	}
	return parsed, nil
}

// activityPair counts the mentions between two members, one number for each direction.
type activityPair struct {
	a, b          string
	forward, back int64
}

// edges has one edge for each direction. Both have the part with the messages of the pair.
func (p *activityPair) edges(swarmID string) []contracts.PanelEdge {
	edges := make([]contracts.PanelEdge, 0, 2)
	part := panelPartRef(partKindTalk, swarmID, p.a, p.b)
	if p.forward > 0 {
		edges = append(edges, contracts.PanelEdge{From: p.a, To: p.b, Weight: float64(p.forward), Part: part})
	}
	if p.back > 0 {
		edges = append(edges, contracts.PanelEdge{From: p.b, To: p.a, Weight: float64(p.back), Part: part})
	}
	return edges
}

func loadPairs(ctx context.Context, q feedQuery, id string, cursor pairsCursor) (pairs []activityPair, err error) {
	rows, err := q.QueryContext(ctx, `WITH people AS (
		SELECT name FROM members WHERE swarm_id = ?1 AND state NOT IN ('adding', 'add_failed')
	), mentions AS (
		SELECT m.author_name AS sender, reader.value AS reader
		FROM messages m JOIN json_each(m.mentions_json) reader
		WHERE m.swarm_id = ?1 AND m.seq <= ?2 AND m.author_kind <> 'system' AND reader.value <> m.author_name
			AND m.author_name IN (SELECT name FROM people) AND reader.value IN (SELECT name FROM people)
	)
	SELECT MIN(sender, reader) AS a, MAX(sender, reader) AS b,
		COUNT(*) FILTER (WHERE sender < reader), COUNT(*) FILTER (WHERE sender > reader)
	FROM mentions GROUP BY 1, 2 ORDER BY COUNT(*) DESC, 1, 2 LIMIT ?3 OFFSET ?4`,
		id, cursor.through, activityPairLimit+1, cursor.offset)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read message pairs: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var pair activityPair
		if err := rows.Scan(&pair.a, &pair.b, &pair.forward, &pair.back); err != nil {
			return nil, fmt.Errorf("swarm %s: decode message pair: %w", id, err)
		}
		pairs = append(pairs, pair)
	}
	return pairs, rows.Err()
}

// pairsBlock has the heaviest pairs from the cursor, and the members that they name.
func pairsBlock(
	ctx context.Context, q feedQuery, r *statusResult, cursor pairsCursor, limit int,
) (contracts.PanelBlock, error) {
	block := contracts.PanelBlock{
		ID: activityGraph, Role: rolePairs, Part: panelPartRef(partKindPairs, r.SwarmID),
		TableLabel: r.locale.text("swarm_mention_table"), Text: r.locale.text("swarm_no_mentions"),
	}
	pairs, err := loadPairs(ctx, q, r.SwarmID, cursor)
	if err != nil {
		return block, err
	}
	nodes := make(map[string]contracts.PanelNode, len(r.Members))
	for i := range r.Members {
		nodes[r.Members[i].Name] = memberNode(r, &r.Members[i])
	}
	named := make(map[string]bool)
	size := partEnvelope
	for i := range pairs {
		pair := &pairs[i]
		edges := pair.edges(r.SwarmID)
		more, err := encodedSize(edges)
		if err != nil {
			return block, err
		}
		for _, name := range []string{pair.a, pair.b} {
			if named[name] {
				continue
			}
			bytes, err := encodedSize(nodes[name])
			if err != nil {
				return block, err
			}
			more += bytes
		}
		if i == activityPairLimit || i > 0 && size+more > limit {
			block.Next = pairsCursor{through: cursor.through, offset: cursor.offset + i}.String()
			break
		}
		size += more
		named[pair.a], named[pair.b] = true, true
		block.Edges = append(block.Edges, edges...)
	}
	for i := range r.Members {
		if name := r.Members[i].Name; named[name] {
			block.Nodes = append(block.Nodes, nodes[name])
		}
	}
	return panel.Graph(block), nil
}

// hasMentions tells if the member exists, or if a message goes from one member of the pair to the other.
// With a number, only the message with that number counts.
func hasMentions(
	ctx context.Context, q rowQuery, id, node string, edge panelMention, seq int64,
) (found bool, err error) {
	if node != "" {
		err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE swarm_id = ? AND name = ?
			AND state NOT IN ('adding', 'add_failed'))`, id, node).Scan(&found)
	} else {
		err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages m WHERE m.swarm_id = ?1 AND (
			m.author_name = ?2 AND ?3 IN (SELECT value FROM json_each(m.mentions_json))
			OR m.author_name = ?3 AND ?2 IN (SELECT value FROM json_each(m.mentions_json)))
			AND (?4 = 0 OR m.seq = ?4))`,
			id, edge.From, edge.To, seq).Scan(&found)
	}
	if err != nil {
		return false, fmt.Errorf("swarm %s: find the messages of a member or a pair: %w", id, err)
	}
	return found, nil
}
