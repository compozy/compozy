package store

import (
	"slices"
	"strings"
	"time"
)

const (
	LabelSort       = "label"
	LabelThreadView = "threads"
	LabelNone       = "none"
)

type LabelQuery struct {
	Include   bool     `json:"include_labels,omitempty"`
	Positive  []string `json:"label,omitempty"`
	Negative  []string `json:"exclude_label,omitempty"`
	Unlabeled bool     `json:"unlabeled,omitempty"`
	Without   []string `json:"without_label_group,omitempty"`
	SortGroup string   `json:"label_sort_group,omitempty"`
	Order     []string `json:"label_sort_order,omitempty"`
	Revision  string   `json:"label_catalog_revision,omitempty"`
	View      string   `json:"label_view,omitempty"`
	GroupBy   string   `json:"label_group_by,omitempty"`
	Bucket    string   `json:"label_bucket,omitempty"`
}

func (q LabelQuery) Scoped() bool {
	return q.Revision != "" || q.SortGroup != "" || q.GroupBy != "" || q.Bucket != "" ||
		len(q.Positive)+len(q.Negative)+len(q.Order)+len(q.Without) > 0 ||
		q.Unlabeled
}
func (q *LabelQuery) Enabled() bool { return q != nil && (q.Include || q.View != "" || q.Scoped()) }

// Normalized returns a request-local copy. An absent filter stays absent in cursor fingerprints.
func (q *LabelQuery) Normalized(sort string, scope ReadScope, pinned SessionPinnedFilter) (*LabelQuery, error) {
	if !q.Enabled() && sort != LabelSort {
		return nil, nil
	}
	var value LabelQuery
	if q != nil {
		value = *q
	}
	if err := value.Normalize(sort, scope, pinned); err != nil {
		return nil, err
	}
	return &value, nil
}

func (q LabelQuery) validOrder(sort string) bool {
	return (sort == LabelSort) == (q.SortGroup != "") &&
		(q.SortGroup != LabelNone || q.Revision != "") &&
		(len(q.Order) == 0 || q.SortGroup != "" && q.SortGroup != LabelNone && q.Revision != "")
}

func (q *LabelQuery) Normalize(sort string, scope ReadScope, pinned SessionPinnedFilter) error {
	if q == nil {
		if sort == LabelSort {
			return InvalidLabel("label_view", "incompatible scope, bucket, view or order")
		}
		return nil
	}
	if q.View == "" && sort == LabelSort {
		q.View = LabelThreadView
	}
	if !q.validOrder(sort) || q.Bucket != "" && q.GroupBy == "" ||
		scope.AllProfiles && q.Scoped() ||
		(q.View != "" && q.View != LabelThreadView && q.View != "rows") ||
		pinned == SessionPinnedOnly && (q.View == LabelThreadView || sort == LabelSort) {
		return InvalidLabel("label_view", "incompatible scope, bucket, view or order")
	}
	return q.normalizeSets()
}

func (q *LabelQuery) normalizeSets() error {
	for _, set := range []*[]string{&q.Positive, &q.Negative, &q.Without} {
		ids := slices.Clone(*set)
		slices.Sort(ids)
		*set = slices.Compact(ids)
		for _, id := range *set {
			if id == "" || strings.TrimSpace(id) != id {
				return InvalidLabel("label", "expected ID")
			}
		}
	}
	for _, id := range q.Positive {
		if q.Unlabeled || slices.Contains(q.Negative, id) {
			return InvalidLabel("label", "contradictory predicates")
		}
	}
	return nil
}

type LabelProjection struct {
	RootID, Revision string
	Labels           []SessionLabel
	Key              *SessionLabelSortKey
}
type LabelPage struct {
	Revision, Unit string
	Buckets        []SessionLabelBucket
	Members        map[string]LabelProjection
	// Keys are the ranked units, which can be context-only owners outside the matching rows.
	LastActivityAt map[string]*time.Time
	Next           *SessionCatalogPosition
	Eligible       map[string]bool
}
type LabelLiveRow struct {
	ID, Workspace, Profile, Parent, Kind, Badge, CatalogKind string
	Match, Blocked, ChildOnly                                bool
	Created, Primary, Secondary, Title                       string
	Band                                                     int
}
