package config

func automationToolPathKinds() map[string]ValueKind {
	return map[string]ValueKind{
		"automation.enabled":                     ConfigValueBool,
		"automation.timezone":                    ConfigValueString,
		"automation.prechecks.enabled":           ConfigValueBool,
		"automation.prechecks.timeout":           ConfigValueString,
		"automation.prechecks.min_interval":      ConfigValueString,
		"automation.prechecks.max_concurrent":    ConfigValueInt,
		"automation.prechecks.failure_threshold": ConfigValueInt,
		"automation.max_concurrent_jobs":         ConfigValueInt,
		"automation.suggestions.pending_cap":     ConfigValueInt,
	}
}
