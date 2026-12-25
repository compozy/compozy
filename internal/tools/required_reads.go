package tools

import "strings"

// RequiredReadSpec describes one read. Only an explicit false permits partial coverage.
type RequiredReadSpec struct {
	ID              string            `json:"id"                         toml:"id"`
	Tool            string            `json:"tool"                       toml:"tool"`
	ExpectedArgs    map[string]string `json:"expected_args,omitempty"    toml:"expected_args,omitempty"`
	RequireComplete *bool             `json:"require_complete,omitempty" toml:"require_complete,omitempty"`
}

func (r RequiredReadSpec) ValidSelector() bool {
	id := r.Tool
	if strings.HasPrefix(id, "mcp__") && strings.HasSuffix(id, "__*") {
		id = strings.TrimSuffix(id, "*") + "x"
	}
	parts, err := ToolID(id).Segments()
	if err != nil {
		return false
	}
	return len(parts) == 2 && parts[0] == "compozy" || len(parts) == 3 && parts[0] == "mcp"
}

func (r RequiredReadSpec) MatchesTool(id string) bool {
	prefix, wildcard := strings.CutSuffix(r.Tool, "*")
	return r.Tool == id || wildcard && strings.HasPrefix(id, prefix)
}
