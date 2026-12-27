package remotehost

import "net/http"

const mobileUnbindRoute = mobileSessionPath + "/worktree"
const fieldExpectedWorktreeID = "expected_worktree_id"
const mobileQueueEntryPath = mobilePromptRoute + "/queue/:queue_entry_id"

// mobileManagementOperations is the management part of the mobile operation set (Business Rule 18c,
// Decision D9). A phone manages the sessions of the default profile. It cannot select another
// profile, set ACP options, edit label definitions, or read files outside the changed ones.
var mobileManagementOperations = []MobileOperation{
	// Session actions.
	{
		Managed: true,
		Method:  http.MethodDelete,
		Route:   mobileUnbindRoute,
		Fields:  []string{},
		Query:   []string{fieldExpectedWorktreeID},
	},
	{Managed: true, Method: http.MethodPatch, Route: mobileSessionPath, Fields: []string{fieldName}},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/pin", Fields: []string{}},
	{Managed: true, Method: http.MethodDelete, Route: mobileSessionPath + "/pin", Fields: []string{}},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileSessionPath + "/archive",
		Fields:  []string{},
		Query:   []string{"stop", fieldProcesses, fieldWithChildren},
	},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/unarchive", Fields: []string{}},
	{
		Managed: true,
		Method:  http.MethodDelete,
		Route:   mobileSessionPath,
		Fields:  []string{},
		Query:   []string{fieldProcesses, fieldWithChildren},
	},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileSessionPath + "/later",
		Fields:  []string{"reason", "return_at"},
	},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileSessionPath + "/resume-later",
		Fields:  []string{fieldWithChildren},
	},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/fork", Fields: []string{
		fieldMessageID,
		fieldName,
		fieldIdempotencyKey,
		"expected_epoch",
		"expected_generation",
		"expected_max_sequence",
	}},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/descendants"},
	// Labels: a phone assigns the labels that the computer defines.
	{Managed: true, Method: http.MethodGet, Route: "/api/session-labels"},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/labels"},
	{Managed: true, Method: http.MethodPatch, Route: mobileSessionPath + "/labels", Fields: []string{
		fieldExpectedRevision,
		"catalog_revision",
		"add",
		"remove",
		"clear_group",
	}},
	// Queue.
	{
		Managed: true,
		Method:  http.MethodPut,
		Route:   mobileQueueEntryPath,
		Fields:  []string{fieldText, fieldMessageID, fieldIdempotencyKey},
	},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileQueueEntryPath + "/steer",
		Fields:  []string{fieldText, fieldMessageID, fieldIdempotencyKey, "expected_turn_id"},
	},
	{Managed: true, Method: http.MethodDelete, Route: mobileQueueEntryPath, Fields: []string{}},
	// Runtime. The computer keeps the ACP options of the session, so a phone never sends them.
	{Managed: true, Method: http.MethodGet, Route: "/api/mobile/runtime-options"},
	{
		Managed: true,
		Method:  http.MethodPut,
		Route:   mobileSessionPath + "/runtime",
		Fields:  []string{fieldExpectedRevision, "runtime"},
		Nested:  map[string][]string{"runtime": {"provider", "model", "reasoning_effort", "speed"}},
	},
	{
		Managed: true,
		Method:  http.MethodDelete,
		Route:   mobileSessionPath + "/runtime",
		Fields:  []string{},
		Query:   []string{fieldExpectedRevision},
	},
	// Changes and usage. "base" could name any commit and "reveal" shows secrets, so both stay out.
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/changes", Query: []string{fieldScope}},
	{
		Managed: true,
		Method:  http.MethodGet,
		Route:   mobileSessionPath + "/changes/patches",
		Query:   []string{fieldScope, "revision", "path", "old_path"},
	},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/usage"},
}
