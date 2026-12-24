package protocol

// PanelPresentation selects a host layout for a whole panel tree.
type PanelPresentation string

// PanelPresentationTeam draws a panel as a team of members, tasks and messages.
const PanelPresentationTeam PanelPresentation = "team"

// PanelPresentationValues lists the presentations that this host accepts.
func PanelPresentationValues() []string {
	return []string{string(PanelPresentationTeam)}
}

// PanelPart is the content that a host reads on demand with a part value of a block, row or item.
type PanelPart struct {
	Ref    string `json:"ref"`
	Cursor string `json:"cursor,omitempty"`
	Kind   string `json:"kind,omitempty"`
	// Blocks, Text and Media hold the content. A kind uses one of them.
	Blocks []PanelBlock `json:"blocks,omitempty"`
	Text   string       `json:"text,omitempty"`
	Media  []PanelMedia `json:"media,omitempty"`
	// Total is the size of the full text in bytes.
	Total int64 `json:"total,omitzero"`
	// Next is the cursor of the next chunk. It is absent in the last chunk.
	Next  string          `json:"next,omitempty"`
	Error *PanelPartError `json:"error,omitempty"`
}

// PanelPartError tells why a program could not answer a part in the live view.
type PanelPartError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// PanelCause tells why a member stopped or cannot continue. Until is an RFC 3339 time.
type PanelCause struct {
	Code   string `json:"code"`
	Until  string `json:"until,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// PanelReceipt tells what one reader did with a message.
type PanelReceipt struct {
	Name  string      `json:"name"`
	State string      `json:"state"`
	Cause *PanelCause `json:"cause,omitempty"`
}
