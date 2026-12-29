package settings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/workspace"
)

var errSavedApprovalUnavailable = errors.New("saved approval unavailable")

func (*failedProjectConsent) SavedProjectDeclaration(
	context.Context, string, string, string,
) (ProjectDeclaration, error) {
	return ProjectDeclaration{}, errSavedApprovalUnavailable
}

func TestRevokeProjectDeclaration(t *testing.T) {
	t.Parallel()
	t.Run("Should distinguish an unavailable approval store from a missing grant", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		db, err := openSettingsTestGlobalDB(ctx, t, home.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		ws := workspace.Workspace{ID: "ws_0000000000000001", Name: "broken", RootDir: t.TempDir()}
		if err := db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(ws.RootDir, ".compozy", "config.toml"), "[[hooks.declarations]\n")
		resolver, err := workspace.NewResolver(db, workspace.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		service := testService(
			t,
			home,
			Dependencies{WorkspaceResolver: resolver, ProjectConsent: &failedProjectConsent{}},
		)
		_, err = service.RevokeProjectDeclaration(WithProjectOperator(ctx), ws.ID, "default", "missing")
		if !errors.Is(err, errSavedApprovalUnavailable) {
			t.Fatalf("revoke error = %v, want the saved approval error", err)
		}
	})
}
