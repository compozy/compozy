package corecmds

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/windowmanager"
)

// Suite: core command absorption.
// Invariant: every daemon window action and every settings destination has exactly one canonical descriptor.
func TestProviderAbsorption(t *testing.T) {
	t.Parallel()

	t.Run("Should include every window-manager action exactly once [UT-002]", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		counts := make(map[cmdpalette.CommandID]int, len(commands))
		for _, command := range commands {
			counts[command.ID]++
		}
		retired := map[cmdpalette.CommandID]bool{
			"window.toggle_floating": true, "window.zoom": true, "window.resize": true, "layout.frame_resize": true,
			"window.stack.group": true, "window.stack.reorder": true, "window.stack.set_active": true,
		}
		for _, windowManagerID := range windowmanager.CommandIDs() {
			id := cmdpalette.CommandID(windowManagerID)
			if retired[id] {
				if counts[id] != 0 {
					t.Errorf("retired command %q remains visible", id)
				}
				continue
			}
			if counts[id] != 1 {
				t.Errorf("command %q count = %d, want 1", id, counts[id])
			}
		}
	})

	// Invariant: each session-window shortcut resolves to a real palette client operation (catalog owner).
	t.Run("Should catalog the session window toggles with their default shortcuts", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		cases := []struct {
			id    cmdpalette.CommandID
			title string
			want  windowmanager.ShortcutBinding
		}{
			{
				"session.side.toggle",
				"Toggle side chats",
				windowmanager.ShortcutBinding{"meta+alt+KeyS", "control+alt+KeyS"},
			},
			{
				"session.panel.toggle",
				"Toggle session panel",
				windowmanager.ShortcutBinding{"meta+alt+KeyP", "control+alt+KeyP"},
			},
			{
				"session.terminal.toggle",
				"Toggle session terminal",
				windowmanager.ShortcutBinding{"meta+alt+KeyT", "control+alt+KeyT"},
			},
		}
		for _, tc := range cases {
			index := slices.IndexFunc(
				commands,
				func(command cmdpalette.Descriptor) bool { return command.ID == tc.id },
			)
			if index < 0 {
				t.Fatalf("%s is missing from the command catalog", tc.id)
			}
			command := commands[index]
			if command.Title != tc.title || command.Action.Kind != cmdpalette.ActionKindClientOp ||
				command.Action.Op != string(tc.id) {
				t.Fatalf("%s = %+v", tc.id, command)
			}
			if !slices.Equal(windowmanager.DefaultKeymap()[string(command.ID)], tc.want) {
				t.Fatalf("%s lost its default shortcuts", tc.id)
			}
		}
	})

	t.Run("Should expose Terminal as its own navigable app", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		terminal := byID["app.open.terminal"]
		if terminal.Title != "Open Terminal" || terminal.Action.Kind != cmdpalette.ActionKindNavigate ||
			terminal.Action.App != "terminal" || !slices.Contains(terminal.Keywords, "terminal") {
			t.Fatalf("app.open.terminal = %#v, want canonical Terminal navigation", terminal)
		}
		session := byID["app.open.session"]
		if slices.Contains(session.Keywords, "terminal") {
			t.Fatalf("app.open.session keywords = %#v, want no terminal alias", session.Keywords)
		}
	})

	t.Run("Should register Browser as a navigable app the window manager keeps", func(t *testing.T) {
		t.Parallel()
		if !RegisteredApp("browser") {
			t.Fatal("Browser is absent from the app inventory")
		}
		if !slices.ContainsFunc(mustCommands(t), func(command cmdpalette.Descriptor) bool {
			return command.ID == "app.open.browser" && command.Action.Kind == cmdpalette.ActionKindNavigate &&
				command.Action.App == "browser"
		}) {
			t.Fatal("app.open.browser must navigate to Browser")
		}
	})

	t.Run("Should register Usage as a navigable app the window manager keeps", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		index := slices.IndexFunc(commands, func(command cmdpalette.Descriptor) bool {
			return command.ID == "app.open.usage"
		})
		if index < 0 {
			t.Fatal("app.open.usage is missing")
		}
		usage := commands[index]
		if usage.Title != "Open Usage" || usage.Action.Kind != cmdpalette.ActionKindNavigate ||
			usage.Action.App != "usage" {
			t.Fatalf("app.open.usage = %#v, want canonical Usage navigation", usage)
		}
		if !RegisteredApp("usage") {
			t.Fatal("RegisteredApp(usage) = false, want the daemon to keep Usage windows")
		}
	})

	t.Run("Should register Files as the navigable Open project files app", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		index := slices.IndexFunc(commands, func(command cmdpalette.Descriptor) bool {
			return command.ID == "app.open.files"
		})
		if index < 0 {
			t.Fatal("app.open.files is missing")
		}
		files := commands[index]
		if files.Title != "Open project files" || files.Action.Kind != cmdpalette.ActionKindNavigate ||
			files.Action.App != "files" {
			t.Fatalf("app.open.files = %#v, want Open project files navigating the files app", files)
		}
		if !RegisteredApp("files") {
			t.Fatal("RegisteredApp(files) = false, want the daemon to keep Files windows")
		}
	})

	t.Run("Should open the Automations editor with each start preselected [UT-112]", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		expected := map[cmdpalette.CommandID][2]string{
			"automation.create.schedule": {"New scheduled automation", "schedule"},
			"automation.create.event":    {"New automation on an event", "event"},
		}
		for id, want := range expected {
			command, found := byID[id]
			if !found {
				t.Errorf("command %q is missing", id)
				continue
			}
			action := command.Action
			if command.Title != want[0] || action.Kind != cmdpalette.ActionKindNavigate ||
				action.App != "automations" || action.Args["pathname"] != "/automations" ||
				action.Args["create"] != "1" || action.Args["start"] != want[1] {
				t.Errorf("command %q = %#v, want %q opening /automations?create=1&start=%s",
					id, command, want[0], want[1])
			}
		}
	})

	t.Run("Should open the case screens in the dashboard window", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		expected := map[cmdpalette.CommandID][2]string{
			"cases.open":             {"Cases", "/cases"},
			"cases.quiet_heartbeats": {"Quiet heartbeats", "/quiet-heartbeats"},
		}
		for id, want := range expected {
			command, found := byID[id]
			if !found {
				t.Errorf("command %q is missing", id)
				continue
			}
			action := command.Action
			if command.Title != want[0] || action.Kind != cmdpalette.ActionKindNavigate ||
				action.App != "dashboard" || action.Args["pathname"] != want[1] {
				t.Errorf("command %q = %#v, want %q opening %s", id, command, want[0], want[1])
			}
		}
	})

	t.Run("Should give every shell-only palette row a bindable id [UT-002]", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		// ADR-001: rows the shipped palette rendered without an action id and
		// could never bind. They are client operations, so each carries the
		// verbatim reason its context predicate reports when unavailable.
		expected := map[cmdpalette.CommandID]string{
			"shell.sessions.toggle":  "",
			"processes.left_running": "",
		}
		for id, reason := range expected {
			command, ok := byID[id]
			if !ok {
				t.Errorf("command %q missing from the core catalog", id)
				continue
			}
			if command.Action.Kind != cmdpalette.ActionKindClientOp || command.Action.Op != string(id) {
				t.Errorf("command %q action = %#v, want client_op %q", id, command.Action, id)
			}
			if reason == "" {
				if len(command.When) != 0 {
					t.Errorf("command %q when = %#v, want none", id, command.When)
				}
				continue
			}
			if len(command.When) != 1 || command.When[0].Reason != reason {
				t.Errorf("command %q when = %#v, want single predicate reason %q", id, command.When, reason)
			}
		}
	})

	t.Run("Should expose the arrange presets under the Window menu copy", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		expected := map[cmdpalette.CommandID]struct{ title, icon string }{
			"layout.arrange.main-stack": {"Main and stack", "layout-panel-left"},
			"layout.arrange.columns":    {"Columns", "columns-3"},
			"layout.arrange.grid":       {"Grid", "layout-grid"},
			"layout.balance":            {"Balance sizes", "scale"},
		}
		for id, want := range expected {
			command, ok := byID[id]
			if !ok {
				t.Errorf("command %q missing from the core catalog", id)
				continue
			}
			if command.Title != want.title || command.Icon != want.icon {
				t.Errorf("command %q = %q/%q, want %q/%q", id, command.Title, command.Icon, want.title, want.icon)
			}
			if command.Action.Kind != cmdpalette.ActionKindClientOp || command.Action.Op != string(id) {
				t.Errorf("command %q action = %#v, want client_op %q", id, command.Action, id)
			}
			// A preset has nothing to lay out without a peer: it reads disabled
			// with the reason instead of running as a no-op.
			if len(command.When) != 1 || command.When[0].Key != cmdpalette.ContextDesktopWindowCount ||
				command.When[0].Operator != cmdpalette.PredicateGreaterThanOrEqual ||
				command.When[0].Value != 2 || command.When[0].Reason != "needs two windows on this desktop" {
				t.Errorf("command %q when = %#v, want two windows on this desktop", id, command.When)
			}
		}
	})

	t.Run("Should require a split member for unsplit, root-edge moves and swaps", func(t *testing.T) {
		t.Parallel()
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor)
		for _, command := range mustCommands(t) {
			byID[command.ID] = command
		}
		want := []cmdpalette.Predicate{
			{Key: cmdpalette.ContextWindowStacked, Value: true, Reason: "needs a window in a split"},
		}
		for _, id := range []cmdpalette.CommandID{
			"window.unsplit", "window.tile.left", "window.tile.right", "window.tile.top", "window.tile.bottom",
			"window.swap.left", "window.swap.right", "window.swap.up", "window.swap.down",
		} {
			command, ok := byID[id]
			if !ok || !reflect.DeepEqual(command.When, want) {
				t.Errorf("command %q predicates = %#v, want %#v", id, command.When, want)
			}
		}
	})

	t.Run("Should give every desktop slot a move-window command gated only on an attached shell", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		keymap := windowmanager.DefaultKeymap()
		for slot := 1; slot <= 9; slot++ {
			id := cmdpalette.CommandID(fmt.Sprintf("window.move_to_desktop.%d", slot))
			command, ok := byID[id]
			if !ok {
				t.Errorf("command %q missing from the core catalog", id)
				continue
			}
			if command.Title != fmt.Sprintf("Move window to desktop %d", slot) {
				t.Errorf("command %q title = %q", id, command.Title)
			}
			if command.Action.Kind != cmdpalette.ActionKindClientOp || command.Action.Op != string(id) {
				t.Errorf("command %q action = %#v, want client_op %q", id, command.Action, id)
			}
			// An attached client always has a focused window, so no predicate narrows it further.
			if len(command.When) != 0 || command.AvailabilityExempt {
				t.Errorf("command %q when = %#v exempt = %t, want only the attached-shell gate",
					id, command.When, command.AvailabilityExempt)
			}
			if binding, bindable := keymap[string(id)]; !bindable || len(binding) != 0 {
				t.Errorf("DefaultKeymap()[%q] = %v (bindable %t), want unbound", id, binding, bindable)
			}
		}
	})

	t.Run("Should navigate to every settings route [UT-012]", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		actual := make([]string, 0)
		for _, command := range commands {
			if command.Section != "Settings" {
				continue
			}
			pathname, ok := command.Action.Args["pathname"].(string)
			if !ok {
				t.Fatalf("settings command %q pathname = %#v, want string", command.ID, command.Action.Args["pathname"])
			}
			actual = append(actual, fmt.Sprintf("%s=%s", command.ID, pathname))
		}
		expected := []string{
			"settings.account=/settings/account",
			"settings.appearance=/settings/appearance",
			"settings.attention=/settings/attention",
			"settings.automation=/settings/automation",
			"settings.browser=/settings/browser",
			"settings.computers=/settings/computers",
			"settings.extensions=/settings/extensions",
			"settings.general=/settings/general",
			"settings.hooks=/settings/hooks",
			"settings.labels=/settings/labels",
			"settings.layouts=/settings/layouts",
			"settings.marketplace=/settings/marketplace",
			"settings.mcp=/settings/mcp",
			"settings.observability=/settings/observability",
			"settings.palette=/settings/palette",
			"settings.profiles=/settings/profiles",
			"settings.provider-usage=/settings/provider-usage",
			"settings.providers=/settings/providers",
			"settings.roles=/settings/roles",
			"settings.shortcuts=/settings/shortcuts",
			"settings.skills=/settings/skills",
			"settings.terminal=/settings/terminal",
		}
		slices.Sort(actual)
		if !slices.Equal(actual, expected) {
			t.Fatalf("settings destinations = %#v, want %#v", actual, expected)
		}
	})

	t.Run("Should expose every built-in palette view exactly once", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		want := []string{
			"agents", "automations", "extensions", "loops", "marketplace",
			"profiles", "sessions", "vault", "worktrees",
		}
		actual := make([]string, 0, len(want))
		seen := make(map[string]int, len(want))
		for _, command := range commands {
			if command.Action.Kind != cmdpalette.ActionKindView {
				continue
			}
			actual = append(actual, command.Action.View)
			seen[command.Action.View]++
		}
		slices.Sort(actual)
		if !slices.Equal(actual, want) {
			t.Fatalf("view ids = %#v, want %#v", actual, want)
		}
		for _, viewID := range want {
			if seen[viewID] != 1 {
				t.Errorf("view %q count = %d, want 1", viewID, seen[viewID])
			}
		}
	})

	t.Run("Should expose stable profile actions with canonical handoffs [UT-095]", func(t *testing.T) {
		t.Parallel()
		commands := mustCommands(t)
		byID := make(map[cmdpalette.CommandID]cmdpalette.Descriptor, len(commands))
		for _, command := range commands {
			byID[command.ID] = command
		}
		expectedFlows := map[cmdpalette.CommandID]string{
			"profile.create":    "create",
			"profile.update":    "update",
			"profile.rename":    "rename",
			"profile.archive":   "archive",
			"profile.unarchive": "unarchive",
			"profile.delete":    "delete",
		}
		for _, id := range []cmdpalette.CommandID{
			"profile.use", "profile.create", "profile.update", "profile.rename",
			"profile.archive", "profile.unarchive", "profile.delete",
		} {
			command, found := byID[id]
			if !found {
				t.Errorf("profile command %q is missing", id)
				continue
			}
			if id == "profile.use" {
				if command.Action.Kind != cmdpalette.ActionKindClientOp || command.Action.Op != string(id) {
					t.Errorf("profile.use action = %#v, want canonical client operation", command.Action)
				}
				continue
			}
			if command.Action.Kind != cmdpalette.ActionKindNavigate ||
				command.Action.Args["pathname"] != "/settings/profiles" ||
				command.Action.Args["flow"] != expectedFlows[id] {
				t.Errorf("profile command %q action = %#v, want profiles flow handoff", id, command.Action)
			}
		}
		expectedArguments := map[cmdpalette.CommandID][]string{
			"profile.use":       {"profile"},
			"profile.create":    {"name"},
			"profile.update":    {"profile"},
			"profile.rename":    {"profile", "new_name"},
			"profile.archive":   {"profile"},
			"profile.unarchive": {"profile"},
			"profile.delete":    {"profile"},
		}
		for id, names := range expectedArguments {
			command := byID[id]
			if len(command.Arguments) != len(names) {
				t.Errorf("profile command %q arguments = %#v, want %v", id, command.Arguments, names)
				continue
			}
			for index, name := range names {
				argument := command.Arguments[index]
				if argument.Name != name || !argument.Required || argument.Type != cmdpalette.ArgumentTypeText {
					t.Errorf("profile command %q argument %d = %#v, want required text %q", id, index, argument, name)
				}
			}
		}
		deleteCommand := byID["profile.delete"]
		if !deleteCommand.Destructive || deleteCommand.Confirmation == nil ||
			deleteCommand.Confirmation.Title != "Delete profile?" ||
			deleteCommand.Confirmation.Confirm != "Delete" {
			t.Errorf("profile.delete = %#v, want canonical destructive confirmation", deleteCommand)
		}
	})
}

