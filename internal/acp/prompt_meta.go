package acp

import (
	"fmt"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
)

const (
	// PromptTurnSourceUser identifies a daemon prompt that originated from the
	// user-facing prompt surfaces.
	PromptTurnSourceUser = "user"
	// PromptTurnSourceSynthetic identifies a daemon-owned prompt turn injected by
	// internal runtime code.
	PromptTurnSourceSynthetic = "synthetic"
)

// PromptMeta carries structured, transport-stable metadata for one ACP prompt.
type PromptMeta struct {
	Origin     *PromptOriginMeta    `json:"origin,omitempty"`
	TurnSource string               `json:"turn_source,omitempty"`
	Synthetic  *PromptSyntheticMeta `json:"synthetic,omitempty"`
	Judge      *PromptJudgeMeta     `json:"judge,omitempty"`
	System     *PromptSystemMeta    `json:"system,omitempty"`
}

// PromptSystemMeta captures daemon-owned prompt delivery metadata.
type PromptSystemMeta struct {
	PromptDelivery string `json:"prompt_delivery,omitempty"`
}

// Normalize returns a trimmed copy of the prompt metadata.
func (m PromptMeta) Normalize() PromptMeta {
	normalized := PromptMeta{
		TurnSource: strings.TrimSpace(m.TurnSource),
		Origin:     ClonePromptOriginMeta(m.Origin),
	}
	if m.Synthetic != nil {
		synthetic := m.Synthetic.Normalize()
		if !synthetic.IsZero() {
			normalized.Synthetic = &synthetic
		}
	}
	if m.Judge != nil {
		judge := m.Judge.Normalize()
		if !judge.IsZero() {
			normalized.Judge = &judge
		}
	}
	if m.System != nil {
		system := m.System.Normalize()
		if !system.IsZero() {
			normalized.System = &system
		}
	}
	return normalized
}

// IsZero reports whether the prompt metadata carries any fields.
func (m PromptMeta) IsZero() bool {
	normalized := m.Normalize()
	return normalized.TurnSource == "" &&
		normalized.Synthetic == nil &&
		normalized.Judge == nil &&
		normalized.System == nil && normalized.Origin == nil
}

// ToMap converts normalized prompt metadata to the ACP SDK extensibility map.
func (m PromptMeta) ToMap() (acpsdk.Meta, error) {
	return m.Normalize().sdkMeta()
}

func (m PromptMeta) sdkMeta() (acpsdk.Meta, error) {
	fields := make(map[string]any, 5)
	if m.Origin != nil {
		fields["origin"] = m.Origin.DisplayOrigin()
	}
	if m.TurnSource != "" {
		fields["turn_source"] = m.TurnSource
	}
	if m.Synthetic != nil {
		fields["synthetic"] = m.Synthetic
	}
	if m.Judge != nil {
		fields["judge"] = m.Judge
	}
	if m.System != nil {
		fields["system"] = m.System
	}
	return acpsdk.NewMeta(fields)
}

// Validate ensures the metadata shape is internally consistent.
func (m PromptMeta) Validate() error {
	return m.Normalize().validateNormalized()
}

func (m PromptMeta) validateNormalized() error {
	if m.System != nil {
		if err := m.System.Validate(); err != nil {
			return err
		}
	}
	if m.Judge != nil {
		if err := m.Judge.Validate(); err != nil {
			return err
		}
	}
	if m.Origin != nil {
		if err := m.Origin.Validate(); err != nil {
			return err
		}
		if m.TurnSource == PromptTurnSourceSynthetic {
			return invalidPromptMetadata("acp: synthetic prompt cannot include origin")
		}
	}
	switch m.TurnSource {
	case "", PromptTurnSourceUser:
		if m.Synthetic != nil {
			return invalidPromptMetadata("acp: user prompt metadata cannot include synthetic fields")
		}
		return nil
	case PromptTurnSourceSynthetic:
		if m.Judge != nil {
			return invalidPromptMetadata("acp: synthetic prompt metadata cannot include judge fields")
		}
		if m.Synthetic == nil {
			return invalidPromptMetadata("acp: synthetic prompt metadata requires synthetic fields")
		}
		return m.Synthetic.Validate()
	default:
		return invalidPromptMetadata(fmt.Sprintf("acp: invalid prompt turn source %q", m.TurnSource))
	}
}

// Normalize returns a trimmed copy of the system metadata.
func (m PromptSystemMeta) Normalize() PromptSystemMeta {
	return PromptSystemMeta{
		PromptDelivery: strings.TrimSpace(m.PromptDelivery),
	}
}

// IsZero reports whether the system metadata carries any fields.
func (m PromptSystemMeta) IsZero() bool {
	normalized := m.Normalize()
	return normalized == (PromptSystemMeta{})
}

// Validate ensures the system metadata shape is internally consistent.
func (m PromptSystemMeta) Validate() error {
	normalized := m.Normalize()
	switch SystemPromptDeliveryMode(normalized.PromptDelivery) {
	case "", SystemPromptDeliveryFirstTurnPrefix, SystemPromptDeliveryNative:
		return nil
	default:
		return invalidPromptMetadata(fmt.Sprintf("acp: invalid system prompt delivery %q", normalized.PromptDelivery))
	}
}
