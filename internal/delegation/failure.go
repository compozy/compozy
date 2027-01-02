package delegation

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	pathConflict     = "file_path_conflict"
	spawnHookDenied  = "spawn_hook_denied"
	missingModel     = "model_unavailable"
	noEligible       = "no_eligible_computer"
	notTransitive    = "computer_not_transitive"
	tooLarge         = "code_too_large"
	transferFailed   = "file_transfer_failed"
	filesTooLarge    = "files_too_large"
	failedDelegation = "delegation_failed"
)

type failure struct {
	code, name string
	files      []worktree.PackedFile
	large      *worktree.ErrCodeTooLarge
}

var missingItems = map[string]string{
	"skill_unavailable":      "skill",
	"agent_unavailable":      "agent",
	missingModel:             "model",
	"mcp_server_unavailable": "MCP server",
}

func (reason failure) payload() *hooks.SubagentFailurePayload {
	if reason.code == "" {
		return nil
	}
	p := &hooks.SubagentFailurePayload{Code: reason.code}
	if reason.code == pathConflict && manifestPath(reason.files, reason.name) {
		p.Name = reason.name
	} else if missingItems[reason.code] != "" && safeItemName(reason.code, reason.name) {
		p.Name = reason.name
	}
	return p
}

// Both peers must recognize the exact relative path. A directory prefix is insufficient.
func manifestPath(files []worktree.PackedFile, name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if fileutil.ValidatePathComponent(part) != nil || strings.EqualFold(part, ".git") {
			return false
		}
	}
	for _, file := range files {
		if file.Path == name {
			return true
		}
	}
	return false
}

// Model IDs can contain a namespace. Never include a local path or diagnostic.
func safeItemName(code, name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.Contains(name, ":/") {
		return false
	}
	if code != missingModel && strings.ContainsRune(name, '/') {
		return false
	}
	for _, c := range name {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("._-@:/", c) {
			return false
		}
	}
	return true
}

func (reason failure) record(row *store.SessionSubagent, f *RemoteFacts) {
	p := reason.payload()
	if p == nil {
		return
	}
	f.Failure = p
	computer := cmp.Or(f.Name, "The selected computer")
	if reason.large != nil {
		row.Error = new(commitSizeMessage("The commits for "+computer, reason.large))
		return
	}
	row.Error = new(failureMessage(computer, p))
}

var failureMessages = map[string]string{
	pathConflict:                 "A file on %s conflicts with a file in the request.",
	spawnHookDenied:              "A spawn hook on %s denied this subagent.",
	notReady:                     "%s is not ready to run this subagent.",
	notPermitted:                 "This session cannot run a subagent on %s.",
	removed:                      "%s is no longer linked to this computer.",
	missingRecord:                "%s no longer has a record of this subagent.",
	noEligible:                   "Neither %s nor any other available computer can run this project.",
	"local_execution_disabled":   "%s does not run agents.",
	"setup_requires_full_access": "The worktree setup command on %s requires a session with Full access.",
	"project_not_found":          "%s does not have this project.",
	"provider_unavailable":       "The requested provider is unavailable on %s.",
	"automatic_limit_reached":    "%s is at its automatic limit.",
	"remote_caller_invalid":      "%s could not verify the identity of this computer.",
	"remote_caller_stale":        "%s restarted before it could verify this request.",
	"no_answer":                  "%s did not answer the request.",
	invalidRequest:               "%s could not accept the subagent request.",
	transferFailed:               "The file transfer to %s failed.",
	"file_not_allowed":           "A file cannot be sent to %s.",
	filesTooLarge:                "The files exceed the transfer limit on %s.",
	tooLarge:                     "The commits exceed the transfer limit on %s.",
	"missing_part":               "%s did not receive all the required files.",
	"canceled":                   "The subagent request on %s was canceled.",
}

func failureMessage(computer string, p *hooks.SubagentFailurePayload) string {
	if p.Code == pathConflict && p.Name != "" {
		return fmt.Sprintf("The file %s on %s conflicts with the file in the request.", p.Name, computer)
	}
	if item := missingItems[p.Code]; item != "" {
		if p.Name != "" {
			item += " " + p.Name
		}
		return fmt.Sprintf("The requested %s is unavailable on %s.", item, computer)
	}
	return fmt.Sprintf(cmp.Or(failureMessages[p.Code], "%s could not run this subagent."), computer)
}
