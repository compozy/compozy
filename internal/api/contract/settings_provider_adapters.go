package contract

// SettingsProviderAdaptersPayload is the managed ACP adapter policy.
type SettingsProviderAdaptersPayload struct {
	AutoUpdate bool `json:"auto_update"`
}

type SettingsProviderAdaptersUpdateRequest struct {
	Config           SettingsProviderAdaptersPayload `json:"config"`
	ExpectedRevision string                          `json:"expected_revision,omitempty"`
}

type SettingsProviderAdaptersResponse struct {
	SettingsUserSectionResponseMetaPayload
	Config SettingsProviderAdaptersPayload `json:"config"`
}
