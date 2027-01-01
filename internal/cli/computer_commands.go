package cli

import (
	"strings"

	"github.com/spf13/cobra"
)

// A line names a command and covers its subcommands. A group with both kinds has no line of its own, so
// each of its commands needs one. A command without a line refuses --computer.

// selectedComputerCommands act on the computer that --computer names.
const selectedComputerCommands = `
agent
app-token
approvals
automation
browser
case
cmd-palette
config apply-history
config reload
desktop
doctor
drain
extension commands
extension component
extension components
extension disable
extension enable
extension exec
extension install
extension inventory
extension list
extension logs
extension provenance
extension remove
extension removed
extension restore
extension search
extension secrets
extension setup
extension status
extension update
first-task
hooks
layout
layout-profile
logs
loop
marketplace
mcp
me
notify
observe
onboarding
process
profile
provider adapter
provider auth status
provider list
provider models
provider proxy status
provider usage
resource
roles
scheduler
secret
session
skill disable
skill enable
skill expose
skill info
skill list
skill sources
skill unexpose
skill view
skill where
spawn
status
support
terminal
tool
toolsets
undrain
vault delete
vault get
vault list
vault put
window
workspace
worktree
`

// thisComputerCommands read or change only this computer.
const thisComputerCommands = `
__internal
account
app
browser setup
completion
computer
config check
config edit
config get
config list
config path
config set
config show
config unset
config validate
credential
daemon
doc
extension build
extension dev
extension init
extension publish
extension reload
extension validate
help
install
native-apps
open
provider auth login
provider inspect
provider proxy check
provider proxy connect
provider proxy disconnect
provider proxy off
provider proxy on
provider proxy recheck
remote
service
skill create
tasks-archive
tool mcp
uninstall
update
vault key
version
whoami
`

type computerScope int

const (
	unknownComputerScope computerScope = iota
	selectedComputerScope
	thisComputerScope
)

// commandComputerScope reads the line that is nearest to the command.
func commandComputerScope(verb string) computerScope {
	for verb != "" {
		line := "\n" + verb + "\n"
		if strings.Contains(thisComputerCommands, line) {
			return thisComputerScope
		}
		if strings.Contains(selectedComputerCommands, line) {
			return selectedComputerScope
		}
		verb = verb[:max(strings.LastIndexByte(verb, ' '), 0)]
	}
	return unknownComputerScope
}

// commandVerb returns the command path without the program name.
func commandVerb(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

// otherComputerSelected reports that --computer names a computer other than this one.
func otherComputerSelected(deps commandDeps) bool {
	if deps.computerTarget == nil {
		return false
	}
	selection, selected := deps.computerTarget()
	return selected && selection != localComputer
}
