package cli

func terminalConfigSetPathKinds() map[string]configSetValueKind {
	return map[string]configSetValueKind{
		"terminal.save_output":                       configSetBool,
		"terminal.relaunch":                          configSetBool,
		"terminal.default_shell":                     configSetString,
		"terminal.shell_integration":                 configSetBool,
		"terminal.scrollback_bytes":                  configSetInt,
		"terminal.detached_ttl":                      configSetDuration,
		"terminal.exit_retention":                    configSetDuration,
		"terminal.agent_idle_ttl":                    configSetDuration,
		"terminal.recording":                         configSetBool,
		"terminal.recording_retention_days":          configSetInt,
		"terminal.max_per_workspace":                 configSetInt,
		"terminal.max_per_daemon":                    configSetInt,
		"terminal.max_subscribers":                   configSetInt,
		"terminal.appearance.cursor_style":           configSetString,
		"terminal.appearance.cursor_blink":           configSetBool,
		"terminal.appearance.scrollback_lines":       configSetInt,
		"terminal.appearance.minimum_contrast_ratio": configSetFloat,
	}
}
