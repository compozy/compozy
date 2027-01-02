package globaldb

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

var _ agentoutput.Index = (*SessionRepo)(nil)

func (g *SessionRepo) DeliveryPositions(ctx context.Context, sessionID, after string) ([]agentoutput.Position, error) {
	rows, err := g.readQueries.DeliveryPositions(
		ctx,
		sqlcgen.DeliveryPositionsParams{AfterID: after, SessionID: sessionID},
	)
	if err != nil {
		return nil, err
	}
	result := make([]agentoutput.Position, 0, len(rows))
	for _, row := range rows {
		since, err := store.ParseTimestamp(row.Value)
		if err != nil {
			return nil, err
		}
		result = append(result, agentoutput.Position{SessionID: row.ID, Since: since, Sequence: row.Seq})
	}
	return result, nil
}

func (g *SessionRepo) SaveDeliveryFiles(
	ctx context.Context,
	pos agentoutput.Position,
	turnID, root string,
	at time.Time,
	files []agentoutput.File,
) error {
	return g.executeWriteQuery(ctx, "globaldb.SaveDeliveryFiles", func(ctx context.Context, q *sqlcgen.Queries) error {
		timestamp := store.FormatTimestamp(at)
		for _, file := range files[:min(len(files), agentoutput.MaxFiles)] {
			id := fmt.Sprintf("file:%x", sha256.Sum256([]byte(pos.SessionID+"\x00"+turnID+"\x00"+file.Path)))
			item := sqlcgen.SaveAgentDeliveryParams{DedupeKey: id, Kind: file.Kind(), Title: file.Path, Ref: file.Path,
				Digest: file.Digest, FileSize: file.Size, FirstAt: timestamp, LastAt: timestamp}
			src := sqlcgen.SaveDeliverySourceParams{SessionID: pos.SessionID, TurnID: turnID, Title: file.Path,
				Proof: file.Proof, CheckoutRoot: root, At: timestamp}
			if err := saveAgentOutput(ctx, q, &item, &src); err != nil {
				return err
			}
		}
		return q.AdvanceDeliveryPosition(ctx, sqlcgen.AdvanceDeliveryPositionParams{
			SessionID: pos.SessionID, Value: strconv.FormatInt(pos.Sequence, 10), UpdatedAt: timestamp})
	})
}

func saveAgentOutput(
	ctx context.Context,
	q *sqlcgen.Queries,
	item *sqlcgen.SaveAgentDeliveryParams,
	src *sqlcgen.SaveDeliverySourceParams,
) error {
	owner, err := q.DeliveryOwner(ctx, src.SessionID)
	if err != nil {
		return err
	}
	src.ProfileID, src.WorkspaceID = owner.ProfileID, store.SQLNullString(owner.WorkspaceID)
	src.SourceAgent, src.AgentName = owner.AgentName, owner.OwnerAgent
	src.SessionTitle = redact.String(owner.SessionTitle)
	src.DeliveryID = item.DedupeKey
	if err := q.SaveAgentDelivery(ctx, *item); err != nil {
		return err
	}
	return q.SaveDeliverySource(ctx, *src)
}

func (r *repoBase) projectDeliveryLinks(ctx context.Context, key worktree.PullRequestKey) {
	err := r.executeWriteQuery(
		ctx,
		"globaldb.ProjectDeliveryLinks",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			links, err := q.DeliveryLinks(
				ctx,
				sqlcgen.DeliveryLinksParams{WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch},
			)
			if err != nil {
				return err
			}
			keys, err := json.Marshal([]map[string]string{pullRequestKeyInput(key)})
			if err != nil {
				return err
			}
			data, err := q.ReadForgePullRequests(ctx, string(keys))
			if err != nil {
				return err
			}
			var observation worktree.PullRequestEntry
			if len(data) > 0 {
				if data[0].OriginObservation.Valid {
					observation, err = storedOriginEntry(data[0])
				} else {
					observation, err = pullRequestEntry(data[0])
				}
				if err != nil {
					return err
				}
			}
			return updateDeliveryLinks(ctx, q, key, links, &observation)
		},
	)
	if err != nil {
		slog.WarnContext(ctx, "Cannot index pull requests", "workspace_id", key.WorkspaceID, "error", err)
	}
}

