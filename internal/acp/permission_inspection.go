package acp

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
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
		var input struct {
			URL    string `json:"url"`
			Method string `json:"method"`
			Prompt string `json:"prompt"`
		}
		return jsonv2.Unmarshal(raw, &input, jsonv2.RejectUnknownMembers(true)) == nil &&
			(input.Method == "" || strings.EqualFold(input.Method, "GET") || strings.EqualFold(input.Method, "HEAD")) &&
			outboundpolicy.PublicWebRead(ctx, input.URL)
	case acpsdk.ToolKindExecute:
		return p.inspectionCommand(ctx, raw)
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
	}
	if jsonv2.Unmarshal(raw, &input, jsonv2.RejectUnknownMembers(true)) != nil {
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
