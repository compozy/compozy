package heartbeat

import "context"

// SourceCase says which case an item that a dry run polled would join. An empty CaseID means a new
// case. Items with the same NewCase number would open one case together.
type SourceCase struct {
	SourceID string `json:"source_id"`
	ItemKey  string `json:"item_key"`
	CaseKey  string `json:"case_key,omitempty"`
	CaseID   string `json:"case_id,omitempty"`
	NewCase  int    `json:"new_case,omitempty"`
}

type sourceCaseReader interface {
	SourceCases(context.Context, string, []PolledSource) ([]SourceCase, error)
}

// sourceCases lets the author of a source check its grouping before a heartbeat runs a model. It writes nothing.
func (s *CheckService) sourceCases(ctx context.Context, instanceID string, batch PollBatch) ([]SourceCase, error) {
	reader, ok := s.store.(sourceCaseReader)
	if !ok || len(batch.Sources) == 0 {
		return nil, nil
	}
	return reader.SourceCases(ctx, instanceID, batch.Sources)
}
