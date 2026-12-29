package profiling

import (
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/google/pprof/profile"
)

// Only background CPU samples leave the machine. Preserve module source names
// from -trimpath builds for symbolization and drop absolute development paths.
func sanitizeProfile(dst io.Writer, data []byte) error {
	p, err := profile.ParseData(data)
	if err != nil {
		return errors.New("profiling: cannot decode runtime profile")
	}
	for _, m := range p.Mapping {
		m.File = ""
		m.BuildID = ""
	}
	for _, f := range p.Function {
		// A module path has no colon or backslash, so these characters show a Windows path on any host.
		if !filepath.IsLocal(f.Filename) || strings.ContainsAny(f.Filename, `:\`) {
			f.Filename = ""
		}
	}
	for _, sample := range p.Sample {
		sample.NumLabel = nil
		sample.NumUnit = nil
		for key, values := range sample.Label {
			if key == "operation" && len(values) == 1 && fixedOperation(values[0]) {
				continue
			}
			delete(sample.Label, key)
		}
	}
	p.Comments = nil
	p.DocURL = ""
	return p.Write(dst)
}

func fixedOperation(name string) bool {
	switch name {
	case "acp", "hosted_mcp_projection", "session_turn", "runtime.memory", "models.refresh", "goal.outbox",
		"loop.effects", "loop.resources", "mcp.declarations", "agent.config", "spawn.sweep", "monitor.reconcile",
		"search.index", "db.write", "session.write", "session.wal", "session.wal.passive", "session.health",
		"telemetry.cleanup", "telemetry.outbox", "session.query.sweep", "profile.capture":
		return true
	}
	return false
}
