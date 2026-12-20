package cli

import (
	"net/url"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

func registerLabelFlags(cmd *cobra.Command, q *store.LabelQuery) {
	f := cmd.Flags()
	f.BoolVar(&q.Include, "include-labels", false, "Include root labels and owner IDs")
	f.BoolVar(&q.Unlabeled, "unlabeled", false, "Match roots with no labels")
	f.StringArrayVar(&q.Positive, sessionLabelKey, nil, "Match this label ID (repeat for any per group)")
	f.StringArrayVar(&q.Negative, "exclude-label", nil, "Exclude this label ID (repeatable)")
	f.StringArrayVar(&q.Without, "without-label-group", nil, "Match no value in this group ID (repeatable)")
	f.StringArrayVar(&q.Order, "label-sort-order", nil, "Supply each active ID in the requested order")
	f.StringVar(&q.View, "label-view", "", "Page rows or threads")
	f.StringVar(&q.GroupBy, "label-group-by", "", "Count threads per label in this group ID")
	f.StringVar(&q.Bucket, "label-bucket", "", "Select a label ID or none in the grouped view")
	f.StringVar(&q.SortGroup, "label-sort-group", "", "Choose a group ID for label sorting")
	f.StringVar(&q.Revision, "label-catalog-revision", "", "Require the given label catalog revision")
}
func appendLabelValues(values url.Values, q *store.LabelQuery) {
	if q == nil {
		return
	}
	if q.Include {
		values.Set("include_labels", "true")
	}
	if q.Unlabeled {
		values.Set("unlabeled", "true")
	}
	for key, ids := range map[string][]string{
		sessionLabelKey: q.Positive, "exclude_label": q.Negative,
		"without_label_group": q.Without, "label_sort_order": q.Order,
	} {
		for _, id := range ids {
			values.Add(key, id)
		}
	}
	setTrimmedValue(values, "label_view", q.View)
	setTrimmedValue(values, "label_group_by", q.GroupBy)
	setTrimmedValue(values, "label_bucket", q.Bucket)
	setTrimmedValue(values, "label_sort_group", q.SortGroup)
	setTrimmedValue(values, "label_catalog_revision", q.Revision)
}
func checkLabelPage(q SessionListQuery, r *contract.SessionCatalogResponse) error {
	l := q.Labels
	if (l.View == store.LabelThreadView || l.View == "" && q.Sort == sessionLabelKey) && r.Page.Unit != "thread" ||
		l.GroupBy != "" && r.LabelBuckets == nil ||
		l.Revision != "" && r.LabelCatalogRevision != l.Revision {
		return cliErrorf("cli: incomplete session label page")
	}
	for i := range r.Sessions {
		v := &r.Sessions[i]
		if l.Scoped() && v.LabelRootID == "" || q.Sort == sessionLabelKey && v.LabelSortKey == nil {
			return cliErrorf("cli: missing label ownership or sort key")
		}
	}
	return nil
}
func decorateLabelOutput(bundle outputBundle, page SessionListPage) outputBundle {
	r := page.labelResponse
	bundle.jsonValue = r
	if page.computerID != "" {
		bundle.jsonValue = struct {
			*contract.SessionCatalogResponse
			ComputerID string `json:"computer_id"`
		}{r, page.computerID}
	}
	human := bundle.human
	bundle.human = func() (string, error) {
		body, err := human()
		if err != nil {
			return "", err
		}
		unit := r.Page.Unit
		if unit == "" {
			unit = sessionSessionKey
		}
		return body + humanLabel("\nCounting unit  ") + humanLabel(unit), nil
	}
	return bundle
}
