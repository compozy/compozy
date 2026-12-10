package contract

// ClarifyAskParams carries daemon-issued invocation authority and extension-authored question data.
type ClarifyAskParams struct {
	InvocationID string   `json:"invocation_id"`
	Question     string   `json:"question"`
	Choices      []string `json:"choices,omitempty"`
	// Multiple marks the question as answered with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
}
