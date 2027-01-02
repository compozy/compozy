//go:build mage

package main

func appendRuntimeDomainImportBoundaries(forbidden []directImportBoundary) []directImportBoundary {
	for _, target := range []string{
		"internal/daemon", "internal/api/httpapi", "internal/api/udsapi", "internal/api/core",
		"internal/api/contract", "internal/cli", "internal/tools", "internal/acp", "internal/session",
	} {
		forbidden = append(forbidden,
			directImportBoundary{"internal/agentoutput", target},
			directImportBoundary{"internal/instancemove", target},
			directImportBoundary{"internal/terminal", target},
			directImportBoundary{"internal/nativeapps", target},
			directImportBoundary{"internal/browser", target},
		)
	}
	for _, target := range []string{
		"internal/terminal", "internal/hooks", "internal/vault", "internal/sessionprocess",
		"internal/attachments", "internal/loop",
	} {
		forbidden = append(forbidden, directImportBoundary{"internal/browser", target})
	}
	for _, target := range []string{
		"internal/daemon", "internal/api/core", "internal/api/httpapi", "internal/api/udsapi",
		"internal/cli", "internal/session", "internal/acp", "internal/providerusage",
		"internal/providers", "internal/store", "internal/vault",
	} {
		forbidden = append(forbidden, directImportBoundary{"internal/providerproxy/agybridge", target})
	}
	forbidden = append(forbidden, directImportBoundary{"internal/nativeapps", "internal/store"})
	for _, target := range []string{
		"internal/daemon", "internal/session", "internal/api/contract", "internal/api/core",
		"internal/api/httpapi", "internal/api/udsapi", "internal/cli", "internal/store/globaldb",
	} {
		forbidden = append(forbidden, directImportBoundary{"internal/firsttask", target},
			directImportBoundary{"internal/agentimport", target})
	}
	return append(
		forbidden,
		directImportBoundary{"internal/agentoutput", "internal/store"},
		directImportBoundary{"internal/agentoutput", "internal/store/globaldb"},
	)
}
