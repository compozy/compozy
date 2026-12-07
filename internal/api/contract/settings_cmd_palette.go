package contract

type UpdateSettingsCmdPaletteRequest struct {
	FallbackAgentEnabled *bool              `json:"fallback_agent_enabled,omitzero"`
	Personalization      *bool              `json:"personalization,omitzero"`
	Aliases              *map[string]string `json:"aliases,omitzero"`
	ExpectedRevision     string             `json:"expected_revision,omitempty"`
}

type SettingsCmdPaletteResponse struct {
	SettingsLayeredSectionResponseMetaPayload
	FallbackAgentEnabled bool              `json:"fallback_agent_enabled"`
	Personalization      bool              `json:"personalization"`
	Aliases              map[string]string `json:"aliases"`
}