func mustCommands(t *testing.T) []cmdpalette.Descriptor {
	t.Helper()
	provider, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	commands, err := provider.ProvideCommands(t.Context(), cmdpalette.CatalogRequest{
		ProfileLens: cmdpalette.ScopedProfileLens(cmdpalette.DefaultProfileLensID, "default"),
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("ProvideCommands() error = %v", err)
	}
	return commands
}

// Invariant: the built-in registry hard-cuts retired app commands; provider suite owns registry identity.
func TestAutomationsCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should register one automations app and view with searchable legacy words [IT-020]", func(t *testing.T) {
		t.Parallel()
		count := 0
		for _, command := range mustCommands(t) {
			if _, retired := RetiredCommandID(command.ID); retired {
				t.Fatalf("retired command registered: %s", command.ID)
			}
			if command.ID != "app.open.automations" && command.ID != "palette.view.automations" {
				continue
			}
			count++
			if command.Action.App != "automations" && command.Action.View != "automations" {
				t.Fatalf("action = %+v", command.Action)
			}
			for _, keyword := range []string{"jobs", "triggers", "schedule", "webhook", "event"} {
				if !slices.Contains(command.Keywords, keyword) {
					t.Errorf("%s missing %s", command.ID, keyword)
				}
			}
		}
		if count != 2 {
			t.Fatalf("automations commands = %d", count)
		}
	})
}

func TestAllProjectsCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should expose All projects under the stable scope command ID", func(t *testing.T) {
		t.Parallel()
		for _, command := range mustCommands(t) {
			if command.ID == "scope.global.toggle" {
				if command.Title != "All projects" {
					t.Fatalf("title = %q", command.Title)
				}
				return
			}
		}
		t.Fatal("scope command missing")
	})
}

// Canonical suite: core command catalog; invariant: public aliases resolve to the shipped tab actions.
func TestWindowTabCommandAliases(t *testing.T) {
	t.Run("Should expose live tab commands and resolve retired aliases", func(t *testing.T) {
		t.Parallel()
		for old, current := range map[cmdpalette.CommandID]cmdpalette.CommandID{"window.stack.reorder": "window.tab.reorder", "window.stack.set_active": "window.tab.activate"} {
			replacement, retired := RetiredCommandID(old)
			if !retired || replacement != current || RetiredCommandRemovalRelease(old) != "v0.8.0" {
				t.Fatalf("%s alias=%s retired=%v", old, replacement, retired)
			}
		}
		commands := mustCommands(t)
		for _, id := range []cmdpalette.CommandID{"window.split.right", "window.split.down", "window.unsplit", "window.tab.move_left", "window.tab.move_right", "window.tile.left", "window.tile.right", "window.tile.top", "window.tile.bottom", "window.swap.left", "window.swap.right", "window.swap.up", "window.swap.down"} {
			index := slices.IndexFunc(commands, func(command cmdpalette.Descriptor) bool { return command.ID == id })
			if index < 0 || commands[index].Action.Kind != cmdpalette.ActionKindClientOp ||
				commands[index].Action.Op != string(id) {
				t.Fatalf("missing client action %s", id)
			}
		}
		for _, id := range []cmdpalette.CommandID{"window.merge_all", "window.tab.detach", "window.minimize", "window.zoom", "window.toggle_floating", "window.tile.top-left", "window.tile.top-right", "window.tile.bottom-left", "window.tile.bottom-right"} {
			if slices.ContainsFunc(commands, func(command cmdpalette.Descriptor) bool { return command.ID == id }) {
				t.Fatalf("retired action %s visible", id)
			}
		}
	})
}
