package acp

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"net/http"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/terminal"
)

func (p permissionPolicy) inspection(ctx context.Context, call *acpsdk.ToolCallUpdate) bool {
	if p.mode != compozyconfig.PermissionModeApproveEdits && p.mode != compozyconfig.PermissionModeAuto {
		return false
	}
	kind, _ := call.Kind.Value()
	raw, _ := call.RawInput.Value()
	switch kind {
	case acpsdk.ToolKindSearch:
		return true
	case acpsdk.ToolKindFetch:
		return inspectionFetch(ctx, raw)
	case acpsdk.ToolKindExecute:
		return p.inspectionCommand(ctx, raw)
	default:
		return false
	}
}

func inspectionFetch(ctx context.Context, raw json.RawMessage) bool {
	var input struct {
		URL    string `json:"url"`
		Method string `json:"method"`
		Prompt string `json:"prompt"`
		Query  string `json:"query"`
		Body   string `json:"body"`
		Data   string `json:"data"`
	}
	if jsonv2.Unmarshal(raw, &input, jsonv2.RejectUnknownMembers(true)) != nil ||
		input.Body != "" || input.Data != "" {
		return false
	}
	if input.URL == "" {
		return strings.TrimSpace(input.Query) != "" && input.Method == ""
	}
	switch strings.ToUpper(input.Method) {
	case "", http.MethodGet, http.MethodHead:
		return outboundpolicy.PublicWebRead(ctx, input.URL)
	default:
		return false
	}
}

func (p permissionPolicy) inspectionCommand(ctx context.Context, raw json.RawMessage) bool {
	var input struct {
		Command     json.RawMessage `json:"command"`
		Args        []string        `json:"args"`
		Cwd         string          `json:"cwd"`
		Description string          `json:"description"`
		Timeout     int64           `json:"timeout"`
		TimeoutMS   int64           `json:"timeout_ms"`
		Background  bool            `json:"run_in_background"`
	}
	if jsonv2.Unmarshal(raw, &input, jsonv2.RejectUnknownMembers(true)) != nil || input.Background {
		return false
	}
	cwd := p.root
	if input.Cwd != "" {
		resolved, err := p.resolvePath(input.Cwd)
		if err != nil {
			return false
		}
		cwd = resolved
	}
	var extra [][]string
	if p.inspectionPatterns != nil {
		extra = p.inspectionPatterns(ctx)
	}
	var command string
	var argv []string
	if jsonv2.Unmarshal(input.Command, &command) == nil {
		if len(input.Args) == 0 {
			match, _ := terminal.ClassifyInspection(command, cwd, p.roots, extra)
			return match
		}
		argv = append([]string{command}, input.Args...)
	} else if len(input.Args) != 0 || jsonv2.Unmarshal(input.Command, &argv) != nil {
		return false
	}
	match, _ := terminal.ClassifyInspectionArgv(argv, cwd, p.roots, extra)
	return match
}
