package swarm

import (
	"cmp"
	"context"
	"database/sql"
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
	// flat shows each message, for example around a citation. notesOnly has the messages of a fold row.
	flat, notesOnly bool
	// authored limits a member filter to the messages that the member sent.
	authored bool
	budget   int
	// itemLimit is for the encoded item of one message. Zero selects panelMessageBytes.
	itemLimit int
	// questions are the open questions of the Swarm. Their items have a status.
	questions []feedQuestion
}

type panelMessagePage struct {
	window     contracts.PanelWindow
	items      []contracts.PanelItem
	unreadFrom *int64
	// unread counts the new messages to the operator. unreadOther is true for any other new message.
	unread      int
	unreadOther bool
	more        bool
	// cut is true when a limit ended the read before the end of the range.
	cut bool
	// questions are for a later page of the same frame, which has no Swarm status.
	questions []feedQuestion
}

const panelMessageWhere = `m.swarm_id = ?1
	AND (?2 IS NULL OR m.author_name IN (SELECT value FROM json_each(?2))
		OR NOT ?11 AND EXISTS (SELECT 1 FROM json_each(m.mentions_json)
			WHERE value IN (SELECT value FROM json_each(?2))))
	AND (?3 IS NULL OR m.kind IN (SELECT value FROM json_each(?3)))
	AND (NOT ?4 OR EXISTS (SELECT 1 FROM json_each(m.mentions_json) WHERE value = 'operator'))
	AND (?6 = '' OR m.author_name = ?6 OR ?6 IN (SELECT value FROM json_each(m.mentions_json)))
	AND (?7 = '' OR m.author_name = ?7 AND ?8 IN (SELECT value FROM json_each(m.mentions_json))
		OR m.author_name = ?8 AND ?7 IN (SELECT value FROM json_each(m.mentions_json)))
	AND (?10 IS NULL OR m.kind <> 'system' OR m.author_name <> 'system' OR m.text <> ?10)`

const panelMessageTrigram = ` AND m.rowid IN (SELECT rowid FROM message_search
	WHERE message_search MATCH ('"' || replace(?5, '"', '""') || '"')
	UNION ALL SELECT rowid FROM messages WHERE ?9 IS NOT NULL AND swarm_id = ?1
		AND kind = 'system' AND author_name = 'system' AND text = ?9)`
const panelMessageSubstring = ` AND (instr(lower(m.text), lower(?5)) > 0
	OR (m.kind = 'system' AND m.author_name = 'system' AND m.text = ?9))`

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
	var members, kinds []string
	var mentions bool
	for _, filter := range q.filters {
		category, value, _ := strings.Cut(filter, ":")
		switch category {
		case roleMember:
			members = append(members, value)
		case "kind":
			kinds = append(kinds, value)
		case mentionsOperator:
			mentions = true
		}
	}
	var memberFilter, kindFilter any
	if len(members) > 0 {
		memberFilter = string(panelJSON(members))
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
		memberFilter,
		kindFilter,
		mentions,
		q.search,
		q.node,
		q.edge.From,
		q.edge.To,
		include,
		exclude,
		q.authored,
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
	if err := p.readItems(ctx, tx, id, scope, &q, info); err != nil || len(p.items) == 0 {
		return p, err
	}
	p.window.First, p.window.Last = itemFirst(&p.items[0]), itemLast(&p.items[len(p.items)-1])
	p.window.HasEarlier = p.window.First > info.first
	p.more = p.window.Last < info.last
	return p, nil
}

func (p *panelMessagePage) readItems(
	ctx context.Context, tx *sql.Tx, id string, scope []any, q *panelMessageQuery, bounds panelMessageBounds,
) error {
	q.limit, q.budget = cmp.Or(q.limit, panelFeedLimit), cmp.Or(q.budget, panelFeedBytes)
	q.itemLimit = cmp.Or(q.itemLimit, panelMessageBytes)
	items, cut, err := readPanelMessageItems(ctx, tx, id, scope, q)
	if err != nil {
		return err
	}
	if err := addReceipts(ctx, tx, id, items); err != nil {
		return err
	}
	for i := range items {
		if len(items[i].Receipts) > 0 {
			if _, err := fitMessageItem(&items[i], id, q.itemLimit); err != nil {
				return err
			}
		}
	}
	if q.folded() {
		if items, err = foldNotes(ctx, tx, scope, q, bounds, items, cut); err != nil {
			return err
		}
		labelFolds(items, id, q)
	}
	p.items, err = limitMessageItems(items, q.limit, q.budget, q.first == 0)
	p.cut = cut || len(p.items) < len(items)
	return err
}

