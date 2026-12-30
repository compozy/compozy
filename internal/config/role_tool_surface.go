package config

import "maps"

var roleMutableConfigKinds = map[string]ValueKind{
	"roles":                                ConfigValueTable,
	"roles.auto_title.enabled":             ConfigValueBool,
	"roles.auto_title.agent":               ConfigValueString,
	"roles.auto_title.provider":            ConfigValueString,
	"roles.auto_title.model":               ConfigValueString,
	"roles.auto_title.reasoning_effort":    ConfigValueString,
	"roles.auto_title.speed":               ConfigValueString,
	"roles.auto_title.acp_options":         ConfigValueACPOptions,
	"roles.background.enabled":             ConfigValueBool,
	"roles.background.provider":            ConfigValueString,
	"roles.background.model":               ConfigValueString,
	"roles.background.reasoning_effort":    ConfigValueString,
	"roles.action_review.enabled":          ConfigValueBool,
	"roles.action_review.provider":         ConfigValueString,
	"roles.action_review.model":            ConfigValueString,
	"roles.action_review.reasoning_effort": ConfigValueString,
}

// RoleMutableConfigKinds returns the config-owned role mutation registry.
func RoleMutableConfigKinds() map[string]ValueKind {
	return maps.Clone(roleMutableConfigKinds)
}
