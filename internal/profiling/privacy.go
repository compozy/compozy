package profiling

import (
	"bytes"
	"errors"
	"io"

	"github.com/google/pprof/profile"
)

// pprof includes executable mappings and source paths even without custom labels.
// Rebuild its string table before the profile reaches disk or an exporter.
func writeProfile(dst io.Writer, export bool, collect func(io.Writer) error) error {
	var raw bytes.Buffer
	if err := collect(&raw); err != nil {
		return err
	}
	return sanitizeProfile(dst, raw.Bytes(), export)
}

func sanitizeProfile(dst io.Writer, data []byte, export bool) error {
	p, err := profile.ParseData(data)
	if err != nil {
		return errors.New("profiling: cannot decode runtime profile")
	}
	for _, m := range p.Mapping {
		m.File = ""
		m.BuildID = ""
		m.HasFilenames = false
	}
	for _, f := range p.Function {
		f.Filename = ""
	}
	for _, sample := range p.Sample {
		sample.NumLabel = nil
		sample.NumUnit = nil
		for key, values := range sample.Label {
			if key == "operation" && len(values) == 1 && fixedOperation(values[0]) {
				continue
			}
			if !export {
				switch key {
				case "route", "session_id", "tool", "provider":
					continue
				}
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
