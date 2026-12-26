package store

import "encoding/json"

// ContentValue returns an isolated copy of the event payload.
func (s EventSummary) ContentValue() json.RawMessage {
	if s.EventSummaryContentState == nil {
		return nil
	}
	return append(json.RawMessage(nil), s.Content...)
}

// SetContent replaces the event payload with an isolated copy.
func (s *EventSummary) SetContent(content json.RawMessage) {
	s.SetActivityContent(content, s.ActivityMaxBytes())
}

// ActivityMaxBytes is the write limit for optional summaries. Required rows have no limit.
func (s EventSummary) ActivityMaxBytes() int64 {
	if s.EventSummaryContentState == nil {
		return 0
	}
	return s.activityMaxBytes
}

// SetActivityContent keeps the limit with the optional payload, even for an empty event.
// Redaction can replace the content later without changing the limit.
func (s *EventSummary) SetActivityContent(content json.RawMessage, maxBytes int64) {
	if len(content) == 0 && maxBytes <= 0 {
		s.EventSummaryContentState = nil
		return
	}
	s.EventSummaryContentState = &EventSummaryContentState{
		Content:          append(json.RawMessage(nil), content...),
		activityMaxBytes: maxBytes,
	}
}
