package swarm

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

const readOnlySwarmNotice = "Swarm data is read-only after an integrity check failure. " +
	"Stop active members, then follow the Swarm database recovery instructions."

func stopReadOnlySwarm(ctx context.Context, c call, in controlInput) (stopResult, error) {
	if c.caller.Kind != callerHuman && c.caller.Kind != callerSession {
		return stopResult{}, forbidden("the swarm lead or operator")
	}
	catalog, err := annotatedSessions(ctx, c, in.SwarmID)
	if err != nil {
		return stopResult{}, err
	}
	id := in.SwarmID
	if c.caller.Kind == callerSession {
		lead := catalog[c.caller.SessionID].Annotation
		id = firstNonempty(id, lead.Key)
		if id == "" || !isSwarmLead(id, lead) {
			return stopResult{}, forbidden("the swarm lead or operator")
		}
	} else if id == "" {
		id = catalog[c.subject].Annotation.Key
	}
	if id == "" {
		return stopResult{}, invalid("swarm_id", "provide a swarm ID or select a participant session")
	}
	var members []lifecycleMember
	for _, row := range catalog {
		if row.Annotation.Namespace == Name && row.Annotation.Key == id && row.Annotation.Kind == roleMember &&
			row.CreatedByExtension {
			name, _, _ := strings.Cut(row.Annotation.Name, "#")
			members = append(members, lifecycleMember{name: name, sessionID: row.ID})
		}
	}
	slices.SortFunc(members, func(a, b lifecycleMember) int { return cmp.Compare(a.name, b.name) })
	return stopCatalogMembers(ctx, c, actor{}, stopResult{State: stateReadOnly, ReadOnly: true, Stopped: []string{},
		Warnings: []string{readOnlySwarmNotice}}, members, catalog)
}
