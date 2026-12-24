package corecmds

import "github.com/compozy/compozy/internal/cmdpalette"

// caseCommands open the two case screens. They live in the dashboard window and have no app of
// their own, so no app command reaches them.
func caseCommands() []cmdpalette.Descriptor {
	open := func(id cmdpalette.CommandID, title, icon, pathname string, keywords ...string) cmdpalette.Descriptor {
		command := coreDescriptor(id, title, coreSectionApps, icon, cmdpalette.Action{
			Kind: cmdpalette.ActionKindNavigate,
			App:  coreAppDashboard,
			Args: map[string]any{coreArgPathname: pathname},
		})
		command.Keywords = keywords
		return command
	}
	return []cmdpalette.Descriptor{
		open("cases.open", "Cases", coreIconRoute, "/cases", "case", "activity", "issue", "outcome"),
		open(
			"cases.quiet_heartbeats", "Quiet heartbeats", coreIconActivity, "/quiet-heartbeats",
			"heartbeat", "activity", "check-in", "quiet",
		),
	}
}
