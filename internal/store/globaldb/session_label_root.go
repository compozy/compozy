package globaldb

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SessionLabelStore = (*SessionRepo)(nil)

func (g *SessionRepo) RootLabels(ctx context.Context, o store.LabelOwner) (out store.RootLabels, err error) {
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "read root labels")) }()
	out, err = rootSelection(ctx, tx, o, nil)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (g *SessionRepo) ChangeRootLabels(
	ctx context.Context,
	o store.LabelOwner,
	change store.RootLabelChange,
) (out store.RootLabels, err error) {
	err = g.withImmediateTransaction(ctx, "change root labels", func(exec globalSQLExecutor) error {
		var e error
		out, e = rootSelection(ctx, exec, o, &change)
		if e != nil {
			return e
		}
		return ctx.Err()
	})
	return out, err
}

func rootSelection(
	ctx context.Context,
	exec globalSQLExecutor,
	o store.LabelOwner,
	change *store.RootLabelChange,
) (out store.RootLabels, err error) {
	query := store.SessionCatalogPageQuery{
		ReadScope:   store.ReadScope{ProfileID: o.ProfileID},
		WorkspaceID: labelWorkspace(o.WorkspaceID),
	}
	graph, err := readLabelGraph(ctx, exec, query, nil)
	if err != nil {
		return out, err
	}
	root, err := graph.resolve(o.SessionID)
	if err != nil {
		return out, err
	}
	if root == "" {
		return out, labelMissing()
	}
	if root != o.SessionID {
		return out, store.LabelFailure("root_required", map[string]string{"root_id": root})
	}
	q := sqlcgen.New(exec)
	c, err := readDefinitions(ctx, q, o.ProfileID, change != nil)
	if err != nil {
		return out, err
	}
	out = store.RootLabels{
		RootID:          root,
		Revision:        graph[root].revision,
		CatalogRevision: c.version(),
		LabelIDs:        []string{},
	}
	current, err := labelSelections(ctx, q, []string{root})
	if err != nil {
		return out, err
	}
	if change != nil {
		if err := store.CheckLabelRevision("catalog", change.CatalogRevision, out.CatalogRevision); err != nil {
			return out, err
		}
		if err := store.CheckLabelRevision("root", change.ExpectedRevision, out.Revision); err != nil {
			return out, err
		}
		changed, err := c.applySelection(ctx, root, current[root], *change)
		if err != nil {
			return out, err
		}
		if changed {
			rev, err := strconv.ParseInt(out.Revision[1:], 10, 64)
			if err != nil {
				return out, err
			}
			out.Revision = "r" + strconv.FormatInt(rev+1, 10)
			current, err = labelSelections(ctx, q, []string{root})
			if err != nil {
				return out, err
			}
		}
	}
	for _, l := range current[root] {
		out.LabelIDs = append(out.LabelIDs, l.ID)
	}
	return out, nil
}

func (c labelCatalog) applySelection(
	ctx context.Context,
	id string,
	old []store.SessionLabel,
	ch store.RootLabelChange,
) (bool, error) {
	if (ch.ClearGroup != "") == (len(ch.Add)+len(ch.Remove) > 0) {
		return false, store.InvalidLabel("clear_group", "choose either clear or add/remove")
	}
	if ch.ClearGroup != "" {
		if _, ok := c.group(ch.ClearGroup); !ok {
			return false, labelMissing()
		}
	}
	existing := map[string]bool{}
	for _, l := range old {
		existing[l.ID] = true
	}
	remove, add, single := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, v := range ch.Remove {
		if !existing[v] {
			if _, err := c.label(ctx, v); err != nil {
				return false, err
			}
		}
		remove[v] = true
	}
	if err := c.validateAdditions(ctx, ch.Add, existing, remove, add, single); err != nil {
		return false, err
	}
	drop := droppedLabels(old, ch.ClearGroup, remove, single)
	if len(add)+len(drop) == 0 {
		return false, nil
	}
	if err := c.q.AdvanceRootRevision(ctx, id); err != nil {
		return false, err
	}
	for _, v := range drop {
		if err := c.q.RemoveRootLabel(ctx, sqlcgen.RemoveRootLabelParams{SessionID: id, LabelID: v}); err != nil {
			return false, err
		}
	}
	for v := range add {
		if err := c.q.AssignRootLabel(
			ctx,
			sqlcgen.AssignRootLabelParams{SessionID: id, LabelID: v, ProfileID: c.profile},
		); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c labelCatalog) validateAdditions(
	ctx context.Context, ids []string, existing, remove, add map[string]bool, single map[string]string,
) error {
	for _, v := range ids {
		if remove[v] {
			return store.InvalidLabel("add", "overlapping IDs")
		}
		l, err := c.label(ctx, v)
		if err != nil {
			return err
		}
		if l.ArchivedAt.Valid {
			return store.LabelFailure("archived", nil)
		}
		if group, ok := c.group(l.GroupID.String); ok && group.Mode == labelGroupSingle {
			if prev := single[group.ID]; prev != "" && prev != v {
				return store.InvalidLabel("add", "multiple values in a single group")
			}
			single[group.ID] = v
		}
		if !existing[v] {
			add[v] = true
		}
	}
	return nil
}

func droppedLabels(
	old []store.SessionLabel,
	clearGroup string,
	remove map[string]bool,
	single map[string]string,
) []string {
	var drop []string
	for _, l := range old {
		replace := single[l.Group()]
		if remove[l.ID] || clearGroup != "" && l.Group() == clearGroup || replace != "" && replace != l.ID {
			drop = append(drop, l.ID)
		}
	}
	return drop
}
