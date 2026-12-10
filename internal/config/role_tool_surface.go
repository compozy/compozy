package config

import "maps"

var roleMutableConfigKinds = map[string]ValueKind{
	"roles":                             ConfigValueTable,
	"roles.auto_title.enabled":          ConfigValueBool,
	"roles.auto_title.agent":            ConfigValueString,
	"roles.auto_title.provider":         ConfigValueString,
	"roles.auto_title.model":            ConfigValueString,
	"roles.auto_title.reasoning_effort": ConfigValueString,
	"roles.auto_title.speed":            ConfigValueString,
	"roles.auto_title.acp_options":      ConfigValueACPOptions,
}

// RoleMutableConfigKinds returns the config-owned role mutation registry.
func RoleMutableConfigKinds() map[string]ValueKind {
	return maps.Clone(roleMutableConfigKinds)
}
