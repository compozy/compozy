package globaldb

import (
	"database/sql"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	labelDeleteGroup = "delete_group"
	labelUpdateGroup = "update_group"
	labelGroupSingle = "single"
	labelOrderGroups = "order_groups"
	labelCreateGroup = "create_group"
	labelOrderValues = "order_labels"
)

func validateLabelEdit(e store.SessionLabelEdit) error {
	if e.GroupID != nil && *e.GroupID == "" ||
		(e.LabelIDs != nil) != (e.Op == labelOrderValues) ||
		(e.GroupIDs != nil) != (e.Op == labelOrderGroups) ||
		!validLabelOperation(e) {
		return store.InvalidLabel("op", "missing or incompatible fields")
	}
	return nil
}

func validLabelOperation(e store.SessionLabelEdit) bool {
	group := e.GroupID != nil || e.ChangeGroup
	id := e.LabelID != ""
	switch e.Op {
	case labelCreateGroup, labelUpdateGroup, labelDeleteGroup:
		return !id && e.Color == nil && validGroupOperation(e)
	case "create_label":
		return !id && e.Name != nil && e.Mode == nil
	case "update_label":
		return id && e.Mode == nil && (e.Name != nil || e.Color != nil || group)
	case "archive_label", "restore_label":
		return id && !group && e.Mode == nil && e.Color == nil && e.Name == nil
	case labelOrderGroups, labelOrderValues:
		return validLabelOrderFields(e, group)
	}
	return false
}

func validGroupOperation(e store.SessionLabelEdit) bool {
	switch e.Op {
	case labelCreateGroup:
		return e.GroupID == nil && !e.ChangeGroup && e.Name != nil && e.Mode != nil
	case labelUpdateGroup:
		return e.GroupID != nil && (e.Name != nil || e.Mode != nil)
	default:
		return e.GroupID != nil && e.Name == nil && e.Mode == nil
	}
}

func validLabelOrderFields(e store.SessionLabelEdit, group bool) bool {
	return e.LabelID == "" && e.Mode == nil && e.Color == nil && e.Name == nil && group == (e.Op == labelOrderValues)
}

func (c labelCatalog) updateLabelFields(v *sqlcgen.SessionLabel, e store.SessionLabelEdit, now string) error {
	var err error
	if e.Name != nil {
		v.Name, v.NameKey, err = labelName(*e.Name)
		if err != nil {
			return err
		}
	}
	if e.Color != nil {
		if !labelColor.MatchString(*e.Color) {
			return store.InvalidLabel("color", "expected #RRGGBB")
		}
		v.Color = strings.ToUpper(*e.Color)
	}
	if e.GroupID != nil {
		if _, ok := c.group(*e.GroupID); !ok {
			return labelMissing()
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
	return nil
}
