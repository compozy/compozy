package swarm

import (
	"context"
	"database/sql"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const panelFeedBytes = 64 * 1024

type panelMessageQuery struct {
	locale      panelLanguage
	first, last int64
	limit       int
	filters     []string
	search      string
	node        string
	edge        panelMention
	throughMS   *int64
}

type panelMessagePage struct {
	window     contracts.PanelWindow
	items      []contracts.PanelItem
	unreadFrom *int64
	unread     int
	more       bool
}

const panelMessageWhere = `m.swarm_id = ?1
	AND (?2 IS NULL OR m.author_name IN (SELECT value FROM json_each(?2)))
	AND (?3 IS NULL OR m.kind IN (SELECT value FROM json_each(?3)))
	AND (NOT ?4 OR EXISTS (SELECT 1 FROM json_each(m.mentions_json) WHERE value = 'operator'))
	AND (?6 = '' OR m.author_name = ?6 OR ?6 IN (SELECT value FROM json_each(m.mentions_json)))
	AND (?7 = '' OR m.author_name = ?7 AND ?8 IN (SELECT value FROM json_each(m.mentions_json)))
	AND (?9 IS NULL OR ROUND(unixepoch(m.time, 'subsec') * 1000) <= ?9)
	AND (?11 IS NULL OR m.kind <> 'system' OR m.author_name <> 'system' OR m.text <> ?11)`

const panelMessageTrigram = ` AND m.rowid IN (SELECT rowid FROM message_search
	WHERE message_search MATCH ('"' || replace(?5, '"', '""') || '"')
	UNION ALL SELECT rowid FROM messages WHERE ?10 IS NOT NULL AND swarm_id = ?1
		AND kind = 'system' AND author_name = 'system' AND text = ?10)`
const panelMessageSubstring = ` AND (instr(lower(m.text), lower(?5)) > 0
	OR (m.kind = 'system' AND m.author_name = 'system' AND m.text = ?10))`

func panelMessagePredicate(search string) string {
	switch {
	case search == "":
		return panelMessageWhere
	case usesTrigramSearch(search):
		// Quote the search as a literal trigram phrase rather than accepting FTS syntax.
		return panelMessageWhere + panelMessageTrigram
	default:
		return panelMessageWhere + panelMessageSubstring
	}
}

func usesTrigramSearch(search string) bool {
	return utf8.RuneCountInString(search) >= 3 && !strings.ContainsRune(search, 0)
}

func panelMessageArgs(id string, q panelMessageQuery) []any {
	var authors, kinds []string
	var mentions bool
	for _, filter := range q.filters {
		category, value, _ := strings.Cut(filter, ":")
		switch category {
		case roleMember:
			authors = append(authors, value)
		case "kind":
			kinds = append(kinds, value)
		case mentionsOperator:
			mentions = true
		}
	}
	var authorFilter, kindFilter any
	if len(authors) > 0 {
		authorFilter = string(panelJSON(authors))
	}
	if len(kinds) > 0 {
		kindFilter = string(panelJSON(kinds))
	}
	// Search the displayed system text while preserving the original FTS index
	// and any identical message written by a person or an agent.
	var exclude, include any
	if q.search != "" {
		notice := q.locale.text("swarm_antigravity_setup_check")
		if notice != agyPlanFeed {
			if strings.Contains(strings.ToLower(notice), strings.ToLower(q.search)) {
				include = agyPlanFeed
			} else {
				exclude = agyPlanFeed
			}
		}
	}
	return []any{
		id,
		authorFilter,
		kindFilter,
		mentions,
		q.search,
		q.node,
		q.edge.From,
		q.edge.To,
		q.throughMS,
		include,
		exclude,
	}
}

func readPanelMessages(
	ctx context.Context, db *swarmStore, id string, q panelMessageQuery,
) (p panelMessagePage, err error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return p, err
	}
	defer func() {
		if closeErr := tx.Rollback(); closeErr != nil && !errors.Is(closeErr, sql.ErrTxDone) {
			err = errors.Join(err, closeErr)
		}
	}()
	scope := panelMessageArgs(id, q)
	where := panelMessagePredicate(q.search)
	info, err := readPanelMessageCounts(ctx, db, tx, id, q.search, where, scope, &p)
	if err != nil {
		return p, err
	}
	p.items, err = readPanelMessageItems(ctx, tx, scope, q)
	if len(p.items) > 0 {
		p.window.First = *p.items[0].Number
		p.window.Last = *p.items[len(p.items)-1].Number
		p.window.HasEarlier = p.window.First > info.first
		p.more = p.window.Last < info.last
	}
	return p, err
}

