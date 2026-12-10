package swarm

import (
	"context"
	"database/sql"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const panelFeedBytes = 64 * 1024

type panelMessageQuery struct {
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
	AND (?9 IS NULL OR ROUND(unixepoch(m.time, 'subsec') * 1000) <= ?9)`

func panelMessagePredicate(search string) string {
	switch {
	case search == "":
		return panelMessageWhere
	case utf8.RuneCountInString(search) >= 3:
		// Quote the search as a literal trigram phrase rather than accepting FTS syntax.
		return panelMessageWhere + ` AND m.rowid IN (SELECT rowid FROM message_search
			WHERE message_search MATCH ('"' || replace(?5, '"', '""') || '"'))`
	default:
		return panelMessageWhere + ` AND instr(lower(m.text), lower(?5)) > 0`
	}
}

func panelMessageArgs(id string, q panelMessageQuery) []any {
	var authors, kinds []string
	var mentions bool
	for _, filter := range q.filters {
		category, value, _ := strings.Cut(filter, ":")
		switch category {
		case "member":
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
	return []any{id, authorFilter, kindFilter, mentions, q.search, q.node, q.edge.From, q.edge.To, q.throughMS}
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
	info, err := readPanelMessageCounts(ctx, tx, id, where, scope, &p)
	if err != nil {
		return p, err
	}
	p.items, err = readPanelMessageItems(ctx, tx, where, scope, q)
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
	ctx context.Context, tx *sql.Tx, id, where string, scope []any, p *panelMessagePage,
) (bounds panelMessageBounds, err error) {
	const unread = "m.seq > s.operator_read_seq AND m.author_kind <> 'operator'"
	countQuery := `SELECT COUNT(*), COALESCE(MIN(m.seq), 0),
		COALESCE(MAX(m.seq), 0), MIN(m.seq) FILTER (WHERE ` + unread + `)
		FROM messages m JOIN swarms s ON m.swarm_id = s.id WHERE ` + where
	search, _ := scope[4].(string)
	if search != "" && utf8.RuneCountInString(search) < 3 {
		bounds, err = countShortMessageSearch(ctx, tx, id, countQuery, scope, p)
	} else {
		err = tx.QueryRowContext(ctx, countQuery, scope...).
			Scan(&p.window.Total, &bounds.first, &bounds.last, &p.unreadFrom)
	}
	if err != nil {
		return bounds, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MIN(m.seq), 0),
		COALESCE(MAX(m.seq), 0), MIN(m.seq) FILTER (WHERE `+unread+`)
		FROM messages m JOIN swarms s ON m.swarm_id = s.id WHERE `+where, scope...).
		Scan(&p.window.Total, &bounds.first, &bounds.last, &p.unreadFrom)
	if err != nil {
		return bounds, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m JOIN swarms s ON m.swarm_id = s.id
		WHERE m.swarm_id = ? AND `+unread, id).Scan(&p.unread)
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
		if err != nil || through == nil {
			return bounds, err
		}
		var count, first, last int64
		var unread *int64
		err = tx.QueryRowContext(ctx, query+` AND m.seq > ?10 AND m.seq <= ?11`,
			append(scope, after, *through)...).Scan(&count, &first, &last, &unread)
		if err != nil {
			return bounds, err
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
	ctx context.Context, tx *sql.Tx, where string, scope []any, q panelMessageQuery,
) (items []contracts.PanelItem, err error) {
	selectMessage := `SELECT m.seq, m.time, m.author_name, m.kind, m.text, m.cites_json,
		(SELECT json_group_array(json_object('asset', asset_id, 'caption', caption) ORDER BY rowid)
		FROM (SELECT rowid, asset_id, substr(COALESCE(NULLIF(caption, ''), series), 1, 280) AS caption
			FROM captures WHERE swarm_id = m.swarm_id AND seq = m.seq ORDER BY rowid LIMIT 12))
		FROM messages m WHERE ` + where + " AND m.seq >= ?10 AND (?11 = 0 OR m.seq <= ?11)"
	query := selectMessage + " ORDER BY m.seq DESC LIMIT ?12"
	if q.first > 0 {
		query = selectMessage + " ORDER BY m.seq ASC LIMIT ?12"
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
	items, err = collectPanelMessageItems(rows)
	if q.first == 0 {
		slices.Reverse(items)
	}
	return items, err
}

func collectPanelMessageItems(rows *sql.Rows) (items []contracts.PanelItem, err error) {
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
