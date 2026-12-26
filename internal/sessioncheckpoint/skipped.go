package sessioncheckpoint

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Small lists stay inline. Each large list has one Git object per checkout,
// even when many messages need to retain it.
const inlineSkippedBytes = 8 << 10

type skippedObject struct {
	Blob string `json:"blob"`
}

func skippedRef(ref string) string {
	return strings.TrimSuffix(ref, baselineRefSuffix) + "/skipped"
}

func (g gitRepo) pinCapture(ctx context.Context, ref string, result *CaptureResult) error {
	if !strings.HasSuffix(ref, baselineRefSuffix) || !checkpointRef.MatchString(ref) {
		return g.pinSnapshot(ctx, ref, result.TreeOID)
	}
	result.SkippedPathsJSON = "[]"
	if len(result.SkippedPaths) == 0 {
		return g.pinSnapshot(ctx, ref, result.TreeOID)
	}
	data, err := json.Marshal(result.SkippedPaths)
	if err != nil {
		return err
	}
	if len(data) <= inlineSkippedBytes {
		result.SkippedPathsJSON = string(data)
		return g.pinSnapshot(ctx, ref, result.TreeOID)
	}
	out, err := g.input(ctx, bytes.NewReader(data), "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	oid := strings.TrimSpace(string(out))
	if !validOID(oid) || !validOID(result.TreeOID) {
		return ErrSkippedPathConflict
	}
	marker, err := json.Marshal(skippedObject{Blob: oid})
	if err != nil {
		return err
	}
	result.SkippedPathsJSON = string(marker)
	// Publish both refs in one transaction. A timeout cannot leave half a checkpoint.
	commands := fmt.Sprintf("update %s\x00%s\x00\x00update %s\x00%s\x00\x00", ref, result.TreeOID, skippedRef(ref), oid)
	_, err = g.input(ctx, strings.NewReader(commands), "update-ref", "--no-deref", "-z", "--stdin")
	return err
}

// ReadSkippedPaths resolves a checkpoint's exact exclusions. A missing blob must block restore.
func (s *Store) ReadSkippedPaths(ctx context.Context, root, encoded string) ([]string, error) {
	data := bytes.TrimSpace([]byte(encoded))
	if len(data) > 0 && data[0] == '{' {
		var object skippedObject
		if json.Unmarshal(data, &object) != nil || !validOID(object.Blob) {
			return nil, ErrSkippedPathConflict
		}
		var err error
		data, err = s.shadow(root).run(ctx, "cat-file", "blob", object.Blob)
		if err != nil {
			return nil, err
		}
	}
	var paths []string
	if json.Unmarshal(data, &paths) != nil || paths == nil {
		return nil, ErrSkippedPathConflict
	}
	return paths, nil
}
