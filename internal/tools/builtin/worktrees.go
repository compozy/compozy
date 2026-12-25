package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const worktreeDescriptorKey = "worktree"

func worktreeDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		withResultViews(nativeDescriptor(
			toolspkg.ToolIDWorktreeList, "worktree_list", "Worktree List",
			"List registered and discovered worktrees, newest first, excluding removed records unless include_removed "+
				"is true. total counts all matches of state, also those that limit cuts.",
			worktreeListInputSchema, toolspkg.RiskRead, true, false, false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDWorktrees},
			[]string{worktreeDescriptorKey, descriptorKeywordList}, []string{"worktree list", "git worktrees"},
		), worktreeListCompactOutputSchema, `{"type":"object"}`),
		nativeDescriptor(
			toolspkg.ToolIDWorktreeInspect, "worktree_inspect", "Worktree Inspect",
			"Inspect one worktree with cached status, forge state, and agent activity.",
			worktreeRefInputSchema, toolspkg.RiskRead, true, false, false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDWorktrees},
			[]string{worktreeDescriptorKey, "inspect"}, []string{"worktree inspect", "worktree status"},
		),
		nativeDescriptor(
			toolspkg.ToolIDWorktreeCreate, "worktree_create", "Worktree Create",
			"Accept one durable phased worktree creation for a workspace.",
			worktreeCreateInputSchema, toolspkg.RiskMutating, false, false, false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDWorktrees},
			[]string{worktreeDescriptorKey, descriptorKeywordCreate}, []string{"create worktree", "git worktree add"},
		),
		nativeDescriptor(
			toolspkg.ToolIDWorktreeRemove,
			"worktree_remove",
			"Worktree Remove",
			"Remove worktrees after authoritative dirty, commit, identity, and session checks; "+
				"optionally delete local branches. Pass targets for per-item results or dry_run for risk without removal. "+
				"Pass path instead of ref for a discovered checkout.",
			worktreeRemoveInputSchema,
			toolspkg.RiskDestructive,
			false,
			true,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDWorktrees},
			[]string{
				worktreeDescriptorKey,
				descriptorKeywordDestructive,
			},
			[]string{"remove worktree", "delete checkout"},
		),
	}
}

const worktreeListInputSchema = `{
	"type":"object",
	"properties":{
		"workspace":{"type":"string"},
		"refresh":{"type":"boolean"},
		"include_removed":{"type":"boolean"},
		"state":{
			"type":"string","enum":["pending","ready","failed","removing","missing","removed"],
			"description":"Return only worktrees in this state."
		},
		"limit":{"type":"integer","minimum":1,"description":"Return at most this many worktrees."}
	},
	"additionalProperties":false
}`

const worktreeRefInputSchema = `{
	"type":"object",
	"required":["ref"],
	"properties":{
		"workspace":{"type":"string"},
		"ref":{"type":"string"}
	},
	"additionalProperties":false
}`

const worktreeCreateInputSchema = `{
	"type":"object",
	"properties":{
		"workspace":{"type":"string"},
		"name":{"type":"string"},
		"branch":{"type":"string"},
		"base_ref":{"type":"string"},
		"existing_branch":{"type":"string"},
		"path":{"type":"string"}
	},
	"additionalProperties":false
}`

const worktreeRemoveInputSchema = `{
	"type":"object",
	"properties":{
		"workspace":{"type":"string"},
		"dry_run":{
			"type":"boolean","description":"Preview per-item risk without removal, hooks, or teardown."
		},
		"targets":{
			"type":"array","minItems":1,"maxItems":100,
			"description":"Batch targets replace ref/path. Inspect every result; failures do not undo completed items.",
			"items":{"type":"object","properties":{
				"ref":{"type":"string"},"path":{"type":"string"},"expect_stale":{"type":"boolean"}
			},"additionalProperties":false}
		},
		"ref":{"type":"string","description":"Registered worktree ID or name. Required unless path or targets is set."},
		"path":{
			"type":"string",
			"description":"Discovered worktree path exactly as worktree_list reports it; replaces ref, keeps the branch."
		},
		"force":{
			"type":"boolean",
			"description":"Confirm destructive removal; with delete_branch, also delete an unmerged branch."
		},
		"delete_branch":{
			"type":"boolean",
			"description":"Also delete the local branch; protected or unmerged branches are kept with branch.reason."
		}
	},
	"additionalProperties":false
}`
