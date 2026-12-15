package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var labelColor = regexp.MustCompile("^#[0-9A-Fa-f]{6}$")

func labelMissing() error { return store.LabelFailure("not_found", nil) }
func labelDBError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return labelMissing()
	}
	return err
}
func labelDefinition(row sqlcgen.SessionLabel) store.SessionLabel {
	l := store.SessionLabel{
		ID:       row.ID,
		Name:     row.Name,
		NameKey:  row.NameKey,
		Color:    row.Color,
		Position: int(row.Position),
		Archived: row.ArchivedAt.Valid,
	}
	if row.GroupID.Valid {
		l.GroupID = new(row.GroupID.String)
	}
	return l
}

type labelCatalog struct {
	profile  string
	q        *sqlcgen.Queries
	revision int64
	groups   []sqlcgen.SessionLabelGroup
	labels   []sqlcgen.SessionLabel
}

func readDefinitions(ctx context.Context, q *sqlcgen.Queries, p string, active bool) (labelCatalog, error) {
	c := labelCatalog{profile: p, q: q}
	var err error
	c.revision, err = q.ReadLabelRevision(ctx, p)
	if err != nil {
		return c, labelDBError(err)
	}
	c.groups, err = q.ReadLabelGroups(ctx, p)
	if err == nil && active {
		c.labels, err = q.ReadActiveLabels(ctx, p)
	}
	return c, err
}
func (c labelCatalog) version() string { return "c" + strconv.FormatInt(c.revision, 10) }
func (c labelCatalog) group(id string) (sqlcgen.SessionLabelGroup, bool) {
	for _, g := range c.groups {
		if g.ID == id {
			return g, true
		}
	}
	return sqlcgen.SessionLabelGroup{}, false
}
func (c labelCatalog) label(ctx context.Context, id string) (sqlcgen.SessionLabel, error) {
	for _, l := range c.labels {
		if l.ID == id {
			return l, nil
		}
	}
	l, err := c.q.ReadLabelByID(ctx, sqlcgen.ReadLabelByIDParams{ProfileID: c.profile, ID: id})
	return l, labelDBError(err)
}
func (c labelCatalog) next(group string) int64 {
	var n int64
	for _, l := range c.labels {
		if l.GroupID.String == group {
			n = max(n, l.Position+1)
		}
	}
	return n
}

func (g *SessionRepo) ReadLabelCatalog(
	ctx context.Context,
	p string,
	archived bool,
	limit int,
	cursor string,
) (out store.SessionLabelCatalog, err error) {
	if limit < 0 || limit > 100 || !archived && (limit != 0 || cursor != "") {
		return out, store.InvalidLabel("limit", "expected an archive page of 1-100")
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "read labels")) }()
	c, err := readDefinitions(ctx, sqlcgen.New(tx), p, !archived)
	if err != nil {
		return out, err
	}
	out.Revision = c.version()
	out.Groups = []store.SessionLabelGroup{}
	for _, v := range c.groups {
		out.Groups = append(out.Groups, labelGroup(v))
	}
	if archived {
		if limit == 0 {
			limit = 50
		}
		fingerprint := p + "/" + out.Revision
		var after string
		if cursor != "" {
			after, err = listcursor.Decode[string](cursor, 1, "label_archive", fingerprint, 0)
			if err != nil || after == "" {
				return out, listcursor.ErrInvalid
			}
		}
		c.labels, err = c.q.ReadArchivedLabels(
			ctx,
			sqlcgen.ReadArchivedLabelsParams{ProfileID: p, ID: after, Limit: int64(limit + 1)},
		)
		if err != nil {
			return out, err
		}
		out.Page = &store.SessionLabelPage{Limit: limit, HasMore: len(c.labels) > limit}
		if out.Page.HasMore {
			c.labels = c.labels[:limit]
			out.Page.NextCursor, err = listcursor.Encode(1, "label_archive", fingerprint, c.labels[limit-1].ID)
			if err != nil {
				return out, err
			}
		}
	}
	out.Labels = make([]store.SessionLabel, len(c.labels))
	for i, row := range c.labels {
		out.Labels[i] = labelDefinition(row)
	}
	return out, tx.Commit()
}
func labelGroup(v sqlcgen.SessionLabelGroup) store.SessionLabelGroup {
	return store.SessionLabelGroup{ID: v.ID, Name: v.Name, NameKey: v.NameKey, Mode: v.Mode, Position: int(v.Position)}
}
func labelName(s string) (string, string, error) {
	name := norm.NFC.String(strings.TrimSpace(s))
	if name == "" || utf8.RuneCountInString(name) > 40 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", "", store.InvalidLabel("name", "expected 1-40 characters without controls")
	}
	return name, norm.NFC.String(cases.Fold().String(name)), nil
}
func nameConflict() error { return store.LabelFailure("conflict", map[string]string{"field": "name"}) }
func labelLimit(kind, limit string) error {
	return store.LabelFailure("limit", map[string]string{"kind": kind, "limit": limit})
}

