package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

var _ agentoutput.Reader = (*InstanceRepo)(nil)

type deliveryCursor struct{ At, ID, Since string }

func (g *InstanceRepo) ListAgentDeliveries(ctx context.Context, q agentoutput.Query) (agentoutput.Page, error) {
	var page agentoutput.Page
	if err := q.Validate(); err != nil {
		return page, err
	}
	if err := g.checkReady(ctx, "list agent deliveries"); err != nil {
		return page, err
	}
	since, until, err := q.Period(g.now())
	if err != nil {
		return page, err
	}
	q.WorkspaceIDs = slices.Clone(q.WorkspaceIDs)
	slices.Sort(q.WorkspaceIDs)
	raw := q.Cursor
	q.Cursor = ""
	fingerprint, err := listcursor.Fingerprint(q)
	if err != nil {
		return page, err
	}
	cursor := deliveryCursor{Since: store.FormatNullableTimestamp(since)}
	if raw != "" {
		cursor, err = listcursor.Decode[deliveryCursor](raw, 1, "agent_deliveries", fingerprint, 0)
		if err != nil || cursor.At == "" || cursor.ID == "" {
			return page, listcursor.ErrInvalid
		}
	}
	page.Labels = agentoutput.Labels("en")
	page.Limit = q.Limit
	page.Items = []agentoutput.Delivery{}
	page.FilesSince, err = g.readQueries.GetAppMetadata(ctx, "agent_output.start")
	if err != nil || len(q.WorkspaceIDs) == 0 {
		return page, err
	}
	statement, args := deliveryCatalog(q, cursor, store.FormatNullableTimestamp(until))
	rows, err := g.readDB.QueryContext(ctx, statement, args...)
	if err != nil {
		return page, fmt.Errorf("store: list deliveries: %w", err)
	}
	files, err := readDeliveryPage(rows, &page)
	if err != nil {
		return page, err
	}
	for _, file := range files {
		item := &page.Items[file.index]
		item.FileState = file.state(ctx, item.Ref)
		if err := ctx.Err(); err != nil {
			return page, err
		}
	}
	page.Declared = page.Total - page.Confirmed
	if len(page.Items) > q.Limit {
		page.Items = page.Items[:q.Limit]
		last := &page.Items[q.Limit-1]
		cursor.At, cursor.ID = last.LastAt, last.ID
		page.NextCursor, err = listcursor.Encode(1, "agent_deliveries", fingerprint, cursor)
	}
	return page, err
}

// dynamic-sql: only authorized workspaces and requested filters participate in the grouped page.
func deliveryCatalog(q agentoutput.Query, cursor deliveryCursor, until string) (string, []any) {
	args := []any{q.ProfileID, q.Agent}
	for _, id := range q.WorkspaceIDs {
		args = append(args, id)
	}
	where := "COALESCE(s.workspace_id,'') IN (?" + strings.Repeat(",?", len(q.WorkspaceIDs)-1) + ")"
	if q.Kind != "" {
		where += " AND d.kind=?"
		args = append(args, q.Kind)
	}
	if cursor.Since != "" {
		where += " AND s.at>=?"
		args = append(args, cursor.Since)
	}
	if until != "" {
		where += " AND s.at<?"
		args = append(args, until)
	}
	having := ""
	if q.Proof != "" {
		having = " HAVING MAX(proof)=?"
		args = append(args, q.Proof)
	}
	after := ""
	if cursor.ID != "" {
		after = " WHERE (last_at,delivery_id)<(?,?)"
		args = append(args, cursor.At, cursor.ID)
	}
	args = append(args, q.Limit+1)
	return `WITH visible AS MATERIALIZED (
 SELECT s.* FROM agent_delivery_sources s JOIN agent_deliveries d ON d.dedupe_key=s.delivery_id
 WHERE s.profile_id=? AND s.agent_name=? AND ` + where + `
 ), grouped AS (
 SELECT delivery_id,MAX(proof) AS strength,MIN(at) AS first_at,MAX(at) AS last_at,COUNT(DISTINCT session_id) AS sessions
 FROM visible GROUP BY delivery_id` + having + `
 ), page AS (
 SELECT * FROM grouped` + after + ` ORDER BY last_at DESC,delivery_id DESC LIMIT ?
 ), totals AS (
 SELECT COUNT(*) AS total,COUNT(*) FILTER(WHERE strength='proven') AS confirmed FROM grouped
 )
 SELECT t.total,t.confirmed,p.delivery_id,p.strength,p.first_at,p.last_at,p.sessions,
 d.kind,d.ref,d.digest,d.file_size,v.profile_id,v.workspace_id,COALESCE(w.name,'Global'),
 v.source_agent,v.session_id,v.session_title,v.turn_id,v.title,v.proof,v.forge_account,
 v.at,v.checkout_root,s.id IS NULL,
 CASE WHEN f.origin_observation IS NOT NULL THEN json_extract(f.origin_observation,'$.state') ELSE f.pr_state END,
 CASE WHEN f.origin_observation IS NOT NULL THEN json_extract(f.origin_observation,'$.fetched_at') ELSE f.observed_at END,
 CASE WHEN f.origin_observation IS NOT NULL THEN json_extract(f.origin_observation,'$.url') ELSE f.pr_url END
 FROM totals t LEFT JOIN page p ON TRUE
 LEFT JOIN agent_deliveries d ON d.dedupe_key=p.delivery_id
 LEFT JOIN visible v ON v.delivery_id=p.delivery_id
 LEFT JOIN workspaces w ON w.id=v.workspace_id
 LEFT JOIN sessions s ON s.id=v.session_id AND s.profile_id=v.profile_id AND s.workspace_id=COALESCE(v.workspace_id,'')
 LEFT JOIN forge_pull_requests f ON f.workspace_id=v.workspace_id AND f.repo_key=v.repo_key AND f.branch=v.branch
 AND v.pr_number=CASE WHEN f.origin_observation IS NOT NULL THEN json_extract(f.origin_observation,'$.number')
 ELSE f.pr_number END
 ORDER BY p.last_at DESC,p.delivery_id DESC,v.proof DESC,v.at DESC,v.session_id,v.turn_id`, args
}

