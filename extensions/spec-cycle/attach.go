package speccycle

import (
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
	root, dir, err := resolveSpecDirectory(workspace.Root, specDir)
	if err != nil {
		return attachment{}, err
	}
	var status contracts.SessionStatus
	target := contracts.SessionTargetParams{WorkspaceID: workspace.ID, SessionID: session}
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target, &status); err != nil {
		return attachment{}, err
	}
	role := map[string]string{
		"spec_conductor":   conductorRole,
		"code_implementer": builderRole,
		"reviewer":         reviewerRole,
	}[status.Agent]
	if role == "" {
		return attachment{}, sdk.NewInvalidParamsError("A spec-cycle agent session is required", nil)
	}

	p.attachMu.Lock()
	defer p.attachMu.Unlock()
	binding := attachment{Session: session, Workspace: workspace.ID, Root: root, SpecDir: dir}
	if role == conductorRole {
		if err := p.saveAttachment(binding); err != nil {
			return attachment{}, err
		}
	}

	// The invocation authorizes annotating the caller only. Child sessions attach themselves.
	existing, err := findAnnotation(ctx, host, workspace.ID, session)
	if err != nil || (existing != nil && existing.Kind == role) {
		return binding, err
	}
	if existing != nil {
		return attachment{}, sdk.NewInvalidParamsError("The session already has a different spec-cycle role", nil)
	}
	params := contracts.SessionsAnnotateParams{
		InvocationID: invocation,
		Annotation:   &contracts.SessionAnnotationPayload{Namespace: Name, Key: session, Kind: role},
	}
	if err := host.Request(
		ctx,
		sdk.HostAPIMethodSessionsAnnotate,
		params,
		&contracts.SessionsAnnotateResult{},
	); err != nil {
		return attachment{}, err
	}
	return binding, nil
}

func resolveSpecDirectory(root, dir string) (string, string, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(dir) {
		return "", "", sdk.NewInvalidParamsError("Use an absolute spec directory in the workspace", nil)
	}
	resolvedRoot, resolvedDir, err := fileutil.ResolveExistingPathWithinRoot(root, dir)
	if err != nil {
		return "", "", sdk.NewInvalidParamsError("Use an existing spec directory in the workspace", nil)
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

func (p *provider) loadAttachment(workspace, session string) (attachment, error) {
	var binding attachment
	data, err := fileutil.ReadPrivateFile(p.attachmentPath(workspace, session))
	if err != nil {
		return binding, err
	}
	if err := json.Unmarshal(data, &binding); err != nil {
		return binding, fmt.Errorf("decode spec-cycle attachment: %w", err)
	}
	if binding.Workspace != workspace || binding.Session != session {
		return attachment{}, errors.New("spec-cycle attachment scope does not match")
	}
	return binding, nil
}

func (p *provider) saveAttachment(binding attachment) error {
	existing, err := p.loadAttachment(binding.Workspace, binding.Session)
	switch {
	case err == nil && existing == binding:
		return nil
	case err == nil:
		return sdk.NewInvalidParamsError("This conductor is already attached to a different spec directory", nil)
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	// Persist before publishing activation so Open can read the attachment immediately.
	// A retry reuses the record if the host did not acknowledge annotation.
	data, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	path := p.attachmentPath(binding.Workspace, binding.Session)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fileutil.AtomicWritePrivateFile(path, data)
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
		return nil, err
	}
	for _, row := range result.Sessions {
		if row.ID == session && row.Annotation.Namespace == Name {
			return &row.Annotation, nil
		}
	}
	return nil, nil
}
