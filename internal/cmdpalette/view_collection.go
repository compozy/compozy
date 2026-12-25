package cmdpalette

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ViewCollectionOp string

const (
	ViewCollectionAppend       ViewCollectionOp = "append"
	ViewCollectionPrepend      ViewCollectionOp = "prepend"
	ViewCollectionReplaceRange ViewCollectionOp = "replace_range"
	ViewCollectionReset        ViewCollectionOp = "reset"
	maxViewCollectionItems                      = 200
)

// ViewCollection updates one block at the base revision. Range bounds are inclusive sequence numbers.
type ViewCollection struct {
	From     string            `json:"from"`
	Block    string            `json:"block"`
	Op       ViewCollectionOp  `json:"op"`
	Items    []json.RawMessage `json:"items"`
	FirstSeq *int64            `json:"first_seq,omitempty"`
	LastSeq  *int64            `json:"last_seq,omitempty"`
}

func validateViewCollection(frame ViewFrame) error {
	collection := frame.Collection
	if strings.TrimSpace(collection.From) == "" || collection.From == frame.Revision {
		return viewValidationError("collection.from", "requires a base distinct from the frame revision")
	}
	if strings.TrimSpace(collection.Block) == "" {
		return viewValidationError("collection.block", "is required")
	}
	switch collection.Op {
	case ViewCollectionAppend, ViewCollectionPrepend, ViewCollectionReset:
	case ViewCollectionReplaceRange:
		if collection.FirstSeq == nil || collection.LastSeq == nil {
			return viewValidationError("collection", "replace_range requires first_seq and last_seq")
		}
	default:
		return viewValidationError("collection.op", "unknown operation %q", collection.Op)
	}
	if err := validateViewCollectionRange(collection); err != nil {
		return err
	}
	if collection.Items == nil || len(collection.Items) > maxViewCollectionItems {
		return viewValidationError("collection.items", "requires an array of up to %d items", maxViewCollectionItems)
	}
	for index, item := range collection.Items {
		if !json.Valid(item) {
			return viewValidationError(fmt.Sprintf("collection.items[%d]", index), "requires a JSON value")
		}
	}
	wire, err := json.Marshal(frame)
	if err != nil {
		return fmt.Errorf("cmd palette view: encode collection frame: %w", err)
	}
	if len(wire) > MaxViewWireBytes {
		return viewValidationError("collection", "frame is %d bytes; maximum is %d", len(wire), MaxViewWireBytes)
	}
	return nil
}

func validateViewCollectionRange(collection *ViewCollection) error {
	first, last := collection.FirstSeq, collection.LastSeq
	if first != nil && *first < 0 {
		return viewValidationError("collection.first_seq", "must be non-negative")
	}
	if last != nil && (*last < 0 || (first != nil && *last < *first)) {
		return viewValidationError("collection.last_seq", "must be non-negative and at least first_seq")
	}
	return nil
}

func validateViewCollectionRevision(session *viewSession, collection *ViewCollection) error {
	if collection == nil {
		return nil
	}
	if !session.collection {
		return viewValidationError("collection", "client did not declare the collection capability")
	}
	if collection.From != session.currentRevision {
		return errors.Join(
			ErrViewRevisionMismatch,
			viewValidationError("collection.from", "expected current revision %q", session.currentRevision),
		)
	}
	return nil
}

func cloneViewCollection(collection ViewCollection) *ViewCollection {
	cloned := collection
	cloned.Items = make([]json.RawMessage, len(collection.Items))
	for index, item := range collection.Items {
		cloned.Items[index] = bytes.Clone(item)
	}
	if collection.FirstSeq != nil {
		cloned.FirstSeq = new(*collection.FirstSeq)
	}
	if collection.LastSeq != nil {
		cloned.LastSeq = new(*collection.LastSeq)
	}
	return &cloned
}
