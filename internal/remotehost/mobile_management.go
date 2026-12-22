package remotehost

import "net/http"

const mobileQueueEntryPath = mobilePromptRoute + "/queue/:queue_entry_id"

// mobileManagementOperations is the management part of the mobile operation set (Business Rule 18c,
// Decision D9). A phone manages the sessions of the default profile. It cannot select another
// profile, set ACP options, edit label definitions, or read files outside the changed ones.
var mobileManagementOperations = []MobileOperation{
	// Session actions.
	{Managed: true, Method: http.MethodPatch, Route: mobileSessionPath, Fields: []string{"name"}},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/pin", Fields: []string{}},
	{Managed: true, Method: http.MethodDelete, Route: mobileSessionPath + "/pin", Fields: []string{}},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileSessionPath + "/archive",
		Fields:  []string{},
		Query:   []string{"stop", "processes", "with_children"},
	},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/unarchive", Fields: []string{}},
	{
		Managed: true,
		Method:  http.MethodDelete,
		Route:   mobileSessionPath,
		Fields:  []string{},
		Query:   []string{"processes", "with_children"},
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
		Fields:  []string{"with_children"},
	},
	{Managed: true, Method: http.MethodPost, Route: mobileSessionPath + "/fork", Fields: []string{
		"message_id",
		"name",
		"idempotency_key",
		"expected_epoch",
		"expected_generation",
		"expected_max_sequence",
	}},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/descendants"},
	// Labels: a phone assigns the labels that the computer defines.
	{Managed: true, Method: http.MethodGet, Route: "/api/session-labels"},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/labels"},
	{Managed: true, Method: http.MethodPatch, Route: mobileSessionPath + "/labels", Fields: []string{
		"expected_revision",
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
		Fields:  []string{"text", "message_id", "idempotency_key"},
	},
	{
		Managed: true,
		Method:  http.MethodPost,
		Route:   mobileQueueEntryPath + "/steer",
		Fields:  []string{"text", "message_id", "idempotency_key", "expected_turn_id"},
	},
	{Managed: true, Method: http.MethodDelete, Route: mobileQueueEntryPath, Fields: []string{}},
	// Runtime. The computer keeps the ACP options of the session, so a phone never sends them.
	{Managed: true, Method: http.MethodGet, Route: "/api/mobile/runtime-options"},
	{
		Managed: true,
		Method:  http.MethodPut,
		Route:   mobileSessionPath + "/runtime",
		Fields:  []string{"expected_revision", "runtime"},
		Nested:  map[string][]string{"runtime": {"provider", "model", "reasoning_effort", "speed"}},
	},
	{
		Managed: true,
		Method:  http.MethodDelete,
		Route:   mobileSessionPath + "/runtime",
		Fields:  []string{},
		Query:   []string{"expected_revision"},
	},
	// Changes and usage. "base" could name any commit and "reveal" shows secrets, so both stay out.
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/changes", Query: []string{"scope"}},
	{
		Managed: true,
		Method:  http.MethodGet,
		Route:   mobileSessionPath + "/changes/patches",
		Query:   []string{"scope", "revision", "path", "old_path"},
	},
	{Managed: true, Method: http.MethodGet, Route: mobileSessionPath + "/usage"},
}