const panelUnreadWhere = "m.seq > s.operator_read_seq AND m.author_kind <> 'operator'"

type panelMessageBounds struct{ first, last int64 }

func readPanelMessageCounts(
	ctx context.Context, db *swarmStore, tx *sql.Tx, id, search, where string, scope []any, p *panelMessagePage,
) (bounds panelMessageBounds, err error) {
	countQuery := `SELECT COUNT(*), COALESCE(MIN(m.seq), 0),
		COALESCE(MAX(m.seq), 0), MIN(m.seq) FILTER (WHERE ` + panelUnreadWhere + `)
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
	return bounds, readPanelUnread(ctx, tx, id, p)
}

// readPanelUnread counts the new messages of all views, so a filter does not change the badge.
func readPanelUnread(ctx context.Context, q rowQuery, id string, p *panelMessagePage) error {
	var total int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (
			WHERE 'operator' IN (SELECT value FROM json_each(m.mentions_json)))
		FROM messages m JOIN swarms s ON m.swarm_id = s.id WHERE m.swarm_id = ? AND `+panelUnreadWhere, id).
		Scan(&total, &p.unread)
	p.unreadOther = total > p.unread
	return err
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

// messageMediaSQL lists the images of message m.
const messageMediaSQL = `(SELECT json_group_array(json_object('asset', asset_id, 'caption', caption) ORDER BY rowid)
		FROM (SELECT rowid, asset_id, substr(COALESCE(NULLIF(caption, ''), series), 1, 280) AS caption
			FROM captures WHERE swarm_id = m.swarm_id AND seq = m.seq ORDER BY rowid LIMIT 12))`

// readPanelMessageItems returns the items in feed order. It is cut when more messages can match.
func readPanelMessageItems(
	ctx context.Context, tx *sql.Tx, id string, scope []any, q *panelMessageQuery,
) (items []contracts.PanelItem, cut bool, err error) {
	query := `SELECT m.seq, m.time, m.author_name, m.author_kind, m.kind, COALESCE(m.headline, ''), m.text,
		m.mentions_json, m.cites_json, COALESCE(m.reply_to, 0), COALESCE(m.via, ''),
		` + messageMediaSQL + `
		FROM messages m WHERE ` + panelMessagePredicate(q.search)
	switch {
	case q.notesOnly:
		query += " AND NOT " + highlightSQL
	case q.folded():
		query += " AND " + highlightSQL
	}
	query += " AND m.seq >= ?12 AND (?13 = 0 OR m.seq <= ?13) ORDER BY m.seq"
	if q.first == 0 {
		query += " DESC"
	}
	rows, err := tx.QueryContext(ctx, query+" LIMIT ?14", append(scope, q.first, q.last, q.limit)...)
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	items, cut, err = collectPanelMessageItems(rows, id, q)
	if q.first == 0 {
		slices.Reverse(items)
	}
	return items, cut || len(items) == q.limit, err
}

func collectPanelMessageItems(
	rows *sql.Rows, id string, q *panelMessageQuery,
) (items []contracts.PanelItem, cut bool, err error) {
	size := len("[]")
	for rows.Next() {
		var message feedMessage
		var mentions, cites, media string
		if err := rows.Scan(
			&message.Seq, &message.Time, &message.Author.Name, &message.Author.Kind, &message.Kind,
			&message.Headline, &message.Text, &mentions, &cites, &message.ReplyTo, &message.Via, &media,
		); err != nil {
			return nil, false, err
		}
		if err := errors.Join(
			jsonv2.Unmarshal([]byte(mentions), &message.Mentions),
			jsonv2.Unmarshal([]byte(cites), &message.Cites),
		); err != nil {
			return nil, false, err
		}
		message.Text = visibleMessageText(&message, q.locale)
		item := panelMessageItem(&message, id, q.locale, q.itemLimit)
		item.Status = questionStatus(q.questions, message.Seq)
		if err := jsonv2.Unmarshal([]byte(media), &item.Media); err != nil {
			return nil, false, err
		}
		itemSize, err := fitMessageItem(&item, id, q.itemLimit)
		if err != nil {
			return nil, false, err
		}
		size += itemSize
		if size > q.budget && len(items) > 0 {
			return items, true, nil
		}
		items = append(items, item)
	}
	return items, false, rows.Err()
}

func visibleMessageText(message *feedMessage, locale panelLanguage) string {
	if message.Kind == system && message.Author.Name == system && message.Text == agyPlanFeed {
		return locale.text("swarm_antigravity_setup_check")
	}
	return message.Text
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
