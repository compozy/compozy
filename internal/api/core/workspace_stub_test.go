package core

import (
	"context"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type workspaceGetterFunc func(context.Context, string) (workspacepkg.Workspace, error)

func (f workspaceGetterFunc) Get(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	return f(ctx, ref)
}

type workspaceServiceStub struct {
	get     workspaceGetterFunc
	resolve func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
	list    func(context.Context) ([]workspacepkg.Workspace, error)
}

func (s workspaceServiceStub) SetArchived(context.Context, string, bool) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceServiceStub) Register(context.Context, workspacepkg.RegisterOptions) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceServiceStub) Unregister(context.Context, string) error {
	return workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceServiceStub) Update(context.Context, string, workspacepkg.UpdateOptions) error {
	return workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceServiceStub) List(ctx context.Context) ([]workspacepkg.Workspace, error) {
	if s.list != nil {
		return s.list(ctx)
	}
	return nil, nil
}

func (s workspaceServiceStub) Get(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	return s.get(ctx, ref)
}

func (s workspaceServiceStub) ResolveRegistration(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	resolved, err := s.Resolve(ctx, ref)
	return resolved.Workspace, err
}

func (s workspaceServiceStub) Resolve(
	ctx context.Context,
	ref string,
) (workspacepkg.ResolvedWorkspace, error) {
	if s.resolve != nil {
		return s.resolve(ctx, ref)
	}
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceServiceStub) ResolveOrRegister(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}
