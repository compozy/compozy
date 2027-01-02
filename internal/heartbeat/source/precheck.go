package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

type PrecheckReader struct {
	ProfileID  string
	Scripts    *ScriptRunner
	Extensions ExtensionPoller
	Get        func(*http.Request, string) (*http.Response, error)
	CallMCP    func(context.Context, string, jsontext.Value) (jsontext.Value, error)
}

type scriptParams struct {
	Script         string         `json:"script"`
	ApprovedDigest string         `json:"approved_digest"`
	Params         jsontext.Value `json:"params,omitempty"`
}

type fileParams struct {
	Path string `json:"path"`
}

type httpParams struct {
	URL      string           `json:"url"`
	Pointer  jsontext.Pointer `json:"pointer,omitempty"`
	VaultRef string           `json:"vault_ref,omitempty"`
}

type mcpParams struct {
	ToolID    string         `json:"tool_id"`
	Arguments jsontext.Value `json:"arguments"`
	ReadOnly  bool           `json:"read_only"`
}

const (
	precheckUnavailable   = "source_kind_unavailable"
	precheckInvalidParams = "source_params_invalid"
)

var approvalDigest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func ValidatePrecheck(kind string, with jsontext.Value) error {
	_, err := parsePrecheck(kind, with)
	return err
}

func parsePrecheck(kind string, with jsontext.Value) (any, error) {
	if len(with) == 0 {
		with = jsontext.Value("{}")
	}
	if len(with) > 4096 || with.Kind() != jsontext.KindBeginObject || !with.IsValid() {
		return nil, invalidPrecheck()
	}
	switch kind {
	case "file":
		var p fileParams
		if !decodePrecheck(with, &p) || !validPattern(p.Path) {
			return nil, invalidPrecheck()
		}
		return p, nil
	case "http":
		var p httpParams
		if !decodePrecheck(with, &p) || !p.valid() {
			return nil, invalidPrecheck()
		}
		return p, nil
	case "script":
		return parseScriptParams(with)
	case "mcp":
		return parseMCPParams(with)
	default:
		if !kindPattern.MatchString(kind) {
			return nil, invalidPrecheck()
		}
		return nil, nil
	}
}

func decodePrecheck(with jsontext.Value, dst any) bool {
	return json.Unmarshal(with, dst, json.RejectUnknownMembers(true)) == nil
}

func invalidPrecheck() error { return Failure(precheckInvalidParams, "invalid precheck parameters") }

func (p httpParams) valid() bool {
	u, err := url.Parse(p.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	return p.Pointer.IsValid() && (p.VaultRef == "" || strings.HasPrefix(p.VaultRef, "vault:automation/"))
}

func parseScriptParams(with jsontext.Value) (scriptParams, error) {
	var p scriptParams
	if !decodePrecheck(with, &p) || !ValidScript(p.Script) ||
		len(p.Params) > 0 && p.Params.Kind() != jsontext.KindBeginObject {
		return p, invalidPrecheck()
	}
	if !approvalDigest.MatchString(p.ApprovedDigest) {
		return p, approvalRequired()
	}
	return p, nil
}

func parseMCPParams(with jsontext.Value) (mcpParams, error) {
	var p mcpParams
	if !decodePrecheck(with, &p) || !strings.HasPrefix(p.ToolID, "mcp__") ||
		p.Arguments.Kind() != jsontext.KindBeginObject {
		return p, invalidPrecheck()
	}
	if !p.ReadOnly {
		return p, approvalRequired()
	}
	return p, nil
}

func approvalRequired() error {
	return Failure("precheck_not_approved", "the operator must approve this precheck")
}

func (r *PrecheckReader) Read(ctx context.Context, req Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if req.Limits.MaxItems <= 0 || req.Limits.MaxOutputBytes <= 0 || req.Limits.MaxStateBytes <= 0 {
		return Result{}, Failure(precheckInvalidParams, "set positive source limits")
	}
	if len(req.State) > req.Limits.MaxStateBytes {
		return Result{}, stateLimit()
	}
	params, err := parsePrecheck(req.Kind, req.Params)
	if err != nil {
		return Result{}, err
	}
	result, err := r.read(ctx, req, params)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := ValidateResult(result, req.Limits); err != nil {
		return Result{}, err
	}
	if budget := req.Limits.MaxSummaryBytes; budget > 0 {
		for i := range result.Items {
			item := &result.Items[i]
			item.Summary = boundUTF8(item.Summary, budget)
			budget -= len(item.Summary)
		}
	}
	return result, nil
}

func (r *PrecheckReader) read(ctx context.Context, req Request, params any) (Result, error) {
	switch p := params.(type) {
	case fileParams:
		return readFiles(ctx, req, p.Path)
	case scriptParams:
		return r.readScript(ctx, req, p)
	case httpParams:
		return r.readHTTP(ctx, req, p)
	case mcpParams:
		return r.readMCP(ctx, req, p)
	default:
		if r.Extensions == nil {
			return Result{}, Failure(precheckUnavailable, "the extension reader is unavailable")
		}
		scope := CatalogScope{ProfileID: r.ProfileID, WorkspaceID: req.Workspace.ID}
		return r.Extensions.PollSource(ctx, scope, req.Kind, req)
	}
}

func (r *PrecheckReader) readScript(ctx context.Context, req Request, p scriptParams) (Result, error) {
	runner := r.Scripts
	if runner == nil || !runner.ScriptsEnabled {
		return Result{}, Failure("source_scripts_disabled", "scripts are disabled")
	}
	if req.Workspace.ID == "" || req.Workspace.RootDir == "" {
		return Result{}, projectRequired()
	}
	dir, folder := runner.DefinitionDir, "sources"
	if runner.Agent == "" {
		dir, folder = req.Workspace.RootDir, filepath.Join(".compozy", "automation", "prechecks")
	} else if dir == "" {
		return Result{}, Failure("source_script_invalid", "the agent has no definition directory")
	}
	data, digest, err := readScript(dir, folder, p.Script, true)
	if err != nil {
		return Result{}, err
	}
	if digest != p.ApprovedDigest {
		return Result{}, approvalRequired()
	}
	req.Params = p.Params
	ref := Ref{ID: req.SourceID, Script: p.Script, With: p.Params}
	return runner.runScript(ctx, ref, req, data)
}

func projectRequired() error {
	return Failure(precheckInvalidParams, "this precheck requires a project")
}

func (r *PrecheckReader) readMCP(ctx context.Context, req Request, p mcpParams) (Result, error) {
	if r.CallMCP == nil {
		return Result{}, Failure(precheckUnavailable, "the MCP reader is unavailable")
	}
	value, err := r.CallMCP(ctx, p.ToolID, p.Arguments)
	if err != nil {
		return Result{}, err
	}
	if len(value) > req.Limits.MaxOutputBytes {
		return Result{}, outputLimit()
	}
	if !value.IsValid() {
		return Result{}, Failure("source_output_invalid", "the MCP result is invalid")
	}
	if err := value.Compact(); err != nil {
		return Result{}, err
	}
	var last responseState
	if err := readState(req.State, &last); err != nil {
		return Result{}, err
	}
	return responseResult("MCP result", value, last, responseState{})
}

func readState(raw jsontext.Value, dst any) error {
	if len(raw) > 0 && json.Unmarshal(raw, dst, json.RejectUnknownMembers(true)) != nil {
		return Failure("source_output_invalid", "invalid precheck state")
	}
	return nil
}

func stateLimit() error {
	return Failure("source_state_too_large", "source state exceeds limit")
}

func outputLimit() error {
	return Failure("source_output_too_large", "the response exceeds the output limit")
}

func precheckDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
