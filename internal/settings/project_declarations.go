package settings

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/config"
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

type projectOperatorKey struct{}

// WithProjectOperator marks a request after the transport verifies the operator.
func WithProjectOperator(ctx context.Context) context.Context {
	return context.WithValue(ctx, projectOperatorKey{}, true)
}

type ProjectAgentRecorder interface {
	RecordProjectAgentWrite(ctx context.Context, workspaceID, profileName string, before *config.AgentDef, after config.AgentDef) error
}
