package store

import "time"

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