type agentDeliveryRow struct {
	id, proof, first, last, kind, ref, digest                                                         sql.NullString
	sessions, size                                                                                    sql.NullInt64
	profile, workspace, label, agent, session, sessionTitle, turn, title, evidence, account, at, root sql.NullString
	deleted                                                                                           bool
	state, observed, url                                                                              sql.NullString
}

type deliveryFile struct {
	index        int
	root, digest string
	size         int64
}

func readDeliveryPage(rows *sql.Rows, page *agentoutput.Page) (files []deliveryFile, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	var item *agentoutput.Delivery
	for rows.Next() {
		var r agentDeliveryRow
		if err := rows.Scan(
			&page.Total,
			&page.Confirmed,
			&r.id,
			&r.proof,
			&r.first,
			&r.last,
			&r.sessions,
			&r.kind,
			&r.ref,
			&r.digest,
			&r.size,
			&r.profile,
			&r.workspace,
			&r.label,
			&r.agent,
			&r.session,
			&r.sessionTitle,
			&r.turn,
			&r.title,
			&r.evidence,
			&r.account,
			&r.at,
			&r.root,
			&r.deleted,
			&r.state,
			&r.observed,
			&r.url,
		); err != nil {
			return nil, err
		}
		if !r.id.Valid {
			continue
		}
		if item == nil || item.ID != r.id.String {
			page.Items = append(page.Items, agentoutput.Delivery{
				ID:           r.id.String,
				Proof:        r.proof.String,
				FirstAt:      r.first.String,
				LastAt:       r.last.String,
				Kind:         r.kind.String,
				Title:        redact.String(r.title.String),
				Ref:          r.ref.String,
				SessionCount: int(r.sessions.Int64),
			})
			if len(page.Items) > page.Limit {
				break
			}
			item = &page.Items[len(page.Items)-1]
			if item.Kind != agentoutput.PullRequest {
				files = append(files, deliveryFile{
					index: len(page.Items) - 1, root: r.root.String, digest: r.digest.String, size: r.size.Int64,
				})
			}
		}
		r.addSource(item)
	}
	return files, rows.Err()
}

func (r *agentDeliveryRow) addSource(item *agentoutput.Delivery) {
	src := agentoutput.DeliverySource{
		ProfileID:      r.profile.String,
		WorkspaceID:    r.workspace.String,
		WorkspaceName:  r.label.String,
		Agent:          r.agent.String,
		SessionTitle:   redact.String(r.sessionTitle.String),
		SessionDeleted: r.deleted,
		TurnID:         r.turn.String,
		Title:          redact.String(r.title.String),
		Proof:          r.evidence.String,
		ForgeAccount:   r.account.String,
		At:             r.at.String,
	}
	if !r.deleted {
		src.SessionID = r.session.String
	}
	item.Sources = append(item.Sources, src)
	if item.Kind != agentoutput.PullRequest || src.Proof != agentoutput.Proven || r.observed.String <= item.ObservedAt {
		return
	}
	repo, number, ok := worktree.PullRequestURLIdentity(r.url.String)
	if r.url.String != "" && (!ok || fmt.Sprintf("pr:%s#%d", repo, number) != item.ID) {
		return
	}
	item.ObservedAt, item.PRState = r.observed.String, r.state.String
	item.Ref = cmp.Or(r.url.String, r.ref.String)
}

func (f deliveryFile) state(ctx context.Context, path string) string {
	current, size, err := fileutil.DeliveryDigest(ctx, f.root, filepath.FromSlash(path), &f.size)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case err != nil:
		return "unavailable"
	case size != f.size:
		return "changed"
	case current == "" || f.digest == "":
		return "unavailable"
	case current != f.digest:
		return "changed"
	default:
		return "unchanged"
	}
}
