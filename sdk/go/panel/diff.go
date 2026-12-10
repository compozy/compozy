package panel

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// Diff returns a deterministic RFC 6902 patch between the JSON representations
// of two trees. Arrays are replaced as a unit. Use collection frames to update
// an individual window in a large list or feed.
func Diff(previous, next contracts.Panel) ([]contracts.PatchOp, error) {
	before, err := json.Marshal(previous)
	if err != nil {
		return nil, err
	}
	after, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	return diffValue(nil, "", before, after), nil
}

var escapePointer = strings.NewReplacer("~", "~0", "/", "~1")

func diffValue(ops []contracts.PatchOp, path string, before, after json.RawMessage) []contracts.PatchOp {
	switch {
	case bytes.Equal(before, after):
		return ops
	case before == nil:
		return append(ops, contracts.PatchOp{Op: "add", Path: path, Value: after})
	case after == nil:
		return append(ops, contracts.PatchOp{Op: "remove", Path: path})
	case before[0] == '{' && after[0] == '{':
		var previous, next map[string]json.RawMessage
		if json.Unmarshal(before, &previous) != nil || json.Unmarshal(after, &next) != nil {
			return append(ops, contracts.PatchOp{Op: "replace", Path: path, Value: after})
		}
		return diffObject(ops, path, previous, next)
	default:
		return append(ops, contracts.PatchOp{Op: "replace", Path: path, Value: after})
	}
}

func diffObject(
	ops []contracts.PatchOp, path string, previous, next map[string]json.RawMessage,
) []contracts.PatchOp {
	keys := maps.Clone(previous)
	maps.Copy(keys, next)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		ops = diffValue(ops, path+"/"+escapePointer.Replace(key), previous[key], next[key])
	}
	return ops
}
