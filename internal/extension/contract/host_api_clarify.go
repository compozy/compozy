package contract

import toolspkg "github.com/compozy/compozy/internal/tools"

// ClarifyAskParams carries daemon-issued invocation authority and extension-authored question data.
type ClarifyAskParams struct {
	Description        string                 `json:"description,omitempty"`
	Recommended        *int                   `json:"recommended,omitzero"`
	ChoiceDescriptions []string               `json:"choice_descriptions,omitempty"`
	Questions          []toolspkg.ClarifyItem `json:"questions,omitempty"`
	ChoicesOnly        bool                   `json:"choices_only,omitempty"`

	InvocationID string   `json:"invocation_id"`
	Question     string   `json:"question,omitempty"`
	Choices      []string `json:"choices,omitempty"`
	// Multiple marks the question as answered with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
}
