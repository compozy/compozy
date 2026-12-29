package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	actionKindExecute   = "execute"
	actionRemoteKey     = "remote"
	actionDefaultRemote = "origin"
	actionHeadPrefix    = "refs/heads/"
)

// The persisted author class has no session identity. After a restart a deletion
// needs a person until the daemon has proof of creation for the specific job.
type actionAuthors struct {
	mu    sync.RWMutex
	jobs  map[string]actionJobAuthor
	sides map[string]string
}

type actionJobAuthor struct {
	session string
	created string
}

func (a *actionAuthors) recordSide(ctx context.Context, id string) {
	origin := workspaceaccess.OriginFromContext(ctx)
	if a == nil || origin.Kind != workspaceaccess.ActorAgentSession || origin.ID == "" || id == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sides == nil {
		a.sides = make(map[string]string)
	}
	a.sides[id] = origin.ID
}

func (a *actionAuthors) forgetSide(id string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sides, id)
}

func (a *actionAuthors) record(ctx context.Context, job automation.Job) {
	origin := workspaceaccess.OriginFromContext(ctx)
	if a == nil || origin.Kind != workspaceaccess.ActorAgentSession || origin.ID == "" || job.ID == "" ||
		job.CreatedAt.IsZero() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jobs == nil {
		a.jobs = make(map[string]actionJobAuthor)
	}
	a.jobs[job.ID] = actionJobAuthor{origin.ID, store.FormatTimestamp(job.CreatedAt)}
}

func (a *actionAuthors) forget(id string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.jobs, id)
}

