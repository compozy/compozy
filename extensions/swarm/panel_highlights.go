package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	filterHighlights = "highlights"
	filterAll        = "all"
	itemFold         = "fold"
)

// narrowed is true when a filter or a search can hide a message to the operator.
func (q *panelMessageQuery) narrowed() bool {
	return q.search != "" || q.node != "" || q.edge != (panelMention{}) || q.throughMS != nil ||
		slices.ContainsFunc(q.filters, func(filter string) bool {
			return filter != filterHighlights && filter != filterAll
		})
}

// folded is true for the highlights view, also with a member. It is the view without a choice.
func (q *panelMessageQuery) folded() bool {
	if q.flat || q.notesOnly || q.search != "" || slices.Contains(q.filters, filterAll) {
		return false
	}
	return slices.Contains(q.filters, filterHighlights) || !q.narrowed()
}

// sparse is true when the messages of the view do not have consecutive numbers.
func (q *panelMessageQuery) sparse() bool {
	return q.folded() || q.narrowed()
}

// foldNotes puts one row in the place of the other messages between two highlights. The page is in
// feed order. When it is cut, it covers the messages only to its last highlight on that side.
func foldNotes(
	ctx context.Context, tx *sql.Tx, scope []any, q *panelMessageQuery,
	bounds panelMessageBounds, page []contracts.PanelItem, cut bool,
) (items []contracts.PanelItem, err error) {
	first, last := max(q.first, bounds.first), bounds.last
	if q.last > 0 {
		last = min(last, q.last)
	}
	if cut && len(page) > 0 {
		if q.first == 0 {
			first = *page[0].Number
		} else {
			last = *page[len(page)-1].Number
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT m.seq FROM messages m WHERE "+panelMessageWhere+
		" AND NOT "+highlightSQL+" AND m.seq >= ?12 AND m.seq <= ?13 ORDER BY m.seq", append(scope, first, last)...)
	if err != nil {
		return nil, fmt.Errorf("read notes between highlights: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	next := 0
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return nil, err
		}
		for next < len(page) && *page[next].Number < seq {
			items = append(items, page[next])
			next++
		}
		if previous := len(items) - 1; previous >= 0 && items[previous].Kind == itemFold {
			items[previous].Last = seq
			items[previous].Count++
			continue
		}
		items = append(items, contracts.PanelItem{Kind: itemFold, First: seq, Last: seq, Count: 1})
	}
	return append(items, page[next:]...), rows.Err()
}

func labelFolds(items []contracts.PanelItem, id string, q *panelMessageQuery) {
	var authors []string
	for _, filter := range q.filters {
		if name, ok := strings.CutPrefix(filter, memberFilterPrefix); ok {
			authors = append(authors, name)
		}
	}
	for i := range items {
		item := &items[i]
		if item.Kind != itemFold {
			continue
		}
		first, last := strconv.FormatInt(item.First, 10), strconv.FormatInt(item.Last, 10)
		item.Key = "fold-" + first
		item.Part = panelPartRef(partKindNotes, id, append([]string{first, last}, authors...)...)
		item.Text = q.locale.text("swarm_one_note")
		if item.Count > 1 {
			item.Text = q.locale.format("swarm_note_count", map[string]any{paramCount: item.Count})
		}
	}
}

// limitMessageItems keeps the items next to the start of the read: the newest ones, or the first ones.
func limitMessageItems(items []contracts.PanelItem, limit, budget int, newest bool) ([]contracts.PanelItem, error) {
	size := len("[]")
	for i := range items {
		index := i
		if newest {
			index = len(items) - 1 - i
		}
		raw, err := json.Marshal(items[index])
		if err != nil {
			return nil, err
		}
		size += len(raw) + 1
		if i > 0 && (i >= limit || size > budget) {
			if newest {
				return items[len(items)-i:], nil
			}
			return items[:i], nil
		}
	}
	return items, nil
}

func itemFirst(item *contracts.PanelItem) int64 {
	if item.Number != nil {
		return *item.Number
	}
	return item.First
}

func itemLast(item *contracts.PanelItem) int64 {
	if item.Number != nil {
		return *item.Number
	}
	return item.Last
}

func addReceipts(ctx context.Context, tx *sql.Tx, id string, items []contracts.PanelItem) error {
	var numbers []int64
	for i := range items {
		if items[i].Number != nil && items[i].Author == roleOperator {
			numbers = append(numbers, *items[i].Number)
		}
	}
	receipts, err := readReceipts(ctx, tx, id, numbers)
	if err != nil {
		return err
	}
	for i := range items {
		if items[i].Number == nil {
			continue
		}
		for _, receipt := range receipts[*items[i].Number] {
			state := contracts.PanelReceipt{Name: receipt.Name, State: receipt.State}
			if receipt.Cause != "" {
				state.Cause = &contracts.PanelCause{Code: receipt.Cause}
			}
			items[i].Receipts = append(items[i].Receipts, state)
		}
	}
	return nil
}
