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

func (order labelOrder) tuple() string {
	return strings.ReplaceAll(strings.Join(order, ","), " DESC", "")
}

func (order labelOrder) boundary(after *store.SessionCatalogPosition) (string, []any, error) {
	if after == nil {
		return "SELECT 0 AS start, '' AS previous", nil, nil
	}
	if after.LabelTuple == "" {
		// Digest-only cursors can still resume from an unchanged unit.
		return "SELECT COALESCE(MAX(ordinal),0) AS start,COALESCE(MAX(anchor),'') AS previous FROM numbered WHERE unit=?",
			[]any{
				after.ID,
			}, nil
	}
	var values []json.RawMessage
	var id string
	if labelTupleDigest(after.LabelTuple) != after.LabelAnchor ||
		json.Unmarshal([]byte(after.LabelTuple), &values) != nil || len(values) != len(order) ||
		json.Unmarshal(values[len(values)-1], &id) != nil || id != after.ID {
		return "", nil, listcursor.ErrInvalid
	}
	// Only seek by value when the unit left the set. A surviving unit must retain its original rank key.
	return `SELECT COALESCE(MAX(ordinal),
 (SELECT MAX(ordinal) FROM numbered CROSS JOIN (SELECT ? AS saved) WHERE ` + order.before() + `),0) AS start,
 COALESCE(MAX(anchor),?) AS previous FROM numbered WHERE unit=?`,
		[]any{after.LabelTuple, after.LabelTuple, after.ID}, nil
}

func (order labelOrder) before() string {
	predicate := "0"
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
