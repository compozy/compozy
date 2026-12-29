package daemon

import compozyconfig "github.com/compozy/compozy/internal/config"

// currentConfig returns the configuration that is active now. Settings apply publishes a new
// snapshot instead of writing cfg, so readers need no lock. Callers must not change the snapshot.
func (s *bootState) currentConfig() *compozyconfig.Config {
	if active := s.activeCfg.Load(); active != nil {
		return active
	}
	return &s.cfg
}

func (s *bootState) hostedSchemaMaxBytes() int {
	return s.currentConfig().Tools.HostedMCP.SchemaMaxBytes
}
