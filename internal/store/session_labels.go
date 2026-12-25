package store

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
)

const jsonNullValue = "null"

type SessionLabel struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	NameKey  string  `json:"name_key"`
	Color    string  `json:"color"`
	GroupID  *string `json:"group_id"`
	Position int     `json:"position"`
	Archived bool    `json:"archived"`
}

type SessionLabelGroup struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NameKey  string `json:"name_key"`
	Mode     string `json:"mode"`
	Position int    `json:"position"`
}

type SessionLabelCatalog struct {
	Revision string              `json:"revision"`
	Groups   []SessionLabelGroup `json:"groups"`
	Labels   []SessionLabel      `json:"labels"`
	Page     *SessionLabelPage   `json:"page,omitzero"`
}

type SessionLabelPage struct {
	Limit      int    `json:"limit"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor,omitzero"`
}

type SessionLabelEdit struct {
	ChangeGroup      bool     `json:"-"`
	Op               string   `json:"op"`
	ExpectedRevision string   `json:"expected_revision"`
	LabelID          string   `json:"label_id,omitzero"`
	GroupID          *string  `json:"group_id,omitzero"`
	Name             *string  `json:"name,omitzero"`
	Mode             *string  `json:"mode,omitzero"`
	Color            *string  `json:"color,omitzero"`
	LabelIDs         []string `json:"label_ids,omitzero"`
	GroupIDs         []string `json:"group_ids,omitzero"`
}

type SessionLabelResult struct {
	Revision  string             `json:"revision"`
	Label     *SessionLabel      `json:"label,omitzero"`
	Group     *SessionLabelGroup `json:"group,omitzero"`
	LabelIDs  []string           `json:"label_ids,omitzero"`
	GroupIDs  []string           `json:"group_ids,omitzero"`
	Ungrouped *int               `json:"ungrouped,omitzero"`
}

type RootLabels struct {
	RootID          string   `json:"root_id"`
	Revision        string   `json:"revision"`
	CatalogRevision string   `json:"catalog_revision"`
	LabelIDs        []string `json:"label_ids"`
}

type RootLabelChange struct {
	ExpectedRevision string   `json:"expected_revision"`
	CatalogRevision  string   `json:"catalog_revision"`
	Add              []string `json:"add,omitzero"`
	Remove           []string `json:"remove,omitzero"`
	ClearGroup       string   `json:"clear_group,omitzero"`
}

type SessionLabelBucket struct {
	LabelID       *string       `json:"label_id"`
	Total         int           `json:"total"`
	ArchivedLabel *SessionLabel `json:"archived_label,omitzero"`
}

type SessionLabelSortKey struct {
	RootID    string    `json:"root_id"`
	CreatedAt time.Time `json:"created_at"`
	ValueID   *string   `json:"value_id"`
	Archived  bool      `json:"archived"`
	Position  *int      `json:"position"`
}

type LabelOwner struct{ ProfileID, WorkspaceID, SessionID string }

type SessionLabelStore interface {
	ReadLabelCatalog(context.Context, string, bool, int, string) (SessionLabelCatalog, error)
	EditLabelCatalog(context.Context, string, SessionLabelEdit) (SessionLabelResult, error)
	RootLabels(context.Context, LabelOwner) (RootLabels, error)
	ChangeRootLabels(context.Context, LabelOwner, RootLabelChange) (RootLabels, error)
}

type LabelError struct {
	Code            string
	Message         string
	Details         map[string]string
	CurrentRevision string
}

func (e *LabelError) Error() string { return e.Code + ": " + e.Message }

func LabelFailure(kind string, details map[string]string) *LabelError {
	messages := map[string]string{
		"invalid":       "Check the label fields.",
		"forbidden":     "You cannot manage labels for this profile.",
		"not_found":     "Session, group or label unavailable.",
		"root_required": "Only the top-level session can have labels.",
		"stale":         "Labels changed. Reload and try again.",
		"conflict":      "Resolve conflicting labels first.",
		"archived":      "Restore the label before adding it.",
		"limit":         "The label catalog is full.",
	}
	if msg, ok := messages[kind]; ok {
		return &LabelError{Code: "session_label_" + kind, Message: msg, Details: details}
	}
	return &LabelError{Code: "session_labels_unavailable", Message: "Labels are unavailable. Try again."}
}
func InvalidLabel(field, reason string) error {
	return LabelFailure("invalid", map[string]string{"field": field, "reason": reason})
}
func CheckLabelRevision(kind, expected, current string) error {
	if expected == "" {
		return InvalidLabel(kind, "revision required")
	}
	if expected == current {
		return nil
	}
	e := LabelFailure("stale", map[string]string{"kind": kind})
	e.CurrentRevision = current
	return e
}
func (l SessionLabel) Group() string {
	if l.GroupID == nil {
		return ""
	}
	return *l.GroupID
}

// A missing group retains the previous membership, explicit null detaches it.
func (e *SessionLabelEdit) UnmarshalJSON(data []byte) error {
	type wire SessionLabelEdit
	var v wire
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for k, value := range fields {
		if k != "group_id" && string(value) == jsonNullValue {
			return InvalidLabel(k, "unexpected null")
		}
	}
	_, v.ChangeGroup = fields["group_id"]
	*e = SessionLabelEdit(v)
	return nil
}
func (e SessionLabelEdit) MarshalJSON() ([]byte, error) {
	type wire SessionLabelEdit
	if e.ChangeGroup && e.GroupID == nil {
		return json.Marshal(struct {
			wire
			GroupID *string `json:"group_id"`
		}{wire: wire(e)})
	}
	return json.Marshal(wire(e))
}