func (g *SessionRepo) EditLabelCatalog(
	ctx context.Context,
	p string,
	e store.SessionLabelEdit,
) (result store.SessionLabelResult, err error) {
	if err = validateLabelEdit(e); err != nil {
		return result, err
	}
	err = g.withImmediateTransaction(ctx, "edit labels", func(exec globalSQLExecutor) error {
		c, err := readDefinitions(ctx, sqlcgen.New(exec), p, true)
		if err != nil {
			return err
		}
		if err = store.CheckLabelRevision("catalog", e.ExpectedRevision, c.version()); err != nil {
			return err
		}
		var changed bool
		switch e.Op {
		case "order_labels", "order_groups":
			changed, err = c.reorder(ctx, e, &result)
		case "create_group", "update_group", "delete_group":
			changed, err = c.editGroup(ctx, e, &result)
		default:
			changed, err = c.editLabel(ctx, e, &result, store.FormatTimestamp(g.now()))
		}
		if err != nil {
			return err
		}
		if changed {
			if err = c.q.AdvanceLabelRevision(ctx, p); err != nil {
				return err
			}
			c.revision++
		}
		result.Revision = c.version()
		return ctx.Err()
	})
	return result, err
}
func validateLabelEdit(e store.SessionLabelEdit) error {
	group := e.GroupID != nil || e.ChangeGroup
	id := e.LabelID != ""
	valid := false
	switch e.Op {
	case "create_group":
		valid = !id && !group && e.Name != nil && e.Mode != nil && e.Color == nil
	case "update_group":
		valid = !id && e.GroupID != nil && (e.Name != nil || e.Mode != nil) && e.Color == nil
	case "delete_group":
		valid = !id && e.GroupID != nil && e.Name == nil && e.Mode == nil && e.Color == nil
	case "create_label":
		valid = !id && e.Name != nil && e.Mode == nil
	case "update_label":
		valid = id && e.Mode == nil && (e.Name != nil || e.Color != nil || group)
	case "archive_label", "restore_label":
		valid = id && !group && e.Mode == nil && e.Color == nil && e.Name == nil
	case "order_groups", "order_labels":
		valid = !id && e.Mode == nil && e.Color == nil && e.Name == nil && group == (e.Op == "order_labels")
	}
	if !valid || (e.LabelIDs != nil) != (e.Op == "order_labels") || (e.GroupIDs != nil) != (e.Op == "order_groups") ||
		e.GroupID != nil && *e.GroupID == "" {
		return store.InvalidLabel("op", "missing or incompatible fields")
	}
	return nil
}
func (c labelCatalog) checkConflicts(ctx context.Context, id string) error {
	g, ok := c.group(id)
	if !ok || g.Mode != "single" {
		return nil
	}
	rows, err := c.q.LabelConflicts(
		ctx,
		sqlcgen.LabelConflictsParams{ProfileID: c.profile, GroupID: nullableSessionString(id)},
	)
	if err != nil || len(rows) == 0 {
		return err
	}
	details := map[string]string{"count": strconv.FormatInt(rows[0].Total, 10)}
	for i, row := range rows {
		details[fmt.Sprintf("session_%d", i+1)] = row.SessionID
	}
	return store.LabelFailure("conflict", details)
}

func (c labelCatalog) editGroup(
	ctx context.Context,
	e store.SessionLabelEdit,
	r *store.SessionLabelResult,
) (bool, error) {
	var v sqlcgen.SessionLabelGroup
	var err error
	if e.Op == "create_group" {
		if len(c.groups) >= 20 {
			return false, labelLimit("groups", "20")
		}
		v.ID, err = store.NewID("sg")
		if err != nil {
			return false, err
		}
		v.ProfileID = c.profile
		if n := len(c.groups); n > 0 {
			v.Position = c.groups[n-1].Position + 1
		}
	} else {
		var ok bool
		v, ok = c.group(*e.GroupID)
		if !ok {
			return false, labelMissing()
		}
	}
	if e.Op == "delete_group" {
		count, err := c.q.UnGroupLabels(
			ctx,
			sqlcgen.UnGroupLabelsParams{ProfileID: c.profile, GroupID: nullableSessionString(v.ID), Shift: c.next("")},
		)
		if err != nil {
			return false, err
		}
		r.Ungrouped = new(int(count))
		return true, c.q.DeleteLabelGroup(ctx, sqlcgen.DeleteLabelGroupParams{ProfileID: c.profile, ID: v.ID})
	}
	old := v
	if e.Name != nil {
		v.Name, v.NameKey, err = labelName(*e.Name)
		if err != nil {
			return false, err
		}
	}
	if e.Mode != nil {
		v.Mode = *e.Mode
	}
	if v.Mode != "single" && v.Mode != "multiple" {
		return false, store.InvalidLabel("mode", "expected single or multiple")
	}
	for i, other := range c.groups {
		if v.ID == other.ID {
			c.groups[i] = v
		} else if v.NameKey == other.NameKey {
			return false, nameConflict()
		}
	}
	r.Group = new(labelGroup(v))
	if old == v {
		return false, nil
	}
	if err = c.checkConflicts(ctx, v.ID); err != nil {
		return false, err
	}
	return true, c.q.WriteLabelGroup(ctx, sqlcgen.WriteLabelGroupParams(v))
}

