package update

// ApplyStatus is the settings/app request acceptance vocabulary.
type ApplyStatus string

const (
	ApplyStatusAccepted ApplyStatus = "accepted"
	ApplyStatusBlocked  ApplyStatus = "blocked"
	ApplyStatusFailed   ApplyStatus = "failed"
)
