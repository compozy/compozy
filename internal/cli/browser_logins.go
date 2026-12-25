package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/spf13/cobra"
)

const browserRetiredImportWarning = "This command is deprecated. CompozyOS removes it in v0.10.0. " +
	"Start the import in the Browser app, then use compozy browser logins."

// The minor release after the browser login import deletes both operations.
func browserRetiredImport(op string) bool {
	return op == browserProfileImportOp || op == browserImportSourcesOp
}

const (
	browserLoginsPath     = "/api/browser/logins"
	browserLoginsStatusOp = "logins-status"
	browserLoginsChangeOp = "logins-change"
	browserLoginsOn       = "on"
	browserLoginsOff      = "off"
	browserAgentsProfile  = "compozy_agents"
	outstandingFlagName   = "outstanding"
	browserLoginsMissing  = "import your browser logins in the Browser app first"
)

func newBrowserLoginsCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logins",
		Short: "Manage the logins imported from Chrome or Dia",
		Long:  "Manage the logins imported from Chrome or Dia.\nStart the import in the Browser app.",
	}
	cmd.AddCommand(
		newBrowserLoginsStatusCommand(deps),
		newBrowserLoginsSyncCommand(deps),
		newBrowserLoginsRemoveCommand(deps),
	)
	return cmd
}

func newBrowserLoginsStatusCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   statusCommandKey,
		Short: "Show the imported logins and their sync",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := browserClientForOperation(deps, browserLoginsStatusOp)
			if err != nil {
				return err
			}
			if err := bindBrowserCaller(cmd, deps, client, ""); err != nil {
				return err
			}
			raw, status, err := browserLoginsStatus(cmd, client, http.MethodGet, nil)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
				return browserLoginsTable(deps, status), nil
			}})
		},
	}
}

func newBrowserLoginsSyncCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:       "sync <on|off>",
		Short:     "Turn the sync with the source browser on or off",
		Args:      exactOneNonBlankArg(),
		ValidArgs: []string{browserLoginsOn, browserLoginsOff},
		RunE: func(cmd *cobra.Command, args []string) error {
			keep := args[0] == browserLoginsOn
			if !keep && args[0] != browserLoginsOff {
				return withCommandExitCode(2, cliErrorf("Specify on or off."))
			}
			client, err := browserClientForOperation(deps, browserLoginsChangeOp)
			if err != nil {
				return err
			}
			raw, status, err := browserLoginsStatus(
				cmd, client, http.MethodPatch, contract.BrowserLoginImportUpdate{KeepInSync: &keep},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
				if !keep {
					return humanLabel("Keep in sync is off. Imported logins stay in CompozyOS."), nil
				}
				text := humanLabel("Keep in sync is on.")
				if status.LoginImportDetails != nil && status.PausedReason != "" {
					text += "\n" + fmt.Sprintf(humanLabel("The sync is paused (%s)."), status.PausedReason)
				}
				return text, nil
			}})
		},
	}
}

func newBrowserLoginsRemoveCommand(deps commandDeps) *cobra.Command {
	var yes, outstanding bool
	cmd := &cobra.Command{
		Use:   cliRemoveAction,
		Short: "Remove the imported logins from CompozyOS",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := browserClientForOperation(deps, browserLoginsChangeOp)
			if err != nil {
				return err
			}
			if !yes {
				return confirmBrowserLoginsRemoval(cmd, client, outstanding)
			}
			return removeBrowserLogins(cmd, client, outstanding)
		},
	}
	cmd.Flags().BoolVar(&yes, yesFlagName, false, "Confirm the removal")
	cmd.Flags().BoolVar(&outstanding, outstandingFlagName, false, "Finish only the open removals; the import stays")
	return cmd
}

// confirmBrowserLoginsRemoval changes nothing. It always returns an error, because the removal did not run.
func confirmBrowserLoginsRemoval(cmd *cobra.Command, client browserTransport, outstanding bool) error {
	if outstanding {
		return &cliContextError{render: func(format OutputFormat) string {
			return format.label(
				"This finishes only the open removals. The import does not change. Add --yes to continue.",
			)
		}}
	}
	_, status, err := browserLoginsStatus(cmd, client, http.MethodGet, nil)
	if err != nil {
		return err
	}
	sites := 0
	if status.LoginImportDetails != nil {
		sites = status.SiteCount
	}
	return &cliContextError{render: func(format OutputFormat) string {
		return fmt.Sprintf(
			format.label(
				"This removes the logins of %s from CompozyOS. The source browser does not change. Add --yes to continue.",
			),
			format.browserLoginSites(sites),
		)
	}}
}

func removeBrowserLogins(cmd *cobra.Command, client browserTransport, outstanding bool) error {
	// The names come first, so a failed read cannot hide the result of a removal.
	var profiles contract.BrowserProfilesResult
	if err := client.doJSON(cmd.Context(), http.MethodGet, browserProfilesPath, nil, nil, &profiles); err != nil {
		return err
	}
	names := make(map[string]string, len(profiles.Profiles))
	for _, profile := range profiles.Profiles {
		names[profile.ID] = profile.Name
	}
	var query url.Values
	if outstanding {
		query = url.Values{outstandingFlagName: {toolBoolTrue}}
	}
	raw, err := browserLoginsRequest(cmd, client, http.MethodDelete, query, nil)
	if err != nil {
		return err
	}
	var removal contract.BrowserLoginImportRemoval
	if err := json.Unmarshal(raw, &removal); err != nil {
		return err
	}
	if err := writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
		return browserLoginsRemovalSummary(removal, names, outstanding), nil
	}}); err != nil {
		return err
	}
	if len(removal.FailedDestinations) > 0 {
		return cliErrorf("The daemon could not remove the logins from each destination.")
	}
	return nil
}

