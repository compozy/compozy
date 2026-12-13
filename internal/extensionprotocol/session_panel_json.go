package protocol

import "encoding/json"

// MarshalJSON keeps epoch zero explicit for lane spans while preserving legacy block encoding.
func (b *PanelBlock) MarshalJSON() ([]byte, error) {
	type wireBlock PanelBlock
	if b.Type != "lanes" || len(b.Spans) == 0 {
		return json.Marshal((*wireBlock)(b))
	}
	type laneSpan struct {
		*PanelSpan
		From int64 `json:"from"`
	}
	spans := make([]laneSpan, len(b.Spans))
	for i := range b.Spans {
		spans[i] = laneSpan{PanelSpan: &b.Spans[i], From: b.Spans[i].From}
	}
	return json.Marshal(struct {
		*wireBlock
		Spans []laneSpan `json:"spans"`
	}{wireBlock: (*wireBlock)(b), Spans: spans})
}
