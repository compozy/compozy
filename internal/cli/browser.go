package cli

import (
	"net/http"
	"strings"

	"github.com/spf13/cobra"
)

const (
	browserTabsPath         = "/api/workspaces/:workspace_id/browsers"
	browserTabPath          = browserTabsPath + "/:tab_id"
	browserTabReady         = "ready"
	browserClosed           = "closed"
	browserCloseOp          = "close"
	browserBulkCloseOp      = "bulk-close"
	browserReopenOp         = "reopen"
	browserUpdateOp         = "update"
	browserSessionFlag      = "session"
	browserMineFlag         = "mine"
	browserGroupFlag        = "group"
	browserProfilesKey      = "profiles"
	browserProfileCreateOp  = "profile-create"
	browserProfileClearOp   = "profile-clear"
	browserImportSourcesOp  = "import-sources"
	browserProfileImportOp  = "profile-import"
	browserJournalExportOp  = "journal-export"
	browserLoginResolveOp   = "login-resolve"
	browserVaultPutOp       = "vault-put"
	browserVaultDeleteOp    = "vault-delete"
	browserUploadsOp        = "uploads"
	browserDownloadOp       = "download"
	browserTrustOp          = "certificate-trust"
	browserNavigateOp       = "navigate"
	browserControlOp        = "control"
	browserArtifactOp       = "artifact"
	browserProfilesPath     = "/api/browser-profiles"
	browserVaultPolicyPath  = "/api/browser-vault-policies"
	browserTabField         = "tab"
	browserProfileField     = "browser_profile"
	browserAllowOriginField = "allow_origin"
)

type browserCommandSpec struct {
	op, use, short, method, path, fields string
}

