package settings

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
)

type ProjectDeclaration = config.ProjectDeclaration
type ProjectDeclarationDetail = config.ProjectDeclarationDetail

type ProjectConsentWriter interface {
	SavedProjectDeclaration(ctx context.Context, profileID, workspaceID, id string) (ProjectDeclaration, error)
	ChangeProjectConsent(ctx context.Context, profileID, workspaceID string, item ProjectDeclaration, revoke bool) error
}

type projectResolver interface {
	Get(context.Context, string) (workspace.Workspace, error)
	RevalidateForProfile(context.Context, string, string) (workspace.ResolvedWorkspace, error)
}

const projectDeclarationNotFound = "project_declaration_not_found"

// ProjectHookPublicationFailedCode identifies saved approval with unconfirmed hook publication.
const ProjectHookPublicationFailedCode = "project_hook_publication_failed"

// ProjectHookPublicationMessage describes a saved grant with unconfirmed hook publication.
const ProjectHookPublicationMessage = "CompozyOS saved the approval but could not confirm that the hook is active."

// ErrProjectHookPublication indicates that the grant was saved before publication failed.
var ErrProjectHookPublication = errors.New("project hook approval saved without confirmation of publication")

type projectHookPublicationWaitKey struct{}

// CompleteProjectHookPublication runs a publication step after a collection apply releases its settings lock.
func CompleteProjectHookPublication(ctx context.Context, finish func() error) error {
	if pending, ok := ctx.Value(projectHookPublicationWaitKey{}).(*[]func() error); ok {
		*pending = append(*pending, finish)
		return nil
	}
	return finish()
}

type ProjectDeclarationError struct{ Code, Message string }

func (e *ProjectDeclarationError) Error() string { return e.Message }
func (e *ProjectDeclarationError) Unwrap() error {
	switch e.Code {
	case projectDeclarationNotFound:
		return ErrNotFound
	case "project_declaration_operator_only":
		return ErrForbidden
	default:
		return ErrConflict
	}
}

func declarationNotFoundError() error {
	return &ProjectDeclarationError{
		Code: projectDeclarationNotFound, Message: "CompozyOS cannot find this declaration.",
	}
}

func declarationChangedError() error {
	return &ProjectDeclarationError{
		Code: "project_declaration_changed", Message: "The declaration changed. Review it again.",
	}
}

func reportProjectHookPublicationFailure(ctx context.Context, id string, err error) *ProjectDeclarationError {
	slog.WarnContext(ctx, "settings: cannot confirm hook publication", "declaration_id", id, "error", err)
	return &ProjectDeclarationError{Code: ProjectHookPublicationFailedCode, Message: ProjectHookPublicationMessage}
}

type ProjectDeclarationService interface {
	ListProjectDeclarations(context.Context, string, string) ([]ProjectDeclaration, error)
	ApproveProjectDeclaration(context.Context, string, string, string, string) (ProjectDeclaration, error)
	RevokeProjectDeclaration(context.Context, string, string, string) (ProjectDeclaration, error)
}

type projectOperatorKey struct{}

// WithProjectOperator marks a request after the transport verifies the operator.
func WithProjectOperator(ctx context.Context) context.Context {
	return context.WithValue(ctx, projectOperatorKey{}, true)
}

type ProjectAgentRecorder interface {
	RecordProjectAgentWrite(
		ctx context.Context,
		workspaceID, profileName string,
		before *config.AgentDef,
		after config.AgentDef,
	) error
}

func projectOperator(ctx context.Context) bool {
	operator, ok := ctx.Value(projectOperatorKey{}).(bool)
	return ok && operator
}

func (s *service) currentProject(
	ctx context.Context,
	workspaceID, profileName string,
) (workspace.ResolvedWorkspace, error) {
	r, ok := s.workspaceResolver.(projectResolver)
	if !ok {
		return workspace.ResolvedWorkspace{}, unavailableError(errors.New("settings: project resolver is unavailable"))
	}
	name := cmp.Or(strings.TrimSpace(profileName), config.DefaultProfileDirName)
	return r.RevalidateForProfile(ctx, workspaceID, name)
}