func (a *actionAuthors) owns(sessionID string, job automation.Job) bool {
	if a == nil || sessionID == "" || job.Source != automation.JobSourceDynamic {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.jobs[job.ID] == (actionJobAuthor{sessionID, store.FormatTimestamp(job.CreatedAt)})
}

func collectActionFacts(ctx context.Context, state *bootState, info *session.Info, c *actiongate.Call) {
	if c.RemoteTool || info == nil || state == nil {
		return
	}
	switch {
	case strings.HasPrefix(c.Tool, "compozy__automation_jobs_") && !c.ReadOnly:
		collectJobFacts(ctx, state, info, c)
	case c.Outside:
		return
	case c.Tool == string(tools.ToolIDSessionSideDelete):
		collectSideDeleteFacts(ctx, state, info, c)
	case c.Kind == actionKindExecute || c.Tool == string(tools.ToolIDTerminalExec):
		c.MergeAllowed = c.Tool == "acp__execute" && actionMergeRule(info.PermissionRules)
		var input struct {
			Env         map[string]string `json:"env"`
			Credentials any               `json:"credentials"`
		}
		if len(c.Input) > 0 &&
			(json.Unmarshal(c.Input, &input) != nil || len(input.Env) != 0 || hasActionCredentials(input.Credentials)) {
			c.Cwd = ""
			return
		}
		c.OwnsPath = actionTemporaryPath(state.deps.HomePaths.SessionsDir, info.ID)
		cwd := c.Cwd
		c.Repository = func(remote string) (string, string, string) {
			return actionRepository(ctx, state, info, cwd, remote, false)
		}
		c.PushDefaults = func(remote string) (string, string, string) {
			return actionRepository(ctx, state, info, cwd, remote, true)
		}
	case c.Kind == "delete":
		collectDeleteFacts(state, info, c)
	}
}

func hasActionCredentials(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}

func collectSideDeleteFacts(ctx context.Context, state *bootState, info *session.Info, c *actiongate.Call) {
	var input struct {
		SessionID string `json:"session_id"`
	}
	if state.sessions == nil || json.Unmarshal(c.Input, &input) != nil || input.SessionID == "" {
		return
	}
	target, err := state.sessions.Status(ctx, input.SessionID)
	c.Owned = err == nil && target != nil && target.ID == input.SessionID &&
		state.actionAuthors.ownsSession(info, target)
}

func collectDeleteFacts(state *bootState, info *session.Info, c *actiongate.Call) {
	var input map[string]json.RawMessage
	if json.Unmarshal(c.Input, &input) != nil || len(input) != 1 {
		return
	}
	for _, key := range []string{"path", "file_path"} {
		var path string
		if json.Unmarshal(input[key], &path) == nil {
			c.Owned = actionTemporaryPath(state.deps.HomePaths.SessionsDir, info.ID)(path)
		}
	}
}

func (a *actionAuthors) ownsSession(info, target *session.Info) bool {
	if info.ID == "" || info.ID == target.ID || target.ProfileID != info.ProfileID ||
		target.WorkspaceID != info.WorkspaceID {
		return false
	}
	by := target.StartedBy
	if by.SessionID != "" {
		return by.SessionID == info.ID && by.ComputerID == "" &&
			(by.ProfileID == "" || by.ProfileID == info.ProfileID) &&
			(by.WorkspaceID == "" || by.WorkspaceID == info.WorkspaceID)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return target.Lineage != nil && target.Lineage.Kind == store.LineageKindSide && a.sides[target.ID] == info.ID
}

func actionTemporaryPath(sessionsDir, id string) func(string) bool {
	return func(path string) bool {
		if !filepath.IsAbs(sessionsDir) || !filepath.IsAbs(path) || path != filepath.Clean(path) ||
			path != strings.TrimSpace(path) ||
			!filepath.IsLocal(id) ||
			id == "." ||
			filepath.Base(id) != id {
			return false
		}
		base, err := fileutil.CanonicalExistingDirectoryExact(sessionsDir)
		if err != nil {
			return false
		}
		tmp := filepath.Join(base, id, "tmp")
		root, target, err := fileutil.ResolveExistingPathWithinRoot(tmp, path)
		return err == nil && root == tmp && root != target && target == path
	}
}

func actionMergeRule(rules []store.SessionPermissionRule) bool {
	allow := false
	for _, rule := range rules {
		if rule.Kind != "" && rule.Kind != actionKindExecute {
			continue
		}
		if rule.Path != "" {
			continue
		}
		if rule.Decision == "deny" {
			return false
		}
		allow = allow || rule.Decision == "allow"
	}
	return allow
}

func collectJobFacts(ctx context.Context, state *bootState, info *session.Info, c *actiongate.Call) {
	c.MorePower = true
	var input struct {
		JobID         string           `json:"job_id"`
		Agent         string           `json:"agent_name"`
		Workspace     string           `json:"workspace"`
		Scope         automation.Scope `json:"scope"`
		InstanceScope string           `json:"target_instance_scope"`
	}
	if c.Outside || json.Unmarshal(c.Input, &input) != nil {
		return
	}
	if input.Workspace != "" && input.Workspace != info.WorkspaceID && input.Workspace != info.Workspace {
		return
	}
	if input.InstanceScope != "" && input.InstanceScope != info.WorkspaceID &&
		(input.InstanceScope != nativeWorkspaceScopeGlobal || info.WorkspaceID != "") {
		return
	}
	if c.Tool == string(tools.ToolIDAutomationJobsCreate) {
		c.MorePower = info.AgentName == "" || info.AgentName != input.Agent ||
			input.Scope == automation.AutomationScopeGlobal && info.WorkspaceID != ""
		return
	}
	if state.automation == nil || input.JobID == "" {
		return
	}
	collectExistingJobFacts(ctx, state, info, c, input.JobID)
}

func collectExistingJobFacts(
	ctx context.Context, state *bootState, info *session.Info, c *actiongate.Call, jobID string,
) {
	job, err := state.automation.GetJob(ctx, jobID)
	if err != nil || job.ID != jobID || job.ProfileID != info.ProfileID || job.WorkspaceID != info.WorkspaceID ||
		job.AgentName != info.AgentName {
		return
	}
	c.Owned = state.actionAuthors.owns(info.ID, job)
	level := config.PermissionMode(job.AuthorLevel)
	c.MorePower = job.AuthorLevel != "" &&
		(level.Rank() < 0 || level.Rank() > config.PermissionMode(info.EffectivePermissions).Rank()) ||
		workspaceaccess.NarrowGrant(job.GrantCeiling, info.EffectiveWorkspaceAccess) != job.GrantCeiling
}

func actionRepository(
	ctx context.Context,
	state *bootState,
	info *session.Info,
	cwd, remote string,
	implicit bool,
) (string, string, string) {
	if !filepath.IsAbs(cwd) || strings.HasPrefix(remote, "-") ||
		strings.ContainsAny(remote, "$*?[]{}\\") {
		return "", "", ""
	}
	if key, err := worktree.NormalizeRepoKey(remote); remote != "" && err == nil {
		return key, "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	read := worktree.ReadGitWith(worktree.NewDeferredGitRunner(2*time.Second), cwd)
	var item *worktree.Worktree
	if (implicit || remote != "") && state.worktrees != nil && info.WorktreeID != "" {
		row, err := state.worktrees.Get(ctx, info.WorkspaceID, info.WorktreeID)
		if err == nil && row != nil && row.ID == info.WorktreeID && row.WorkspaceID == info.WorkspaceID &&
			row.ProfileID == info.ProfileID {
			item = row
		}
	}
	if implicit {
		return actionPushDefaults(ctx, read, item, remote)
	}
	return actionPushFacts(ctx, read, item, remote)
}

// Read only push routing keys. Never infer the destination from the local branch alone.
const pushRoutingKeys = `^(branch\..*\.(remote|pushremote|merge)|remote\..*\.(mirror|push|fetch)|` +
	`remote\.pushdefault|push\.(default|followtags))$`

// The full ref stays unambiguous when a tag shares the branch name.
func actionLocalBranch(ctx context.Context, read worktree.GitReadFunc) string {
	ref, err := read(ctx, "symbolic-ref", "--quiet", "HEAD")
	branch, ok := strings.CutPrefix(strings.TrimSpace(string(ref)), actionHeadPrefix)
	if err != nil || !ok {
		return ""
	}
	return branch
}

func actionPushDefaults(
	ctx context.Context, read worktree.GitReadFunc, item *worktree.Worktree, remote string,
) (string, string, string) {
	branch := actionLocalBranch(ctx, read)
	if branch == "" {
		return "", "", ""
	}
	raw, err := read(ctx, "config", "--null", "--get-regexp", pushRoutingKeys)
	if err != nil {
		return "", "", ""
	}
	prefix := "branch." + branch + "."
	keys := make(map[string]string)
	for record := range strings.SplitSeq(string(raw), "\x00") {
		k, v, _ := strings.Cut(record, "\n")
		if _, duplicate := keys[k]; duplicate && k == prefix+"merge" {
			return "", "", ""
		}
		keys[k] = v
	}
	if remote == "" {
		remote = firstPushRemote(ctx, read, keys, prefix)
	}
	if remote == "" || strings.HasPrefix(remote, "-") {
		return "", "", ""
	}
	if item == nil || item.Branch != branch || !singlePushBranch(keys, prefix, branch, remote) {
		item = nil
	}
	return actionPushFacts(ctx, read, item, remote)
}

func firstPushRemote(ctx context.Context, read worktree.GitReadFunc, keys map[string]string, prefix string) string {
	for _, k := range []string{prefix + "pushremote", "remote.pushdefault", prefix + actionRemoteKey} {
		if v, ok := keys[k]; ok {
			return v
		}
	}
	raw, err := read(ctx, actionRemoteKey)
	if err != nil {
		return ""
	}
	if names := strings.Fields(string(raw)); len(names) == 1 {
		return names[0]
	}
	return actionDefaultRemote
}

func gitFalseSetting(value string) bool {
	switch strings.ToLower(value) {
	case "0", "off", "no", daemonFalseValue:
		return true
	}
	return false
}

func singlePushBranch(keys map[string]string, prefix, branch, remote string) bool {
	if value, ok := keys["push.followtags"]; ok && !gitFalseSetting(value) {
		return false
	}
	if _, ok := keys["remote."+remote+".push"]; ok {
		return false
	}
	if value, ok := keys["remote."+remote+".mirror"]; ok && !gitFalseSetting(value) {
		return false
	}
	switch keys["push.default"] {
	case "current":
		return true
	case "simple", "", "upstream", "tracking":
		return keys[prefix+actionRemoteKey] == remote && keys[prefix+"merge"] == actionHeadPrefix+branch
	}
	return false
}

func sameActionWorktree(top, path string) bool {
	if !filepath.IsAbs(top) || !filepath.IsAbs(path) {
		return false
	}
	actual, err := fileutil.CanonicalExistingDirectoryExact(top)
	if err != nil {
		return false
	}
	expected, err := fileutil.CanonicalExistingDirectoryExact(path)
	return err == nil && actual == expected
}

func actionPushFacts(
	ctx context.Context,
	read worktree.GitReadFunc,
	item *worktree.Worktree,
	remote string,
) (string, string, string) {
	// A local merge has no remote argument. It still needs the checked-out task branch.
	var key string
	if remote != "" {
		raw, err := read(ctx, actionRemoteKey, "get-url", "--push", "--all", remote)
		if err != nil || len(strings.Fields(string(raw))) != 1 {
			return "", "", ""
		}
		key, err = worktree.NormalizeRepoKey(strings.TrimSpace(string(raw)))
		if err != nil {
			return "", "", ""
		}
		// Only a push needs proof that Compozy created the branch in this worktree.
		if item == nil || !item.CreatedBranch || item.State != worktree.StateReady || item.Branch == "" {
			return key, "", ""
		}
		top, err := read(ctx, "rev-parse", "--show-toplevel")
		if err != nil || !sameActionWorktree(strings.TrimSpace(string(top)), item.Path) {
			return key, "", ""
		}
	}
	branch := actionLocalBranch(ctx, read)
	if branch == "" || remote != "" && branch != item.Branch {
		return key, "", ""
	}
	head, ok, err := worktree.RemoteDefaultBranch(ctx, read)
	if err != nil || remote != "" && (!ok || head.Remote != remote) {
		return key, "", ""
	}
	return key, branch, head.Branch
}
