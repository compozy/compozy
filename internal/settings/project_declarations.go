package settings

import (
	"context"
	"time"
)

type ProjectDeclaration struct {
	ID         string
	Kind       string
	Source     string
	Name       string
	Details    []ProjectDeclarationDetail
	Digest     string
	State      string
	Active     bool
	ApprovedAt time.Time
}

type ProjectDeclarationDetail struct{ Field, Value string }

type ProjectDeclarationError struct{ Code, Message string }

func (e *ProjectDeclarationError) Error() string { return e.Message }
func (e *ProjectDeclarationError) Unwrap() error {
	switch e.Code {
	case "project_declaration_not_found":
		return ErrNotFound
	case "project_declaration_operator_only":
		return ErrForbidden
	default:
		return ErrConflict
	}
}

type ProjectDeclarationService interface {
	ListProjectDeclarations(context.Context, string, string) ([]ProjectDeclaration, error)
	ApproveProjectDeclaration(context.Context, string, string, string, string) (ProjectDeclaration, error)
	RevokeProjectDeclaration(context.Context, string, string, string) (ProjectDeclaration, error)
}

func (s *service) ListProjectDeclarations(ctx context.Context, workspaceID, profileName string) ([]ProjectDeclaration, error) {
	return nil, ErrForbidden
}
func (s *service) ApproveProjectDeclaration(ctx context.Context, workspaceID, profileName, id, digest string) (ProjectDeclaration, error) {
	return ProjectDeclaration{}, ErrForbidden
}
func (s *service) RevokeProjectDeclaration(ctx context.Context, workspaceID, profileName, id string) (ProjectDeclaration, error) {
	return ProjectDeclaration{}, ErrForbidden
}