func (c labelCatalog) editLabel(
	ctx context.Context,
	e store.SessionLabelEdit,
	r *store.SessionLabelResult,
	now string,
) (bool, error) {
	var v sqlcgen.SessionLabel
	var err error
	create := e.Op == "create_label"
	if create {
		v.ID, err = store.NewID("sl")
		v.ProfileID = c.profile
		v.Color = "#64748B"
	} else {
		v, err = c.label(ctx, e.LabelID)
	}
	if err != nil {
		return false, err
	}
	old := v
	if e.Name != nil {
		v.Name, v.NameKey, err = labelName(*e.Name)
		if err != nil {
			return false, err
		}
	}
	if e.Color != nil {
		if !labelColor.MatchString(*e.Color) {
			return false, store.InvalidLabel("color", "expected #RRGGBB")
		}
		v.Color = strings.ToUpper(*e.Color)
	}
	if e.GroupID != nil {
		if _, ok := c.group(*e.GroupID); !ok {
			return false, labelMissing()
		}
		v.GroupID = nullableSessionString(*e.GroupID)
	} else if e.ChangeGroup {
		v.GroupID = sql.NullString{}
	}
	if e.Op == "archive_label" && !v.ArchivedAt.Valid {
		v.ArchivedAt = nullableSessionString(now)
	}
	if e.Op == "restore_label" {
		v.ArchivedAt = sql.NullString{}
	}
	if create || old.ArchivedAt.Valid && !v.ArchivedAt.Valid {
		if len(c.labels) >= 100 {
			return false, labelLimit("labels", "100")
		}
		v.Position = c.next(v.GroupID.String)
	} else if old.GroupID != v.GroupID {
		v.Position = c.next(v.GroupID.String)
	}
	if !v.ArchivedAt.Valid {
		for _, l := range c.labels {
			if l.ID != v.ID && l.NameKey == v.NameKey {
				return false, nameConflict()
			}
		}
	}
	r.Label = new(labelDefinition(v))
	if old == v {
		return false, nil
	}
	if err = c.q.WriteLabel(ctx, sqlcgen.WriteLabelParams(v)); err != nil {
		return false, err
	}
	return true, c.checkConflicts(ctx, v.GroupID.String)
}
func exactLabelOrder(ids, expected []string) error {
	a, b := slices.Clone(ids), slices.Clone(expected)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		return store.InvalidLabel("order", "expected every active ID once")
	}
	return nil
}

func (c labelCatalog) reorder(
	ctx context.Context,
	e store.SessionLabelEdit,
	r *store.SessionLabelResult,
) (bool, error) {
	var ids, expected []string
	groups := e.Op == "order_groups"
	if groups {
		ids = e.GroupIDs
		r.GroupIDs = ids
		for _, v := range c.groups {
			expected = append(expected, v.ID)
		}
	} else {
		ids = e.LabelIDs
		r.LabelIDs = ids
		var group string
		if e.GroupID != nil {
			group = *e.GroupID
			if _, ok := c.group(group); !ok {
				return false, labelMissing()
			}
		}
		for _, v := range c.labels {
			if v.GroupID.String == group {
				expected = append(expected, v.ID)
			}
		}
	}
	if err := exactLabelOrder(ids, expected); err != nil {
		return false, err
	}
	if slices.Equal(ids, expected) {
		return false, nil
	}
	for i, id := range ids {
		var err error
		if groups {
			v, _ := c.group(id)
			v.Position = int64(i)
			err = c.q.WriteLabelGroup(ctx, sqlcgen.WriteLabelGroupParams(v))
		} else {
			v, readErr := c.label(ctx, id)
			if readErr != nil {
				return false, readErr
			}
			v.Position = int64(i)
			err = c.q.WriteLabel(ctx, sqlcgen.WriteLabelParams(v))
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}
