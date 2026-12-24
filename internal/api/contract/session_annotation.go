package contract

import "github.com/compozy/compozy/internal/store"

// SessionAnnotationPayload exposes the extension owner and group membership of a session.
type SessionAnnotationPayload struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Fold      bool   `json:"fold"`
	// Outcome is the end of the group on its lead. It has one of the store.SessionAnnotationOutcome values.
	Outcome string `json:"outcome,omitempty"`
	// Left counts the open items that the group left for the operator.
	Left int `json:"left,omitempty"`
}

// SessionAnnotatedPayload counts visible descendants with the same namespace and key.
type SessionAnnotatedPayload struct {
	Total    int `json:"total"`
	Working  int `json:"working"`
	Waiting  int `json:"waiting"`
	NeedsYou int `json:"needs_you"`
}

func SessionAnnotationPayloadFromStore(annotation *store.SessionAnnotation) *SessionAnnotationPayload {
	if annotation == nil {
		return nil
	}
	return new(SessionAnnotationPayload(*annotation))
}

func SessionAnnotatedPayloadFromStore(counts *store.SessionBoardCounts) *SessionAnnotatedPayload {
	if counts == nil {
		return nil
	}
	return &SessionAnnotatedPayload{
		Total: counts.Total(), Working: counts.Working, Waiting: counts.Waiting, NeedsYou: counts.NeedsYou,
	}
}
