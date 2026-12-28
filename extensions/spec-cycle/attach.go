package speccycle

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type attachInput struct {
	SpecDir string `json:"spec_dir"`
}

type attachment struct {
	Session   string `json:"session_id"`
	Workspace string `json:"workspace_id"`
	Root      string `json:"workspace_root"`
	SpecDir   string `json:"spec_dir"`
}

func (p *provider) attachTool(ctx context.Context, req sdk.ToolRequest[attachInput]) (sdk.ToolResult, error) {
	if req.TrustedWorkspace == nil || req.TrustedWorkspace.ID == "" || req.SessionID == "" || req.InvocationID == "" {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError("A workspace session is required", nil)
	}
	binding, err := p.attach(ctx, req.Host, *req.TrustedWorkspace, req.SessionID, req.InvocationID, req.Input.SpecDir)
	if err != nil {
		return sdk.EmptyResult(), err
	}
	return sdk.StructuredResult(binding)
}

func (p *provider) attach(
	ctx context.Context, host hostAPI, workspace sdk.ExtensionToolWorkspaceScope, session, invocation, specDir string,
) (attachment, error) {
	var status contracts.SessionStatus
	target := contracts.SessionTargetParams{WorkspaceID: workspace.ID, SessionID: session}
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target, &status); err != nil {
		return attachment{}, fmt.Errorf("read session status for attachment: %w", err)
	}
	// The trusted root of a worktree session is its checkout. Specs stay under the workspace root.
	root, dir, err := resolveSpecDirectory(ctx, cmp.Or(status.Workspace, workspace.Root), specDir)
	if err != nil {
		return attachment{}, err
	}
	kind := map[string]string{
		"spec_conductor":   leadKind,
		"code_implementer": builderRole,
		"reviewer":         reviewerRole,
	}[status.Agent]
	if kind == "" {
		return attachment{}, sdk.NewInvalidParamsError("A spec-cycle agent session is required", nil)
	}

	p.attachMu.Lock()
	defer p.attachMu.Unlock()
	binding := attachment{Session: session, Workspace: workspace.ID, Root: root, SpecDir: dir}
	// The invocation authorizes annotating the caller only. Child sessions attach themselves.
	existing, err := findAnnotation(ctx, host, workspace.ID, session)
	if err != nil {
		return attachment{}, err
	}
	if existing != nil && existing.Kind != kind {
		return attachment{}, sdk.NewInvalidParamsError("The session already has a different spec-cycle role", nil)
	}
	if err := p.saveAttachment(ctx, binding); err != nil {
		return attachment{}, err
	}
	if existing != nil {
		p.bindingChanged(binding)
		return binding, nil
	}
	params := contracts.SessionsAnnotateParams{
		InvocationID: invocation,
		Annotation: &contracts.SessionAnnotationPayload{
			Namespace: Name, Key: session, Kind: kind, Name: status.Agent,
		},
	}
	if err := host.Request(
		ctx,
		sdk.HostAPIMethodSessionsAnnotate,
		params,
		&contracts.SessionsAnnotateResult{},
	); err != nil {
		return attachment{}, fmt.Errorf("annotate attached session: %w", err)
	}
	p.bindingChanged(binding)
	return binding, nil
}

func resolveSpecDirectory(ctx context.Context, root, dir string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(dir) {
		return "", "", sdk.NewInvalidParamsError("Use an absolute spec directory in the workspace", nil)
	}
	resolvedRoot, resolvedDir, err := fileutil.ResolveExistingPathWithinRoot(root, dir)
	if err != nil {
		return "", "", sdk.NewInvalidParamsError("Use an existing spec directory in the workspace", nil)
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	info, err := os.Stat(resolvedDir)
	if err != nil || !info.IsDir() {
		return "", "", sdk.NewInvalidParamsError("The spec path must be a directory", nil)
	}
	return resolvedRoot, resolvedDir, nil
}

func (p *provider) attachmentPath(workspace, session string) string {
	key := sha256.Sum256([]byte(p.profile + "\x00" + workspace + "\x00" + session))
	return filepath.Join(p.dataRoot, "spec-cycle-attachments", fmt.Sprintf("%x.json", key))
}

func (p *provider) loadAttachment(ctx context.Context, workspace, session string) (attachment, error) {
	var binding attachment
	if err := ctx.Err(); err != nil {
		return binding, err
	}
	data, err := fileutil.ReadPrivateFile(p.attachmentPath(workspace, session))
	if err != nil {
		return binding, fmt.Errorf("read spec-cycle attachment: %w", err)
	}
	if err := json.Unmarshal(data, &binding); err != nil {
		return binding, fmt.Errorf("decode spec-cycle attachment: %w", err)
	}
	if binding.Workspace != workspace || binding.Session != session {
		return attachment{}, errors.New("spec-cycle attachment scope does not match")
	}
	return binding, nil
}

func (p *provider) saveAttachment(ctx context.Context, binding attachment) error {
	existing, err := p.loadAttachment(ctx, binding.Workspace, binding.Session)
	if err == nil && existing == binding {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Persist before publishing activation so Open can read the attachment immediately.
	// A retry reuses the record if the host did not acknowledge annotation.
	data, err := json.Marshal(binding)
	if err != nil {
		return fmt.Errorf("encode spec-cycle attachment: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := p.attachmentPath(binding.Workspace, binding.Session)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create spec-cycle attachment directory: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fileutil.AtomicWritePrivateFile(path, data); err != nil {
		return fmt.Errorf("write spec-cycle attachment: %w", err)
	}
	return nil
}

func findAnnotation(
	ctx context.Context,
	host hostAPI,
	workspace, session string,
) (*contracts.SessionAnnotationPayload, error) {
	params := contracts.SessionsListParams{
		Workspace: workspace, Archive: "include",
		Annotation: &contracts.SessionAnnotationFilter{Namespace: Name, Key: session}, Limit: 1,
	}
	var result contracts.SessionsAnnotatedListResult
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsList, params, &result); err != nil {
		return nil, fmt.Errorf("look up session annotation: %w", err)
	}
	for _, row := range result.Sessions {
		if row.ID == session && row.Annotation.Namespace == Name {
			return &row.Annotation, nil
		}
	}
	return nil, nil
}
