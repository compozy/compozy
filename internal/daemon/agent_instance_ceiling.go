package daemon

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func instanceCeilingReader(repo *globaldb.InstanceRepo) session.InstanceCeilingReader {
	return func(ctx context.Context, sessionID, instanceID string) (*session.InstanceCeiling, error) {
		var caller *agentinstance.Caller
		starting := instanceID != ""
		if instanceID == "" {
			resolved, err := repo.InstanceCaller(ctx, sessionID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			if resolved.InstanceID == "" {
				return nil, nil
			}
			instanceID, caller = resolved.InstanceID, &resolved
		}
		instance, err := repo.Get(ctx, instanceID)
		if err != nil {
			return nil, err
		}
		var ceiling store.SessionPermissionPolicy
		if err := json.Unmarshal([]byte(instance.PermissionCeiling), &ceiling); err != nil {
			return nil, err
		}
		ceiling = store.DecodeInstanceCeilingIntent(ceiling, instance.Depth)
		ceiling.MaterializedTools, ceiling.MaterializedMCPServers = false, false
		grant := instance.GrantCeiling
		var level compozyconfig.PermissionMode
		if instance.CreatorLimits != "" {
			var limits store.CreatorLimits
			if err := json.Unmarshal([]byte(instance.CreatorLimits), &limits); err != nil {
				return nil, err
			}
			level = compozyconfig.PermissionMode(limits.Level)
			if level.Rank() < 0 {
				return nil, agentinstance.ErrForbidden
			}
			grant = workspaceaccess.NarrowGrant(grant, limits.WorkspaceAccess)
		}
		if caller != nil {
			ceiling = agentinstance.IntersectPermissions(ceiling, caller.PermissionPolicy)
			grant = workspaceaccess.NarrowGrant(grant, caller.Grant)
		}
		var activeMainID string
		if instance.State == nativeFilterActiveValue && instance.ArchivedAt == nil {
			activeMainID = instance.MainSessionID
		}
		return &session.InstanceCeiling{
			InstanceID:   instanceID,
			PauseReason:  instance.PauseReason,
			Swarm:        compozyconfig.DefaultAlwaysOnConfig().Swarm,
			CreatorLevel: level,
			Policy:       ceiling,
			Grant:        grant,
			Main:         starting || sessionID == instance.MainSessionID,
			ActiveMain:   activeMainID != "" && sessionID == activeMainID,
			ActiveMainID: activeMainID,
		}, nil
	}
}

func liveInstanceCeilingReader(repo *globaldb.InstanceRepo, state *bootState) session.InstanceCeilingReader {
	read := instanceCeilingReader(repo)
	return func(ctx context.Context, id, instanceID string) (*session.InstanceCeiling, error) {
		ceiling, err := read(ctx, id, instanceID)
		if ceiling != nil {
			ceiling.Swarm = state.currentConfig().Agents.AlwaysOn.Swarm
		}
		return ceiling, err
	}
}