var browserCommands = []browserCommandSpec{
	{
		cliRuntimeKey,
		"runtime <tab_id> <runtime>",
		"Switch the browser runtime for a profile.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/runtime",
		cliOutputScopeKey,
	},
	{
		"servers",
		"servers",
		"List local servers for this project or User.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browser-servers",
		"",
	},
	{
		browserProfilesKey, cliListVerb, "List browser profiles for the active CompozyOS profile.", http.MethodGet,
		browserProfilesPath, "",
	},
	{
		browserProfileCreateOp,
		"create",
		"Create a named browser profile.",
		http.MethodPost,
		browserProfilesPath,
		"browser_profile name",
	},
	{
		browserProfileClearOp,
		"clear",
		"Clear data for a browser profile.",
		http.MethodPost,
		"/api/browser-profiles/:id/clear",
		browserProfileField,
	},
	{
		"profile-delete",
		loopDeleteKey,
		"Delete a named browser profile.",
		http.MethodDelete,
		"/api/browser-profiles/:id",
		browserProfileField,
	},
	{
		browserImportSourcesOp,
		browserImportSourcesOp,
		"Deprecated: import logins in the Browser app; removed in v0.10.0",
		http.MethodGet,
		"/api/browser/import-sources",
		"",
	},
	{
		browserProfileImportOp,
		"import",
		"Deprecated: import logins in the Browser app; removed in v0.10.0",
		http.MethodPost,
		"/api/browser-profiles/:id/cookies/import",
		"browser_profile source source_profile host_filter confirm import_consent_id",
	},
	{
		"journal-list",
		cliListVerb,
		"List browser journal entries.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browser-journal",
		"tab session_id kind since until cursor limit",
	},
	{
		browserJournalExportOp,
		"export",
		"Save a browser journal archive.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browser-journal/export",
		"tab session_id kind since until format",
	},
	{
		"request-login",
		"request <tab_id>",
		"Ask the operator to sign in.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests",
		"reason expected_url_pattern timeout_seconds",
	},
	{
		"login-get",
		"status <tab_id> <request_id>",
		"Read a login request.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id",
		"",
	},
	{
		"login-ack",
		"ack <tab_id> <request_id>",
		"Acknowledge a login request.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/ack",
		"",
	},
	{
		browserLoginResolveOp,
		"resolve <tab_id> <request_id>",
		"Resolve a login request.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/login-requests/:req_id/resolve",
		cliOutcomeKey,
	},
	{
		"vault-policies",
		cliListVerb,
		"List Vault origin policies.",
		http.MethodGet,
		browserVaultPolicyPath,
		"",
	},
	{
		browserVaultPutOp,
		"set <ref>",
		"Allow a Vault reference on specific origins.",
		http.MethodPut,
		browserVaultPolicyPath,
		browserAllowOriginField,
	},
	{
		browserVaultDeleteOp,
		"delete <ref>",
		"Delete a Vault origin policy.",
		http.MethodDelete,
		browserVaultPolicyPath,
		"",
	},
	{
		browserUploadsOp,
		"upload <tab_id> <file> [files...]",
		"Upload files to a pending file chooser.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/uploads",
		"chooser_id",
	},
	{
		browserDownloadOp,
		"download <tab_id> <download_id>",
		"Save a browser download.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browsers/:tab_id/downloads/:download_id",
		"",
	},
	{
		statusCommandKey,
		statusCommandKey,
		"Read the Chromium installation state and active tab count.",
		http.MethodGet,
		"/api/browser/engine",
		"",
	},
	{
		openCommandKey,
		"open [url]",
		"Open a tab in this project or User. Use ephemeral for a private tab. " +
			"If no window can show a desktop tab, it returns with state dormant. Select it to load the page.",
		http.MethodPost,
		browserTabsPath,
		"browser_profile ephemeral runtime viewport reveal reuse_existing session readiness",
	},
	{
		cliListVerb,
		cliListVerb,
		"List tabs for the selected project or User.",
		http.MethodGet,
		browserTabsPath,
		"cursor limit mine session creator_session_id group state closed",
	},
	{
		cliGetKey,
		"get <tab_id>",
		"Read tab state, pending dialogs and file choosers.",
		http.MethodGet,
		browserTabPath,
		"",
	},
	{
		browserCloseOp,
		"close [tab_id...]",
		"Close tabs by ID, session, group or creator.",
		http.MethodDelete,
		browserTabPath,
		"mine session group",
	},
	{
		browserReopenOp,
		"reopen [tab_id]",
		"Reopen a tab by ID or the last closed tab in a Browser.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/reopen",
		browserSessionFlag,
	},
	{
		browserUpdateOp,
		"update <tab_id>",
		"Pin, mute or move a tab in its group.",
		http.MethodPatch,
		browserTabPath,
		"pinned muted after",
	},
	{browserTrustOp, "trust-certificate <tab-id>", "Trust the certificate shown on this tab.", http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/certificate-trust", "challenge",
	},
	{
		browserNavigateOp,
		"navigate <tab_id> [url]",
		"Navigate a tab, reload it, or move through its history.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/navigate",
		"direction reload readiness timeout_ms",
	},
	{
		browserControlOp,
		"control <take|release> <tab_id>",
		"Take or release control of this tab.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/control",
		"",
	},
	{
		"snapshot",
		"snapshot <tab_id>",
		"Read visible text and element references. Include an image without saving an artifact.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/snapshot",
		"include_image max_bytes",
	},
	{
		"save_screenshot",
		"screenshot <tab_id>",
		"Save a PNG artifact for a persistent tab. Private tabs cannot save screenshots.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/screenshot",
		"",
	},
	{
		"act",
		"act <tab_id>",
		"Interact with a tab. Use a reference from a current snapshot or a selector.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/act",
		"action ref selector x y text secret_ref paths chooser_id values source_ref target_ref key modifiers " +
			"delta_x delta_y viewport color_scheme zoom dialog timeout_ms",
	},
	{
		"wait",
		"wait <tab_id>",
		"Wait for page content, network activity to stop, or available control.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/wait",
		"selector ref text url_includes network_idle control_available timeout_ms",
	},
	{
		"logs",
		"logs <tab_id>",
		"Read console and network events after the specified sequence number.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browsers/:tab_id/logs",
		"kind level failed_only after_seq limit",
	},
	{
		"evaluate",
		"evaluate <tab_id> <expr>",
		"Run JavaScript in this tab with operator approval. Treat the result as untrusted data.",
		http.MethodPost,
		"/api/workspaces/:workspace_id/browsers/:tab_id/evaluate",
		"await_promise timeout_ms",
	},
	{
		installCommandKey,
		installCommandKey,
		"Install the pinned Chromium version.",
		http.MethodPost,
		"/api/browser/engine/install",
		"",
	},
	{
		browserArtifactOp,
		"get <id>",
		"Save the artifact to a new local file.",
		http.MethodGet,
		"/api/workspaces/:workspace_id/browser-artifacts/:id",
		"",
	},
}

func newBrowserCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "browser", Short: "Manage integrated browser tabs"}
	engine := &cobra.Command{Use: "engine", Short: "Manage Chromium"}
	artifact := &cobra.Command{Use: browserArtifactOp, Short: "Retrieve saved browser artifacts"}
	root.AddCommand(engine, artifact, newBrowserSetupCommand(deps), newBrowserLoginsCommand(deps))
	groups := map[string]*cobra.Command{}
	for _, name := range []string{browserProfilesKey, "journal", "login", "vault-policy"} {
		groups[name] = &cobra.Command{Use: name, Short: "Manage browser " + name}
		root.AddCommand(groups[name])
	}
	for _, spec := range browserCommands {
		cmd := newBrowserOperation(deps, spec)
		switch spec.op {
		case browserProfilesKey, browserProfileCreateOp, browserProfileClearOp, "profile-delete",
			browserProfileImportOp, browserImportSourcesOp:
			groups[browserProfilesKey].AddCommand(cmd)
		case "request-login", "login-get", "login-ack", browserLoginResolveOp:
			groups["login"].AddCommand(cmd)
		case "vault-policies", browserVaultPutOp, browserVaultDeleteOp:
			groups["vault-policy"].AddCommand(cmd)
		case "journal-list", browserJournalExportOp:
			groups["journal"].AddCommand(cmd)
		case installCommandKey:
			engine.AddCommand(cmd)
		case browserArtifactOp:
			artifact.AddCommand(cmd)
		default:
			root.AddCommand(cmd)
		}
	}
	return root
}

func (spec browserCommandSpec) profileScoped() bool {
	return strings.HasPrefix(spec.path, browserProfilesPath) || spec.path == browserVaultPolicyPath
}

func newBrowserOperation(deps commandDeps, spec browserCommandSpec) *cobra.Command {
	args := cobra.ExactArgs(strings.Count(spec.use, "<"))
	switch spec.op {
	case browserNavigateOp:
		args = cobra.RangeArgs(1, 2)
	case browserUploadsOp:
		args = cobra.RangeArgs(2, 21)
	case openCommandKey, browserReopenOp:
		args = cobra.MaximumNArgs(1)
	case browserCloseOp:
		args = cobra.ArbitraryArgs
	}
	cmd := &cobra.Command{Use: spec.use, Short: spec.short, Args: args}
	var workspace, out string
	if strings.Contains(spec.path, ":workspace_id") || spec.op == statusCommandKey {
		cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Workspace ID, name or path")
	}
	if spec.profileScoped() {
		cmd.Flags().String(workspaceFlagName, "", "Deprecated. Select the CompozyOS profile instead.")
	}
	if spec.op == browserArtifactOp || spec.op == browserJournalExportOp || spec.op == browserDownloadOp {
		cmd.Flags().StringVar(&out, "out", "", "New file for the artifact")
	}
	addBrowserFlags(cmd, spec.fields)
	if spec.op == openCommandKey {
		cmd.Flags().Lookup("readiness").Usage = "Use load (default), domcontentloaded, network_idle or none. " +
			"Older remote computers reject this flag."
	}
	if spec.op == browserTrustOp {
		mustMarkFlagRequired(cmd, "challenge")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runBrowserOperation(cmd, deps, spec, args, workspace, out)
	}
	return cmd
}

func addBrowserFlags(cmd *cobra.Command, fields string) {
	for name := range strings.FieldsSeq(fields) {
		flag := strings.ReplaceAll(name, "_", "-")
		hint := strings.ReplaceAll(name, "_", " ")
		switch name {
		case listLimitField, "max_bytes", "timeout_ms", "after_seq", "timeout_seconds":
			cmd.Flags().Uint64(flag, 0, hint)
		case "delta_x", "delta_y", "x", "y", "zoom":
			cmd.Flags().Float64(flag, 0, hint)
		case browserMineFlag, browserClosed, "pinned", "muted", "control_available",
			"confirm",
			"ephemeral",
			"reuse_existing",
			"reveal",
			"reload",
			"include_image",
			"network_idle",
			"failed_only",
			"await_promise":
			cmd.Flags().Bool(flag, false, hint)
		case "values", "modifiers", "paths", browserAllowOriginField:
			cmd.Flags().StringArray(flag, nil, hint+" (repeat for each value)")
		case "viewport", "dialog":
			cmd.Flags().String(flag, "", hint+" as JSON")
		default:
			cmd.Flags().String(flag, "", hint)
		}
	}
}
