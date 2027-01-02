package cli

type completionArgSpec struct {
	kind completionKind
	file bool
}

type completionCommandSpec struct {
	args     []completionArgSpec
	variadic bool
	// textFlag names the flag that makes the arguments free text, which has no candidate.
	textFlag string
}

func singleArgSpec(kind completionKind) completionCommandSpec {
	return completionCommandSpec{args: []completionArgSpec{{kind: kind}}}
}

func variadicArgSpec(kind completionKind) completionCommandSpec {
	return completionCommandSpec{args: []completionArgSpec{{kind: kind}}, variadic: true}
}

var completionCommandTable = map[string]completionCommandSpec{
	// Browser tab IDs
	"browser close":             variadicArgSpec(kindBrowserTab),
	"browser reopen":            singleArgSpec(kindClosedBrowserTab),
	"browser update":            singleArgSpec(kindBrowserTab),
	"browser trust-certificate": singleArgSpec(kindBrowserTab),

	// Session labels
	"session labels get":          singleArgSpec(kindSession),
	"session labels update":       singleArgSpec(kindSession),
	"session label update":        singleArgSpec(kindSessionLabel),
	"session label archive":       singleArgSpec(kindSessionLabel),
	"session label restore":       singleArgSpec(kindArchivedSessionLabel),
	"session label reorder":       variadicArgSpec(kindSessionLabel),
	"session label-group update":  singleArgSpec(kindSessionLabelGroup),
	"session label-group delete":  singleArgSpec(kindSessionLabelGroup),
	"session label-group reorder": variadicArgSpec(kindSessionLabelGroup),

	// Session commands
	"session stop":               singleArgSpec(kindSession),
	"session remove":             singleArgSpec(kindSession),
	"session status":             singleArgSpec(kindSession),
	"session resume":             singleArgSpec(kindSession),
	"session recap":              singleArgSpec(kindSession),
	"session repair":             singleArgSpec(kindSession),
	"session approve":            singleArgSpec(kindSession),
	"session archive":            singleArgSpec(kindSession),
	"session unarchive":          singleArgSpec(kindSession),
	"session later":              singleArgSpec(kindSession),
	"session resume-later":       singleArgSpec(kindSession),
	"session pin":                singleArgSpec(kindSession),
	"session unpin":              singleArgSpec(kindSession),
	"session mark-seen":          singleArgSpec(kindSession),
	"session mcp":                singleArgSpec(kindSession),
	"session mcp check":          singleArgSpec(kindSession),
	"session commands":           singleArgSpec(kindSession),
	"session compact":            singleArgSpec(kindSession),
	"session continue":           singleArgSpec(kindSession),
	"session fork":               singleArgSpec(kindSession),
	"session changes":            singleArgSpec(kindSession),
	"session inspect":            singleArgSpec(kindSession),
	"session health":             singleArgSpec(kindSession),
	"session soul refresh":       singleArgSpec(kindSession),
	"session clarify pending":    singleArgSpec(kindSession),
	"session clarify answer":     singleArgSpec(kindSession),
	"session goal set":           singleArgSpec(kindSession),
	"session goal replace":       singleArgSpec(kindSession),
	"session goal status":        singleArgSpec(kindSession),
	"session goal pause":         singleArgSpec(kindSession),
	"session goal stop":          singleArgSpec(kindSession),
	"session goal resume":        singleArgSpec(kindSession),
	"session goal clear":         singleArgSpec(kindSession),
	"session input list":         singleArgSpec(kindSession),
	"session input edit":         singleArgSpec(kindSession),
	"session input steer":        singleArgSpec(kindSession),
	"session input cancel":       singleArgSpec(kindSession),
	"session input clear":        singleArgSpec(kindSession),
	"session interactions":       singleArgSpec(kindSession),
	"session pending":            singleArgSpec(kindSession),
	"session link":               singleArgSpec(kindSession),
	"session unlink":             singleArgSpec(kindSession),
	"session move":               singleArgSpec(kindSession),
	"session reorder":            variadicArgSpec(kindSession),
	"session move-to-profile":    {args: []completionArgSpec{{kind: kindSession}, {kind: kindProfile}}},
	"session release-checkout":   singleArgSpec(kindSession),
	"session search":             {args: []completionArgSpec{{kind: kindSession}}, textFlag: sessionSearchAllFlag},
	"session outline":            singleArgSpec(kindSession),
	"session trace":              singleArgSpec(kindSession),
	"session pr":                 singleArgSpec(kindSession),
	"session processes":          singleArgSpec(kindSession),
	"session processes stop":     singleArgSpec(kindSession),
	"session prompt-cancel":      singleArgSpec(kindSession),
	"session prompt":             singleArgSpec(kindSession),
	"session events":             singleArgSpec(kindSession),
	"session history":            singleArgSpec(kindSession),
	"session rename":             singleArgSpec(kindSession),
	"session reparent":           singleArgSpec(kindSession),
	"session rewind":             singleArgSpec(kindSession),
	"session runtime set":        singleArgSpec(kindSession),
	"session runtime clear":      singleArgSpec(kindSession),
	"session panel list":         singleArgSpec(kindSession),
	"session panel read":         singleArgSpec(kindSession),
	"session tool-grant list":    singleArgSpec(kindSession),
	"session tool-grant revoke":  singleArgSpec(kindSession),
	"session side open":          singleArgSpec(kindSession),
	"session side list":          singleArgSpec(kindSession),
	"session side promote":       singleArgSpec(kindSideSession),
	"session side delete":        singleArgSpec(kindSideSessionWithArchived),
	"session subagents":          singleArgSpec(kindSession),
	"session usage":              singleArgSpec(kindSession),
	"session wait":               singleArgSpec(kindSession),
	"session worktree bind":      {args: []completionArgSpec{{kind: kindSession}, {kind: kindWorktree}}},
	"session worktree unbind":    singleArgSpec(kindSession),
	"session attachments upload": {args: []completionArgSpec{{kind: kindSession}, {file: true}}},
	"session folder rename":      singleArgSpec(kindSessionFolder),
	"session folder delete":      singleArgSpec(kindSessionFolder),
	"session folder reorder":     variadicArgSpec(kindSessionFolder),

	// Workspace commands
	"workspace info":             singleArgSpec(kindWorkspace),
	"workspace edit":             singleArgSpec(kindWorkspace),
	"workspace remove":           singleArgSpec(kindWorkspace),
	"workspace archive":          singleArgSpec(kindWorkspace),
	"workspace unarchive":        singleArgSpec(kindWorkspace),
	"workspace move":             singleArgSpec(kindWorkspace),
	"workspace reorder":          variadicArgSpec(kindWorkspace),
	"workspace folder rename":    singleArgSpec(kindWorkspaceFolder),
	"workspace folder delete":    singleArgSpec(kindWorkspaceFolder),
	"workspace approvals allow":  {}, // Declaration ID
	"workspace approvals revoke": {}, // Declaration ID
	"workspace folder reorder":   variadicArgSpec(kindWorkspaceFolder),

	// Agent commands
	"agent info":                        singleArgSpec(kindAgent),
	"agent activity":                    singleArgSpec(kindAgent),
	"agent update":                      singleArgSpec(kindAgent),
	"agent delete":                      singleArgSpec(kindAgent),
	"agent duplicate":                   singleArgSpec(kindAgent),
	"agent soul inspect":                singleArgSpec(kindAgent),
	"agent soul validate":               singleArgSpec(kindAgent),
	"agent soul write":                  singleArgSpec(kindAgent),
	"agent soul delete":                 singleArgSpec(kindAgent),
	"agent soul history":                singleArgSpec(kindAgent),
	"agent soul rollback":               singleArgSpec(kindAgent),
	"agent heartbeat inspect":           singleArgSpec(kindAgent),
	"agent heartbeat validate":          singleArgSpec(kindAgent),
	"agent heartbeat write":             singleArgSpec(kindAgent),
	"agent heartbeat delete":            singleArgSpec(kindAgent),
	"agent heartbeat history":           singleArgSpec(kindAgent),
	"agent heartbeat rollback":          singleArgSpec(kindAgent),
	"agent heartbeat status":            singleArgSpec(kindAgent),
	"agent heartbeat wake":              singleArgSpec(kindAgent),
	"agent heartbeat authority show":    singleArgSpec(kindAgent),
	"agent heartbeat authority approve": singleArgSpec(kindAgent),
	"agent heartbeat authority revoke":  singleArgSpec(kindAgent),
	"agent heartbeat sources":           singleArgSpec(kindAgent),
	"agent heartbeat sources approve":   singleArgSpec(kindAgent),
	"agent heartbeat sources revoke":    singleArgSpec(kindAgent),
	"agent memory archive":              singleArgSpec(kindAgent),
	"agent memory edit":                 singleArgSpec(kindAgent),
	"agent memory forget":               singleArgSpec(kindAgent),
	"agent memory inspect":              singleArgSpec(kindAgent),
	"agent memory add":                  singleArgSpec(kindAgent),
	"agent memory replace":              singleArgSpec(kindAgent),
	"agent memory remove":               singleArgSpec(kindAgent),
	"agent memory write":                singleArgSpec(kindAgent),
	"agent memory validate":             singleArgSpec(kindAgent),
	"agent memory search":               singleArgSpec(kindAgent),
	"agent memory history":              singleArgSpec(kindAgent),
	"agent memory rollback":             singleArgSpec(kindAgent),
	"agent instance create":             singleArgSpec(kindAgent),
	"agent instance show":               singleArgSpec(kindAgent),
	"agent instance pause":              singleArgSpec(kindAgent),
	"agent instance resume":             singleArgSpec(kindAgent),
	"agent instance unarchive":          singleArgSpec(kindAgent),
	"agent instance archive":            singleArgSpec(kindAgent),
	"agent instance adopt":              singleArgSpec(kindAgent),
	"agent instance ensure-main":        singleArgSpec(kindAgent),
	"agent instance clear-main":         singleArgSpec(kindAgent),
	"agent instance reports":            singleArgSpec(kindAgent),
	"agent instance check":              singleArgSpec(kindAgent),
	"agent instance away":               singleArgSpec(kindAgent),
	"agent instance mark-seen":          singleArgSpec(kindAgent),
	"agent instance check-ins":          singleArgSpec(kindAgent),
	"agent instance budget":             singleArgSpec(kindAgent),
	"agent instance checks on":          singleArgSpec(kindAgent),
	"agent instance checks off":         singleArgSpec(kindAgent),
	"agent instance dismiss":            singleArgSpec(kindAgent),
	"agent instance snooze":             singleArgSpec(kindAgent),
	"agent instance unsnooze":           singleArgSpec(kindAgent),
	"agent instance pick":               singleArgSpec(kindAgent),

	"agent instance always-ask":             singleArgSpec(kindAgent),
	"agent instance always-ask add":         singleArgSpec(kindAgent),
	"agent instance always-ask remove":      singleArgSpec(kindAgent),
	"agent instance auto-memory on":         singleArgSpec(kindAgent),
	"agent instance auto-memory off":        singleArgSpec(kindAgent),
	"agent instance decisions":              singleArgSpec(kindAgent),
	"agent instance follow-ups list":        singleArgSpec(kindAgent),
	"agent instance follow-ups add":         singleArgSpec(kindAgent),
	"agent instance follow-ups on":          singleArgSpec(kindAgent),
	"agent instance follow-ups off":         singleArgSpec(kindAgent),
	"agent instance operations":             singleArgSpec(kindAgent),
	"agent instance proposal-kinds":         singleArgSpec(kindAgent),
	"agent instance proposal-kinds release": singleArgSpec(kindAgent),

	"agent instance skill-auto-approve on":  singleArgSpec(kindAgent),
	"agent instance skill-auto-approve off": singleArgSpec(kindAgent),

	"agent instance suspicious-content":         singleArgSpec(kindAgent),
	"agent instance suspicious-content release": singleArgSpec(kindAgent),
	"agent instance suspicious-content dismiss": singleArgSpec(kindAgent),

	// Provider and provider models commands
	"provider inspect":          singleArgSpec(kindProvider),
	"provider auth status":      singleArgSpec(kindProvider),
	"provider auth login":       singleArgSpec(kindProvider),
	"provider models list":      singleArgSpec(kindProvider),
	"provider models set":       {args: []completionArgSpec{{kind: kindProvider}, {kind: kindModel}}},
	"provider models refresh":   singleArgSpec(kindProvider),
	"provider models status":    singleArgSpec(kindProvider),
	"provider usage list":       singleArgSpec(kindProvider),
	"provider usage refresh":    singleArgSpec(kindProvider),
	"provider adapter status":   singleArgSpec(kindProvider),
	"provider adapter check":    singleArgSpec(kindProvider),
	"provider adapter update":   singleArgSpec(kindProvider),
	"provider adapter rollback": singleArgSpec(kindProvider),

	// Profile commands
	"profile use":       singleArgSpec(kindProfile),
	"profile update":    singleArgSpec(kindProfile),
	"profile rename":    singleArgSpec(kindProfile),
	"profile archive":   singleArgSpec(kindProfile),
	"profile unarchive": singleArgSpec(kindProfile),
	"profile delete":    singleArgSpec(kindProfile),

	// Automation job commands
	"automation jobs get":     singleArgSpec(kindAutomation),
	"automation jobs update":  singleArgSpec(kindAutomation),
	"automation jobs delete":  singleArgSpec(kindAutomation),
	"automation jobs trigger": singleArgSpec(kindAutomation),
	"automation jobs history": singleArgSpec(kindAutomation),

	// Worktree commands
	"worktree cancel":      singleArgSpec(kindWorktree),
	"worktree inspect":     singleArgSpec(kindWorktree),
	"worktree status":      singleArgSpec(kindWorktree),
	"worktree remove":      variadicArgSpec(kindWorktree),
	"worktree dismiss":     singleArgSpec(kindWorktree),
	"worktree deliver":     singleArgSpec(kindWorktree),
	"worktree exit":        singleArgSpec(kindWorktree),
	"worktree commit":      singleArgSpec(kindWorktree),
	"worktree push":        singleArgSpec(kindWorktree),
	"worktree pr":          singleArgSpec(kindWorktree),
	"worktree exit-cancel": singleArgSpec(kindWorktree),

	// Extension commands
	"extension remove":        singleArgSpec(kindExtension),
	"extension update":        singleArgSpec(kindExtension),
	"extension enable":        singleArgSpec(kindExtension),
	"extension disable":       singleArgSpec(kindExtension),
	"extension status":        singleArgSpec(kindExtension),
	"extension provenance":    singleArgSpec(kindExtension),
	"extension inventory":     singleArgSpec(kindExtension),
	"extension commands":      singleArgSpec(kindExtension),
	"extension components":    singleArgSpec(kindExtension),
	"extension reload":        {args: []completionArgSpec{{kind: kindExtension}, {file: true}}},
	"extension logs":          singleArgSpec(kindExtension),
	"extension exec":          singleArgSpec(kindExtension),
	"extension secrets set":   singleArgSpec(kindExtension),
	"extension secrets bind":  singleArgSpec(kindExtension),
	"extension secrets list":  singleArgSpec(kindExtension),
	"extension secrets unset": singleArgSpec(kindExtension),
	"extension setup":         singleArgSpec(kindExtension),

	"extension component render": singleArgSpec(kindExtensionComponent),

	// Computer commands
	"computer add-project": singleArgSpec(kindComputer),
	"computer status":      singleArgSpec(kindComputer),
	"computer enable":      singleArgSpec(kindComputer),
	"computer disable":     singleArgSpec(kindComputer),
	"computer remove":      singleArgSpec(kindComputer),
	"computer rename":      singleArgSpec(kindComputer),
	"computer routes":      singleArgSpec(kindComputer),
	"computer update":      singleArgSpec(kindComputer),

	// Browser policy references use the same Vault identifiers as the vault commands.
	"browser vault-policy set":    singleArgSpec(kindVault),
	"browser vault-policy delete": singleArgSpec(kindVault),

	// Vault commands
	"vault get":    singleArgSpec(kindVault),
	"vault put":    singleArgSpec(kindVault),
	"vault delete": singleArgSpec(kindVault),

	// Toolset commands
	"toolsets info": singleArgSpec(kindToolset),
}

const (
	extensionBuildCommand    = "extension build"
	extensionInstallCommand  = "extension install"
	extensionValidateCommand = "extension validate"
)

var completionCommandFileOptOut = map[string]struct{}{
	"browser upload":         {},
	"app open":               {},
	extensionBuildCommand:    {},
	"extension dev":          {},
	extensionInstallCommand:  {},
	"extension publish":      {},
	extensionValidateCommand: {},
	"workspace add":          {},
	"worktree adopt":         {},
}
