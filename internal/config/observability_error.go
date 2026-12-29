package config

// ObservabilitySettingError is a fixed message that human output can translate.
type ObservabilitySettingError string

func (e ObservabilitySettingError) Error() string { return string(e) }