type panelMessageBounds struct{ first, last int64 }

func readPanelMessageCounts(
	ctx context.Context, db *swarmStore, tx *sql.Tx, id, search, where string, scope []any, p *panelMessagePage,
) (bounds panelMessageBounds, err error) {
	const unread = "m.seq > s.operator_read_seq AND m.author_kind <> 'operator'"
	countQuery := `SELECT COUNT(*), COALESCE(MIN(m.seq), 0),
		COALESCE(MAX(m.seq), 0), MIN(m.seq) FILTER (WHERE ` + unread + `)
		FROM messages m JOIN swarms s ON m.swarm_id = s.id WHERE ` + where
	if search != "" && !usesTrigramSearch(search) {
		bounds, err = db.panelSearch.count(ctx, tx, id, countQuery, scope, p)
	} else {
		err = tx.QueryRowContext(ctx, countQuery, scope...).
			Scan(&p.window.Total, &bounds.first, &bounds.last, &p.unreadFrom)
	}
	if err != nil {
		return bounds, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m JOIN swarms s ON m.swarm_id = s.id
		WHERE m.swarm_id = ? AND `+unread, id).Scan(&p.unread)
	return bounds, err
}

type panelSearchKey struct {
	scope       string
	lastSeq     int64
	readThrough int64
}

type panelSearchCount struct {
	bounds     panelMessageBounds
	total      int64
	unreadFrom *int64
}

type panelSearchCache struct {
	mu     sync.Mutex
	counts map[panelSearchKey]panelSearchCount
}

func (c *panelSearchCache) count(
	ctx context.Context, tx *sql.Tx, id, query string, scope []any, page *panelMessagePage,
) (panelMessageBounds, error) {
	key := panelSearchKey{scope: string(panelJSON(scope))}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT MAX(seq) FROM messages WHERE swarm_id = ?1), 0),
		operator_read_seq FROM swarms WHERE id = ?1`, id).Scan(&key.lastSeq, &key.readThrough)
	if err != nil {
		return panelMessageBounds{}, err
	}
	c.mu.Lock()
	cached, found := c.counts[key]
	c.mu.Unlock()
	if found {
		page.window.Total, page.unreadFrom = cached.total, cached.unreadFrom
		return cached.bounds, nil
	}
	bounds, err := countShortMessageSearch(ctx, tx, id, query, scope, page)
	if err == nil {
		c.mu.Lock()
		if c.counts == nil || len(c.counts) >= 64 {
			c.counts = make(map[panelSearchKey]panelSearchCount)
		}
		c.counts[key] = panelSearchCount{bounds: bounds, total: page.window.Total, unreadFrom: page.unreadFrom}
		c.mu.Unlock()
	}
	return bounds, err
}

// A short substring cannot use the trigram index. Walk the swarm's primary
// key in pages so every historical match participates in the result.
func countShortMessageSearch(
	ctx context.Context, tx *sql.Tx, swarmID, query string, scope []any, page *panelMessagePage,
) (bounds panelMessageBounds, err error) {
	for after := int64(0); ; {
		var through *int64
		err := tx.QueryRowContext(ctx, `SELECT MAX(seq) FROM
			(SELECT seq FROM messages WHERE swarm_id = ? AND seq > ? ORDER BY seq LIMIT 512)`,
			swarmID, after).Scan(&through)
		if err != nil {
			return bounds, fmt.Errorf("seek short search page: %w", err)
		}
		if through == nil {
			return bounds, nil
		}
		var count, first, last int64
		var unread *int64
		err = tx.QueryRowContext(ctx, query+` AND m.seq > ?12 AND m.seq <= ?13`,
			append(scope, after, *through)...).Scan(&count, &first, &last, &unread)
		if err != nil {
			return bounds, fmt.Errorf("count matches on short search page: %w", err)
		}
		if count != 0 {
			if bounds.first == 0 {
				bounds.first = first
			}
			if page.unreadFrom == nil {
				page.unreadFrom = unread
			}
			bounds.last = last
			page.window.Total += count
		}
		after = *through
	}
}