func browserLoginsRemovalSummary(
	removal contract.BrowserLoginImportRemoval, names map[string]string, outstanding bool,
) string {
	var lines []string
	if !outstanding || removal.RemovedSites > 0 {
		lines = append(lines, fmt.Sprintf(
			humanLabel("Removed the logins of %s from CompozyOS. The source browser did not change."),
			OutputHuman.browserLoginSites(removal.RemovedSites),
		))
	}
	add := func(label, profile, runtime string) {
		name := names[profile]
		switch profile {
		case configDefaultKey, browserAgentsProfile:
			// CompozyOS gives these two names. A person gives each other name.
			name = humanLabel(name)
		}
		lines = append(lines, fmt.Sprintf(
			humanLabel(label), sanitizeCompletionField(cmp.Or(name, profile)), runtime,
		))
	}
	for _, jar := range removal.WaitingDestinations {
		add("%s (%s) finishes before its next page.", jar.BrowserProfile, string(jar.Runtime))
	}
	for _, jar := range removal.FailedDestinations {
		add("%s (%s) failed. It tries again before its next page.", jar.BrowserProfile, string(jar.Runtime))
	}
	if len(lines) == 0 {
		return humanLabel("No removal is open.")
	}
	return strings.Join(lines, "\n")
}

func (format OutputFormat) browserLoginSites(count int) string {
	if count == 1 {
		return format.label("1 site")
	}
	return fmt.Sprintf(format.label("%s sites"), format.count(count))
}

// browserLoginsTable prints only the state for an agent, because the daemon sends nothing else to it.
func browserLoginsTable(deps commandDeps, status contract.BrowserLoginImportStatus) string {
	headers := []string{cliStateHeader}
	row := []string{OutputHuman.domainLabel("browser_logins.", string(status.State))}
	if status.LoginImportDetails != nil {
		headers = append(headers, "SOURCE", "SITES", "KEPT", "SYNC", "LAST SYNC")
		if status.PausedReason != "" {
			row[0] += " (" + string(status.PausedReason) + ")"
		}
		row = append(row, browserLoginsCells(deps, status)...)
	}
	_, headers = humanTableLabels("", headers)
	rows := [][]string{headers, row}
	widths := humanTableColumnWidths(rows)
	var out strings.Builder
	for _, row := range rows {
		writeHumanTableRow(&out, row, widths)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func browserLoginsCells(deps commandDeps, status contract.BrowserLoginImportStatus) []string {
	if status.SourceProfile == nil {
		return []string{"-", "-", "-", "-", "-"}
	}
	sync, last := browserLoginsOff, "-"
	if status.KeepInSync {
		sync = browserLoginsOn
	}
	if status.LastSyncedAt != nil {
		last = fmt.Sprintf(humanLabel("%s ago"), formatAge(deps.now, *status.LastSyncedAt))
	}
	return []string{
		importer.SourceName(status.Source) + " / " + sanitizeCompletionField(status.SourceProfile.Name),
		OutputHuman.count(status.SiteCount),
		OutputHuman.count(status.KeptCount),
		OutputHuman.domainLabel("browser_logins.", sync),
		last,
	}
}

func browserLoginsStatus(
	cmd *cobra.Command,
	client browserTransport,
	method string,
	body any,
) (raw json.RawMessage, status contract.BrowserLoginImportStatus, err error) {
	raw, err = browserLoginsRequest(cmd, client, method, nil, body)
	if err != nil {
		return nil, status, err
	}
	err = json.Unmarshal(raw, &status)
	return raw, status, err
}

func browserLoginsRequest(
	cmd *cobra.Command,
	client browserTransport,
	method string,
	query url.Values,
	body any,
) (raw json.RawMessage, err error) {
	ctx := cmd.Context()
	resp, err := client.doRequestWithCredentials(
		ctx, method, browserLoginsPath, query, body, "", clientAgentCredentials(ctx),
	)
	if err != nil {
		return nil, err
	}
	defer mergeResponseBodyCloseError(&err, resp, method, browserLoginsPath)
	raw, err = io.ReadAll(io.LimitReader(resp.Body, apiErrorBodyLimit))
	if err != nil {
		return nil, wrapCLIError("cli: read browser logins response", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, browserLoginsError(resp.StatusCode, resp.Status, raw)
	}
	return raw, nil
}

// browserLoginsError prints the message with its code, and keeps the code in the JSON error.
func browserLoginsError(statusCode int, status string, body []byte) error {
	var refusal struct {
		Code    browser.ErrorCode `json:"code"`
		Message string            `json:"message"`
	}
	if json.Unmarshal(body, &refusal) != nil || refusal.Code == "" || refusal.Message == "" {
		return readAPIErrorBody(statusCode, status, body)
	}
	message, code := strings.TrimSuffix(redactToolDiagnostic(refusal.Message), "."), string(refusal.Code)
	exit := apiStatusExitCode(statusCode)
	if refusal.Code == browser.ErrorCodeLoginImportMissing {
		message, exit = browserLoginsMissing, 1
	}
	text := func(format OutputFormat) string { return format.label(message) + " (" + code + ")" }
	return withCommandExitCode(exit, &cliContextError{render: text, cause: &daemonAPIError{
		statusCode: statusCode,
		status:     status,
		payload:    contract.ErrorPayload{Error: text(OutputJSON), Code: code},
	}})
}
