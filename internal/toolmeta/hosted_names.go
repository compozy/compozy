package toolmeta

import (
	"maps"
	"strings"
)

const codexHostedDisplayName = "compozy_hosted_tools"

type HostedServerRef struct {
	ServerName string
	Transport  string
	SourceKey  string
	WireMap    map[string]string
}

// HostedServerSet retains a snapshot for events that arrive after a reload.
type HostedServerSet struct {
	servers map[string]HostedServerRef
}

func NewHostedServerSet(servers []HostedServerRef) HostedServerSet {
	set := HostedServerSet{servers: make(map[string]HostedServerRef, len(servers))}
	for _, server := range servers {
		if server.ServerName == "" || server.ServerName == codexHostedDisplayName {
			continue
		}
		server.WireMap = maps.Clone(server.WireMap)
		set.servers[server.ServerName] = server
	}
	return set
}

func (s HostedServerSet) Has(server string) bool {
	_, ok := s.servers[server]
	return ok
}

func (s HostedServerSet) Lookup(server string) (HostedServerRef, bool) {
	ref, ok := s.servers[server]
	ref.WireMap = maps.Clone(ref.WireMap)
	return ref, ok
}

// ResolveWire uses the authenticated server and the exact wire name, including encoded names.
func (s HostedServerSet) ResolveWire(server, wire string) (string, bool) {
	id := s.servers[server].WireMap[wire]
	if wire == "" || id == "" || (server != HostedServerName && id == "compozy__tool_call") {
		return "", false
	}
	return id, true
}

func ResolveHostedToolName(name string, set HostedServerSet) (string, bool) {
	name = strings.TrimSpace(name)
	history := len(set.servers) == 0
	if history {
		if wire, ok := strings.CutPrefix(name, "mcp__"+codexHostedDisplayName+"__"); ok {
			return wire, wire != ""
		}
	}
	if history || set.Has(HostedServerName) {
		if wire, ok := builtinHostedWire(name); ok {
			return wire, true
		}
	}
	server, wire, ok := SplitHostedToolName(name)
	if !ok {
		return "", false
	}
	return set.ResolveWire(server, wire)
}

func builtinHostedWire(name string) (string, bool) {
	if wire := NormalizeHostedToolName(name); wire != name {
		return wire, wire != ""
	}
	wire, ok := strings.CutPrefix(name, HostedServerName+"-")
	return wire, ok && wire != ""
}

// SplitHostedToolName preserves the exact server and tool pair for live wire lookup.
func SplitHostedToolName(name string) (server, wire string, ok bool) {
	rest, prefixed := strings.CutPrefix(name, "mcp__")
	if !prefixed {
		wire, ok = builtinHostedWire(name)
		return HostedServerName, wire, ok
	}
	server, wire, ok = strings.Cut(rest, "__")
	return server, wire, ok && server != "" && wire != "" && server != codexHostedDisplayName
}
