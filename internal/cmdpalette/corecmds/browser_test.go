package corecmds

import (
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/windowmanager"
)

// Invariant: the core catalog routes browser shortcuts to the correct app or client operation.
func TestBrowserCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should expose all browser actions alongside the existing app command", func(t *testing.T) {
		t.Parallel()
		open := cmdpalette.Action{Kind: cmdpalette.ActionKindNavigate, App: windowmanager.BrowserAppID}
		want := map[cmdpalette.CommandID]cmdpalette.Action{
			"app.open.browser": open,
			"browser.open":     open,
			"browser.new_tab": {
				Kind: cmdpalette.ActionKindNavigate,
				App:  windowmanager.BrowserAppID,
				Args: map[string]any{coreArgPathname: "/browser"},
			},
			"browser.journal": {
				Kind: cmdpalette.ActionKindNavigate,
				App:  windowmanager.BrowserAppID,
				Args: map[string]any{coreArgPathname: "/browser/journal"},
			},
			"browser.clear_profile": {
				Kind: cmdpalette.ActionKindNavigate,
				App:  coreSettingsKey,
				Args: map[string]any{coreArgPathname: "/settings/browser"},
			},
			"browser.annotate":        {Kind: cmdpalette.ActionKindClientOp, Op: "browser.annotate"},
			"browser.toggle_devtools": {Kind: cmdpalette.ActionKindClientOp, Op: "browser.toggle_devtools"},
		}
		got := make(map[cmdpalette.CommandID]cmdpalette.Action)
		for _, command := range mustCommands(t) {
			if command.ID == "app.open.browser" || strings.HasPrefix(string(command.ID), "browser.") {
				got[command.ID] = command.Action
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("browser actions = %#v, want %#v", got, want)
		}
	})
}