func (s *service) ListProjectDeclarations(
	ctx context.Context,
	workspaceID, profileName string,
) ([]ProjectDeclaration, error) {
	ws, err := s.currentProject(ctx, workspaceID, profileName)
	if err != nil {
		return nil, err
	}
	return ws.Config.ProjectDeclarations(ws.RootDir), nil
}

func (s *service) ApproveProjectDeclaration(
	ctx context.Context,
	workspaceID, profileName, id, digest string,
) (ProjectDeclaration, error) {
	return s.changeProjectDeclaration(ctx, workspaceID, profileName, id, digest, false)
}

func (s *service) RevokeProjectDeclaration(
	ctx context.Context,
	workspaceID, profileName, id string,
) (ProjectDeclaration, error) {
	return s.changeProjectDeclaration(ctx, workspaceID, profileName, id, "", true)
}

func (s *service) changeProjectDeclaration(
	ctx context.Context,
	workspaceID, profileName, id, digest string,
	revoke bool,
) (ProjectDeclaration, error) {
	if !projectOperator(ctx) {
		return ProjectDeclaration{}, &ProjectDeclarationError{
			Code:    "project_declaration_operator_only",
			Message: "Only the operator can change project consent.",
		}
	}
	if s.projectConsent == nil {
		return ProjectDeclaration{}, unavailableError(errors.New("settings: project consent is unavailable"))
	}
	ws, loadErr := s.currentProject(ctx, workspaceID, profileName)
	match := func(d ProjectDeclaration) bool { return d.ID == id }
	var item ProjectDeclaration
	if loadErr != nil {
		if !revoke {
			return ProjectDeclaration{}, loadErr
		}
		var err error
		ws, item, err = s.savedProjectDeclaration(ctx, workspaceID, profileName, id, loadErr)
		if err != nil {
			return ProjectDeclaration{}, err
		}
	} else {
		items := ws.Config.ProjectDeclarations(ws.RootDir)
		index := slices.IndexFunc(items, match)
		if index < 0 {
			return ProjectDeclaration{}, declarationNotFoundError()
		}
		item = items[index]
	}
	if !revoke && item.Digest != digest {
		return ProjectDeclaration{}, declarationChangedError()
	}
	if err := s.projectConsent.ChangeProjectConsent(
		ctx,
		cmp.Or(ws.ProfileID, store.DefaultProfileID),
		ws.ID,
		item,
		revoke,
	); err != nil {
		if revoke && item.Kind == config.ProjectHookKind {
			// A masked internal error would hide the risk. Keep the cause in the daemon log.
			slog.ErrorContext(
				ctx,
				"settings: cannot revoke project hook",
				"workspace_id",
				ws.ID,
				"declaration_id",
				id,
				"error",
				err,
			)
			return ProjectDeclaration{}, conflictError(errors.New("the hook can still run. Revoke its approval again"))
		}
		if errors.Is(err, ErrProjectHookPublication) {
			return ProjectDeclaration{}, reportProjectHookPublicationFailure(ctx, item.ID, err)
		}
		return ProjectDeclaration{}, err
	}
	if loadErr != nil {
		return config.RevokedProjectDeclaration(item), nil
	}
	current, err := s.ListProjectDeclarations(ctx, ws.ID, profileName)
	if err != nil {
		if revoke {
			return config.RevokedProjectDeclaration(item), nil
		}
		return ProjectDeclaration{}, err
	}
	if i := slices.IndexFunc(current, match); i >= 0 {
		if !revoke && current[i].Digest != digest {
			return ProjectDeclaration{}, declarationChangedError()
		}
		return current[i], nil
	}
	return ProjectDeclaration{}, declarationNotFoundError()
}

