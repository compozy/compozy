package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// heartbeatSourceStateText puts the warnings and errors of each running source under the catalog. They belong
// to the instances of the agent, so a failed read of those says so and keeps the catalog.
func heartbeatSourceStateText(cmd *cobra.Command, base DaemonClient, agent, workspace string) string {
	client, ok := base.(agentInstancesClient)
	if !ok {
		return ""
	}
	instances, err := matchingAgentInstances(cmd, client, agent, workspace, false)
	if err != nil {
		return fmt.Sprintf(humanLabel("Source status is unavailable: %s\n"), humanCLIErrorText(err))
	}
	var out strings.Builder
	for i := range instances {
		instance := &instances[i]
		if text := instanceSourcesText(instance.Sources); text != "" {
			// A strings.Builder never fails.
			fmt.Fprintf(&out, "\n%s %s\n%s", humanLabel("Instance"), instance.ID, text)
		}
	}
	return out.String()
}
