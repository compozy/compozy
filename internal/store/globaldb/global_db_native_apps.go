package globaldb

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *GlobalDB) NativeAppGrants(
	ctx context.Context,
	a nativeapps.Scope,
	platform string,
) ([]nativeapps.Grant, error) {
	q := sqlcgen.New(g.DB())
	var rows []sqlcgen.NativeAppGrant
	var err error
	if a.Operator && a.AgentName == "" && a.WorkspaceID == "" && a.SessionID == "" {
		rows, err = q.ListProfileNativeAppGrants(ctx, a.ProfileID)
	} else {
		rows, err = q.ListNativeAppGrants(ctx, sqlcgen.ListNativeAppGrantsParams{
			ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID, AgentName: a.AgentName, Platform: platform,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("list desktop app permissions: %w", err)
	}
	grants := make([]nativeapps.Grant, 0, len(rows))
	for _, row := range rows {
		grants = append(
			grants,
			nativeapps.Grant{
				App:       nativeapps.App{AppID: row.AppID, DisplayName: row.DisplayName, Access: row.Access},
				CreatedAt: row.CreatedAt, WorkspaceID: row.WorkspaceID, AgentName: row.AgentName,
			},
		)
	}
	return grants, nil
}

func (g *GlobalDB) ChangeNativeAppGrant(
	ctx context.Context,
	a nativeapps.Scope,
	platform string,
	app nativeapps.App,
	remove bool,
) error {
	q := sqlcgen.New(g.DB())
	var err error
	if remove {
		err = q.DeleteNativeAppGrant(ctx, sqlcgen.DeleteNativeAppGrantParams{
			ProfileID:   a.ProfileID,
			WorkspaceID: a.WorkspaceID,
			AgentName:   a.AgentName,
			Platform:    platform,
			AppID:       app.AppID,
		})
	} else {
		err = q.PutNativeAppGrant(ctx, sqlcgen.PutNativeAppGrantParams{
			ProfileID:   a.ProfileID,
			WorkspaceID: a.WorkspaceID,
			AgentName:   a.AgentName,
			Platform:    platform,
			AppID:       app.AppID,
			DisplayName: app.DisplayName,
			Access:      app.Access,
			CreatedAt:   time.Now().Unix(),
		})
	}
	if err != nil {
		return fmt.Errorf("change desktop app permission: %w", err)
	}
	return nil
}
