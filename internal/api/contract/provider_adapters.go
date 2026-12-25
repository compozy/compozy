package contract

import "time"

// ProviderAdapterState is the condition of a managed ACP adapter.
type ProviderAdapterState string

const (
	ProviderAdapterStateNotInstalled    ProviderAdapterState = "not_installed"
	ProviderAdapterStateCurrent         ProviderAdapterState = "current"
	ProviderAdapterStateUpdateAvailable ProviderAdapterState = "update_available"
	ProviderAdapterStateInstalling      ProviderAdapterState = "installing"
	ProviderAdapterStateFailed          ProviderAdapterState = "failed"
	ProviderAdapterStateBlocked         ProviderAdapterState = "blocked"
)

// ProviderAdapterPayload describes the ACP adapter that CompozyOS installs and updates for a
// built-in provider. A provider with a custom command has no managed adapter.
type ProviderAdapterPayload struct {
	Package          string               `json:"package"`
	State            ProviderAdapterState `json:"state"`
	InstalledVersion string               `json:"installed_version,omitempty"`
	PreviousVersion  string               `json:"previous_version,omitempty"`
	AvailableVersion string               `json:"available_version,omitempty"`
	// BaselineVersion is the version that this CompozyOS release was tested with.
	BaselineVersion string `json:"baseline_version"`
	AutoUpdate      bool   `json:"auto_update"`
	// Held reports that a rollback keeps automatic updates away from the rejected version.
	Held        bool                         `json:"held"`
	LastCheckAt *time.Time                   `json:"last_check_at,omitempty"`
	LastError   *ProviderAdapterErrorPayload `json:"last_error,omitempty"`
	CanUpdate   bool                         `json:"can_update"`
	CanRollBack bool                         `json:"can_roll_back"`
}

// ProviderAdapterErrorPayload is the last problem of a managed adapter.
type ProviderAdapterErrorPayload struct {
	Version string    `json:"version,omitempty"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// ProviderAdapterResponse reports the adapter after an action.
type ProviderAdapterResponse struct {
	Provider string                 `json:"provider"`
	Adapter  ProviderAdapterPayload `json:"adapter"`
}