func deliveryPRKey(origin string, number int64) string {
	return fmt.Sprintf("pr:%s#%d", origin, number)
}

func confirmDeliveryLinks(
	ctx context.Context,
	q *sqlcgen.Queries,
	key worktree.PullRequestKey,
	origin string,
	entry *worktree.PullRequestEntry,
) (int64, string, error) {
	f := entry.Facts
	if f == nil || entry.LookupState != "ok" || f.PRNumber == nil {
		return 0, "", nil
	}
	number := int64(*f.PRNumber)
	originWithoutURL := entry.Key.OriginOnly && f.PRURL == ""
	if !matchesLinkedOrigin(*entry, number) && !originWithoutURL {
		return 0, "", nil
	}
	title := strings.TrimSpace(fmt.Sprintf("#%d %s", number, redact.String(f.Title)))
	err := q.ConfirmDeliveryLinks(ctx, sqlcgen.ConfirmDeliveryLinksParams{
		WorkspaceID: store.SQLNullString(key.WorkspaceID),
		RepoKey:     key.RepoKey,
		Branch:      key.Branch,
		DeliveryID:  deliveryPRKey(origin, number),
		Title:       title,
	})
	return number, title, err
}

func updateDeliveryLinks(
	ctx context.Context,
	q *sqlcgen.Queries,
	key worktree.PullRequestKey,
	links []sqlcgen.DeliveryLinksRow,
	entry *worktree.PullRequestEntry,
) error {
	origin := key.RepoKey
	if entry.Key.OriginOnly && entry.Facts != nil && entry.Facts.CanonicalOrigin != "" {
		origin = entry.Facts.CanonicalOrigin
	}
	// Delivery IDs use the lowercase origin. Reject any other change to the repository key.
	deliveryOrigin := strings.ToLower(origin)
	normalized, err := worktree.NormalizeRepoKey("https://" + origin)
	if err != nil || normalized != deliveryOrigin {
		if len(links) > 0 {
			slog.WarnContext(ctx, "Cannot identify the pull request origin", "workspace_id", key.WorkspaceID)
		}
		return nil
	}
	base := sqlcgen.DeleteObsoleteDeliveryLinksParams{
		WorkspaceID: store.SQLNullString(key.WorkspaceID),
		RepoKey:     key.RepoKey,
		Branch:      key.Branch,
	}
	confirmed, title, err := confirmDeliveryLinks(ctx, q, key, deliveryOrigin, entry)
	if err != nil {
		return err
	}
	for _, link := range links {
		n := link.PrNumber.Int64
		base.SessionID = link.SessionID
		base.PrNumber = n
		base.DeliveryID = deliveryPRKey(deliveryOrigin, n)
		if link.Unlinked != 0 {
			base.PrNumber = 0
		}
		if err := q.DeleteObsoleteDeliveryLinks(ctx, base); err != nil {
			return err
		}
		if n == 0 || link.Unlinked != 0 {
			continue
		}
		ref := strings.TrimPrefix(base.DeliveryID, "pr:")
		item := sqlcgen.SaveAgentDeliveryParams{
			DedupeKey: base.DeliveryID,
			Kind:      agentoutput.PullRequest,
			Ref:       ref,
			Title:     ref,
			FirstAt:   link.UpdatedAt,
			LastAt:    link.UpdatedAt,
		}
		src := sqlcgen.SaveDeliverySourceParams{
			SessionID: link.SessionID,
			Title:     ref,
			RepoKey:   key.RepoKey,
			Branch:    key.Branch,
			PrNumber:  n,
			Proof:     agentoutput.Declared,
			At:        link.UpdatedAt,
		}
		if n == confirmed {
			src.Proof = agentoutput.Proven
			src.Title = title
		}
		if err := saveAgentOutput(ctx, q, &item, &src); err != nil {
			return err
		}
	}
	return nil
}
