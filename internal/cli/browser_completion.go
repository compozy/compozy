package cli

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/spf13/cobra"
)

func (r *completionRuntime) browserTabs(ctx context.Context, cmd *cobra.Command, closed bool) []completionCandidate {
	flags := cmd.Flags()
	if flags.Changed(browserSessionFlag) || flags.Changed(browserGroupFlag) ||
		flags.Changed(browserMineFlag) && flags.Lookup(browserMineFlag).Value.String() == toolBoolTrue {
		return nil
	}
	client, ok := r.client.(browserTransport)
	if !ok {
		return nil
	}
	deps := completionCommandDeps(ctx, r.deps, cmd)
	ref, err := commandWorkspaceFlag(cmd)
	if err != nil {
		return nil
	}
	agent := agentIdentityEnvironmentPresent(deps)
	if agent {
		// A session supplies the default workspace, even when the shell runs elsewhere.
		ref = cmp.Or(ref, strings.TrimSpace(deps.getenv(workspaceEnvName)))
	} else {
		ref = completionWorkspaceRef(ctx, cmd, deps, r)
	}
	var ws string
	if ref != "" {
		resolved, err := resolveWorkspaceCandidate(ctx, nil, client, ref, workspaceResolutionFlag)
		if err != nil {
			return nil
		}
		ws = resolved.ID
	}
	if agent {
		sessions, ok := client.(agentSessionClient)
		if !ok {
			return nil
		}
		caller, err := resolveAgentCallerFromEnvForWorkspace(ctx, deps, sessions, cmd.CommandPath(), ws)
		if err != nil {
			return nil
		}
		ws = cmp.Or(ws, caller.Session.WorkspaceID, workspaceaccess.UserSelector)
		ctx = withClientAgentCredentials(ctx, caller.Credentials)
	}
	if ws == "" {
		return nil
	}
	return browserTabIDs(ctx, client, ws, closed)
}

func browserTabIDs(ctx context.Context, client browserTransport, ws string, closed bool) []completionCandidate {
	path := strings.Replace(browserTabsPath, ":workspace_id", url.PathEscape(ws), 1)
	query := url.Values{listLimitField: {"100"}}
	if closed {
		query.Set(browserClosed, toolBoolTrue)
	}
	var candidates []completionCandidate
	for ctx.Err() == nil {
		var page browser.TabPage
		if err := client.doJSON(ctx, http.MethodGet, path, query, nil, &page); err != nil {
			return nil
		}
		for i := range page.Tabs {
			candidates = append(candidates, completionCandidate{value: page.Tabs[i].TabID})
		}
		if page.NextCursor == "" || page.NextCursor == query.Get("cursor") {
			break
		}
		query.Set("cursor", page.NextCursor)
	}
	return candidates
}