func readPanelMessageItems(
	ctx context.Context, tx *sql.Tx, scope []any, q panelMessageQuery,
) (items []contracts.PanelItem, err error) {
	const selectMessage = `SELECT m.seq, m.time, m.author_name, m.kind, m.text, m.cites_json,
		(SELECT json_group_array(json_object('asset', asset_id, 'caption', caption) ORDER BY rowid)
		FROM (SELECT rowid, asset_id, substr(COALESCE(NULLIF(caption, ''), series), 1, 280) AS caption
			FROM captures WHERE swarm_id = m.swarm_id AND seq = m.seq ORDER BY rowid LIMIT 12))
		FROM messages m WHERE ` + panelMessageWhere
	const bounds = " AND m.seq >= ?12 AND (?13 = 0 OR m.seq <= ?13)"
	const newest = " ORDER BY m.seq DESC LIMIT ?14"
	const oldest = " ORDER BY m.seq ASC LIMIT ?14"
	var query string
	switch {
	case q.search == "" && q.first > 0:
		query = selectMessage + bounds + oldest
	case q.search == "":
		query = selectMessage + bounds + newest
	case usesTrigramSearch(q.search) && q.first > 0:
		query = selectMessage + panelMessageTrigram + bounds + oldest
	case usesTrigramSearch(q.search):
		query = selectMessage + panelMessageTrigram + bounds + newest
	case q.first > 0:
		query = selectMessage + panelMessageSubstring + bounds + oldest
	default:
		query = selectMessage + panelMessageSubstring + bounds + newest
	}
	limit := q.limit
	if limit == 0 {
		limit = panelFeedLimit
	}
	rows, err := tx.QueryContext(ctx, query, append(scope, q.first, q.last, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	items, err = collectPanelMessageItems(rows, q.locale)
	if q.first == 0 {
		slices.Reverse(items)
	}
	return items, err
}

func collectPanelMessageItems(rows *sql.Rows, locale panelLanguage) (items []contracts.PanelItem, err error) {
	size := 2
	for rows.Next() {
		var message feedMessage
		var cites, media string
		if err := rows.Scan(
			&message.Seq, &message.Time, &message.Author.Name, &message.Kind, &message.Text, &cites, &media,
		); err != nil {
			return nil, err
		}
		if err := jsonv2.Unmarshal([]byte(cites), &message.Cites); err != nil {
			return nil, err
		}
		if message.Kind == system && message.Author.Name == system && message.Text == agyPlanFeed {
			message.Text = locale.text("swarm_antigravity_setup_check")
		}
		item := panelMessageItem(message)
		if err := jsonv2.Unmarshal([]byte(media), &item.Media); err != nil {
			return nil, err
		}
		raw, err := jsonv1.Marshal(item)
		if err != nil {
			return nil, err
		}
		if size+len(raw)+1 > panelFeedBytes {
			if len(items) > 0 {
				break
			}
			item.Media, item.Spans = nil, nil
			item.Text = feedExcerpt(message.Text, 8*1024) + "…"
			raw, err = jsonv1.Marshal(item)
			if err != nil {
				return nil, err
			}
		}
		size += len(raw) + 1
		items = append(items, item)
	}
	return items, rows.Err()
}

func markPanelRead(ctx context.Context, db *swarmStore, id string, through int64, newest bool) error {
	if db.readOnly {
		return nil
	}
	_, err := db.ExecContext(ctx, `UPDATE swarms SET operator_read_seq = MAX(operator_read_seq, (
		SELECT COALESCE(MAX(seq), 0) FROM messages WHERE swarm_id = swarms.id AND (? OR seq <= ?)
	)) WHERE id = ?`, newest, through, id)
	return err
}
