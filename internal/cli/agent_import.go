package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const agentImportPath = "/api/agent-imports"

type importFlags struct {
	from, source, name string
	dryRun, yes        bool
}

func newAgentImportCommand(deps commandDeps) *cobra.Command {
	var f importFlags
	cmd := &cobra.Command{Use: "import", Short: "Preview or import a local agent", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return f.execute(cmd, deps) }}
	cmd.Flags().StringVar(&f.from, "from", "", "Source app (hermes, openclaw, openbot)")
	cmd.Flags().StringVar(&f.source, "source", "", "Source ID from the list of agents")
	cmd.Flags().StringVar(&f.name, "name", "", "Name for the imported agent")
	cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "Show the import plan without saving an agent")
	cmd.Flags().BoolVar(&f.yes, "yes", false, "Import the default selection with routines paused")
	cmd.MarkFlagsMutuallyExclusive("dry-run", "yes")
	return cmd
}

func (f *importFlags) execute(cmd *cobra.Command, deps commandDeps) error {
	if deps.getenv(agentidentity.EnvSessionID) != "" || deps.getenv(agentidentity.EnvAgent) != "" {
		return cliErrorf("Only a person can import agents.")
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	transport, ok := client.(firstTaskClient)
	if !ok {
		return cliErrorf("Agent import is unavailable.")
	}
	ctx := withClientAgentShell(cmd.Context(), deps)
	var sources contract.AgentImportSources
	if err := transport.doJSONWithWait(
		ctx,
		0,
		http.MethodGet,
		agentImportPath+"/sources",
		nil,
		nil,
		&sources,
	); err != nil {
		return err
	}
	var ids, lines []string
	filtered := sources.Sources[:0]
	for _, source := range sources.Sources {
		if f.from != "" && source.Product != f.from || f.source != "" && source.ID != f.source {
			continue
		}
		filtered = append(filtered, source)
		ids = append(ids, source.ID)
		lines = append(lines, source.Product+"  "+source.Name+"  "+source.ID)
	}
	sources.Sources = filtered
	if len(ids) == 0 {
		return cliErrorf("No matching agents found.")
	}
	if len(ids) != 1 || f.from == "" && f.source == "" {
		if f.yes {
			return cliErrorf("Select one agent with --source.")
		}
		return writeFirstTask(cmd, sources, sources.Computer+"\n"+strings.Join(lines, "\n"))
	}
	var plan contract.AgentImportPlan
	request := contract.PlanAgentImportRequest{SourceID: ids[0], Name: f.name}
	if err := transport.doJSONWithWait(
		ctx,
		0,
		http.MethodPost,
		agentImportPath+"/plans",
		nil,
		request,
		&plan,
	); err != nil {
		return err
	}
	summary := importPreview(cmd, sources.Computer, &plan)
	if !f.yes {
		return writeFirstTask(cmd, plan, summary)
	}
	apply := contract.ApplyAgentImportRequest{Digest: plan.Digest}
	for i := range plan.Items {
		if plan.Items[i].Selected {
			apply.Selection = append(apply.Selection, plan.Items[i].ID)
		}
	}
	if len(apply.Selection) == 0 {
		return cliErrorf("The plan has no selected items.")
	}
	var result contract.AgentImportResult
	path := agentImportPath + "/plans/" + url.PathEscape(plan.ID) + "/apply"
	if err := transport.doJSONWithWait(ctx, 0, http.MethodPost, path, nil, apply, &result); err != nil {
		if apiErr, ok := errors.AsType[*daemonAPIError](err); ok && apiErr.payload.Code == "import_changed" {
			var updated contract.AgentImportPlan
			if refreshErr := transport.doJSONWithWait(
				ctx,
				0,
				http.MethodPost,
				agentImportPath+"/plans",
				nil,
				request,
				&updated,
			); refreshErr == nil {
				cmd.PrintErrln(importPreview(cmd, sources.Computer, &updated))
			}
		}
		return err
	}
	summary = fmt.Sprintf(commandLabel(cmd, "Imported %s. Paused routines: %d."), result.Agent, result.PausedRoutines)
	if result.CatalogPending {
		summary += "\n" + commandLabel(cmd, "The catalog update failed. The agent is on disk.")
	}
	if result.ProvenancePending {
		summary += "\n" + commandLabel(cmd, "CompozyOS could not record all imported routines.")
	}
	if len(result.FailedRoutines) > 0 {
		summary += "\n" + commandLabel(cmd, "Failed routines") + "  " + strings.Join(result.FailedRoutines, ", ")
	}
	return writeFirstTask(cmd, result, summary+"\n"+commandLabel(cmd, "The original app can still run these routines."))
}

func importPreview(cmd *cobra.Command, computer string, plan *contract.AgentImportPlan) string {
	lines := []string{computer + "  " + plan.Source.Product + "  " + plan.Source.Name + " → " + plan.Agent}
	for _, in := range []bool{true, false} {
		title := "Stays out"
		if in {
			title = "Enters"
		}
		lines = append(lines, commandLabel(cmd, title))
		for i := range plan.Items {
			item := &plan.Items[i]
			if item.Entered != in {
				continue
			}
			label := item.Title
			if item.Kind == "excluded" {
				label = ""
			}
			reason := importReasons[item.Reason]
			if item.Kind == "routine" && in {
				reason = "Paused"
			}
			lines = append(
				lines,
				fmt.Sprintf(
					"  %s  %s  %s",
					commandLabel(cmd, importKinds[item.Kind]),
					label,
					commandLabel(cmd, reason),
				),
			)
		}
	}
	return strings.Join(
		append(lines, fmt.Sprintf(commandLabel(cmd, "Lines omitted because of secrets: %d"), plan.SecretLines)),
		"\n",
	)
}

var importKinds = map[string]string{
	"instructions": "Instructions",
	"note":         "Note",
	"routine":      "Routine",
	"heartbeat":    "Heartbeat",
	"skill":        "Skill",
	"excluded":     "",
}
var importReasons = map[string]string{
	"included":             "",
	"secret":               "Contains a secret",
	"suspicious":           "Review the content",
	"critical":             "Blocked skill",
	"memory_limit":         "Memory limit",
	"unsupported_schedule": "Unsupported schedule",
	"script":               "Uses a script or monitor",
	"chained":              "Depends on another routine",
	"bundled":              "Bundled skill",
	"permissions":          "Set permissions again",
	"channels":             "Channels and delivery targets",
	"credentials":          "Sign-ins and credentials",
	"history":              "Chat history",
	"settings":             "Provider and model settings",
	"unsupported":          "Unsupported item",
	"too_large":            "Item too large",
	"existing":             "Already present",
	"schedule_changed":     "Review the converted schedule",
}
