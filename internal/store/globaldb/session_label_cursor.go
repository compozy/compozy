package globaldb

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

const sessionCatalogSortLabel = "label"

// The window, cursor tuple and seek predicate must agree on every tie-breaker.
type labelOrder []string

func labelRankOrder(sort, view string) labelOrder {
	const (
		createdDesc = "stamp DESC"
		unitDesc    = "unit DESC"
		primaryDesc = "primary_at DESC"
	)
	switch sort {
	case sessionCatalogSortLabel:
		order := labelOrder{"class", "rank", "tie", createdDesc, "owner DESC"}
		if view == "rows" {
			order = append(order, "member=owner DESC", "member DESC")
		}
		return order
	case sessionCatalogSortPinned:
		return labelOrder{"pin_position", "pin_id"}
	case sessionCatalogSortManual:
		return labelOrder{"folder_rank", "manual_rank", createdDesc, unitDesc}
	case sessionCatalogSortNavigator:
		return labelOrder{"band", primaryDesc, "unit"}
	case sessionCatalogSortAttention:
		return labelOrder{"band", primaryDesc, "secondary_at DESC", createdDesc, unitDesc}
	case sessionListSortActivity:
		return labelOrder{primaryDesc, "secondary_at DESC", createdDesc, unitDesc}
	case sessionCatalogSortName:
		return labelOrder{"title", createdDesc, unitDesc}
	case sessionCatalogSortCreated:
		return labelOrder{createdDesc, unitDesc}
	default:
		return labelOrder{primaryDesc, createdDesc, unitDesc}
	}
}

func (order labelOrder) anchorSQL() string {
	return "json_array(" + strings.ReplaceAll(strings.Join(order, ","), " DESC", "") + ")"
}

func (order labelOrder) window(after *store.SessionCatalogPosition, guard bool) (string, []any, error) {
	number := func(source, prefix, boundary string) string {
		return `numbered AS MATERIALIZED (
 SELECT *,dense_rank() OVER(ORDER BY ` + prefix + strings.Join(order, ",") + `) AS ordinal FROM ` + source + `
 ), boundary AS (` + boundary + `)`
	}
	if after == nil {
		return number("ranked", "", "SELECT 0 AS start, '[]' AS displaced, '' AS previous, NULL AS prefix"), nil, nil
	}
	if guard && labelPrefixRegistrationErr != nil {
		return "", nil, labelPrefixRegistrationErr
	}
	if after.LabelTuple == "" {
		// Digest-only cursors can still resume from an unchanged unit.
		if len(after.LabelDisplaced) != 0 {
			return "", nil, listcursor.ErrInvalid
		}
		if guard {
			// Bootstrap a digest-only continuation from its unchanged anchor.
			return number("ranked", "", `SELECT COALESCE(MAX(ordinal),0) AS start, json_array(?) AS displaced,
 COALESCE(MAX(`+order.anchorSQL()+`) FILTER (WHERE unit=?),'') AS previous,
 compozy_label_prefix(DISTINCT unit) FILTER (WHERE unit<>?) AS prefix
 FROM numbered WHERE ordinal <= (SELECT MAX(ordinal) FROM numbered WHERE unit=?)`),
				[]any{after.ID, after.ID, after.ID, after.ID}, nil
		}
		return number("ranked", "", `SELECT COALESCE(MAX(ordinal),0) AS start, '[]' AS displaced,
 COALESCE(MAX(`+order.anchorSQL()+`),'') AS previous,NULL AS prefix FROM numbered WHERE unit=?`), []any{after.ID}, nil
	}
	var values []json.RawMessage
	var id string
	if labelTupleDigest(after.LabelTuple, after) != after.LabelAnchor ||
		json.Unmarshal([]byte(after.LabelTuple), &values) != nil || len(values) != len(order) ||
		json.Unmarshal(values[len(values)-1], &id) != nil || id != after.ID {
		return "", nil, listcursor.ErrInvalid
	}
	// Carry previously displaced units along with the latest page boundary.
	excluded, err := json.Marshal(append(slices.Clone(after.LabelDisplaced), after.ID))
	if err != nil {
		return "", nil, err
	}
	// Move issued units into the consumed prefix without changing the saved sort tuple.
	// Keep only those still beyond that tuple for the next continuation.
	source := `(SELECT ranked.*,unit IN (SELECT value FROM json_each(?)) AS issued,
 ` + order.through() + ` AS passed FROM ranked CROSS JOIN (SELECT ? AS saved))`
	// Validate earlier label units in the existing boundary scan. The latest
	// anchor and the bounded pending set can move independently of this hash.
	filter, prefix := "issued AND NOT passed", "NULL"
	if guard {
		filter = "issued AND passed"
		prefix = "compozy_label_prefix(DISTINCT unit) FILTER (WHERE passed AND NOT issued)"
	}
	boundary := `SELECT COALESCE(MAX(ordinal) FILTER (WHERE passed OR issued),0) AS start,
 json_group_array(DISTINCT unit) FILTER (WHERE ` + filter + `) AS displaced,
 ? AS previous, ` + prefix + ` AS prefix FROM numbered`
	return number(source, "issued DESC,", boundary), []any{string(excluded), after.LabelTuple, after.LabelTuple}, nil
}

func (order labelOrder) through() string {
	predicate := "1"
	for i, term := range slices.Backward(order) {
		key, descending := strings.CutSuffix(term, " DESC")
		op := "<"
		if descending {
			op = ">"
		}
		value := fmt.Sprintf("saved->>%d", i)
		predicate = fmt.Sprintf("((%s) %s %s OR ((%s) IS %s AND %s))", key, op, value, key, value, predicate)
	}
	return predicate
}