// A broken config can leave a published hook running. Only revocation can use the saved grant.
func (s *service) savedProjectDeclaration(
	ctx context.Context,
	workspaceID, profileName, id string,
	loadErr error,
) (workspace.ResolvedWorkspace, ProjectDeclaration, error) {
	r, ok := s.workspaceResolver.(projectResolver)
	if !ok || ctx.Err() != nil {
		return workspace.ResolvedWorkspace{}, ProjectDeclaration{}, loadErr
	}
	name := cmp.Or(strings.TrimSpace(profileName), config.DefaultProfileDirName)
	profileID, err := s.profileResolver.AvailableProfileID(ctx, name)
	if err != nil {
		return workspace.ResolvedWorkspace{}, ProjectDeclaration{}, loadErr
	}
	registered, err := r.Get(ctx, workspaceID)
	if err != nil {
		return workspace.ResolvedWorkspace{}, ProjectDeclaration{}, loadErr
	}
	item, err := s.projectConsent.SavedProjectDeclaration(ctx, profileID, registered.ID, id)
	if err != nil {
		return workspace.ResolvedWorkspace{}, ProjectDeclaration{}, err
	}
	return workspace.ResolvedWorkspace{Workspace: registered, ProfileID: profileID}, item, nil
}

func (s *service) RecordProjectAgentWrite(
	ctx context.Context,
	workspaceID, profileName string,
	before *config.AgentDef,
	after config.AgentDef,
) error {
	if !projectOperator(ctx) || workspaceID == "" || s.projectConsent == nil {
		return nil
	}
	ws, err := s.currentProject(ctx, workspaceID, profileName)
	if err != nil {
		return err
	}
	source, err := filepath.Rel(ws.RootDir, after.SourcePath)
	if err != nil {
		return err
	}
	source = filepath.ToSlash(source)
	d, ok := ws.Config.ProjectAgentDeclaration(after)
	if !ok {
		return nil
	}
	if before != nil {
		if old, exists := ws.Config.ProjectAgentDeclaration(*before); exists && old.Digest == d.Digest {
			return nil
		}
	}
	for _, item := range ws.Config.ProjectDeclarations(ws.RootDir) {
		if item.Source == source && item.Name == d.Name && item.Kind == d.Kind && item.Digest == d.Digest {
			return s.projectConsent.ChangeProjectConsent(
				ctx,
				cmp.Or(ws.ProfileID, store.DefaultProfileID),
				ws.ID,
				item,
				false,
			)
		}
	}
	return nil
}

func projectConfigWrite(root, path string, cfg *config.Config, kind, name string) *ProjectDeclaration {
	if root == "" {
		return nil
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil
	}
	for _, d := range cfg.ProjectDeclarations(root) {
		if d.Kind == kind && d.Name == name && d.Source == filepath.ToSlash(rel) {
			return &d
		}
	}
	return nil
}

// Run after the overlay lock is released. Hook publication reads the committed config again.
func (s *service) recordProjectConfigWrite(ctx context.Context, result *MutationResult) {
	item := result.projectWrite
	result.projectWrite = nil
	if item == nil || !projectOperator(ctx) || s.projectConsent == nil || result.WorkspaceID == "" {
		return
	}
	ws, err := s.currentProject(ctx, result.WorkspaceID, result.ProfileName)
	if err == nil {
		err = s.projectConsent.ChangeProjectConsent(
			ctx,
			cmp.Or(ws.ProfileID, store.DefaultProfileID),
			ws.ID,
			*item,
			false,
		)
	}
	if err != nil {
		code := "project_declaration_approval_failed"
		message := "CompozyOS saved the declaration but could not apply consent. Review it again."
		if errors.Is(err, ErrProjectHookPublication) {
			failure := reportProjectHookPublicationFailure(ctx, item.ID, err)
			code, message = failure.Code, failure.Message
		}
		result.WarningCodes, result.Warnings = appendProjectWarning(result.WarningCodes, result.Warnings, code, message)
	}
}

func appendProjectWarning(codes, warnings []string, code, message string) ([]string, []string) {
	aligned := make([]string, len(warnings)+1)
	copy(aligned, codes)
	aligned[len(warnings)] = code
	return aligned, append(warnings, message)
}
