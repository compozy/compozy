package contract

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/resources"
)

// ResourcesListParams filters same-source resource visibility for one extension actor.
type ResourcesListParams struct {
	Kind  resources.ResourceKind   `json:"kind,omitempty"`
	Scope *resources.ResourceScope `json:"scope,omitempty"`
	Limit int                      `json:"limit,omitempty"`
}

// ResourceGetParams identifies one canonical resource record by kind and id.
type ResourceGetParams struct {
	Kind resources.ResourceKind `json:"kind"`
	ID   string                 `json:"id"`
}

// ResourceSnapshotRecord carries one snapshot-authored resource definition.
type ResourceSnapshotRecord struct {
	Kind  resources.ResourceKind  `json:"kind"`
	ID    string                  `json:"id"`
	Scope resources.ResourceScope `json:"scope"`
	Spec  json.RawMessage         `json:"spec"`
}

// ResourcesSnapshotParams replaces one extension source snapshot.
type ResourcesSnapshotParams struct {
	SourceVersion int64                    `json:"source_version"`
	Records       []ResourceSnapshotRecord `json:"records"`
}
