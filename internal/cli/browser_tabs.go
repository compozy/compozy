package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/spf13/cobra"
)

func validBrowserCloseSelection(ids []string, mine, session bool) bool {
	if len(ids) > 0 {
		return !mine && !session
	}
	return mine != session
}

func selectBrowserOperation(
	cmd *cobra.Command,
	deps commandDeps,
	spec browserCommandSpec,
	args []string,
) (browserCommandSpec, error) {
	flags := cmd.Flags()
	mine := flags.Changed(browserMineFlag) && flags.Lookup(browserMineFlag).Value.String() == "true"
	session := flags.Changed(browserSessionFlag)
	group := flags.Changed(browserGroupFlag)
	usage := func(message string) (browserCommandSpec, error) {
		return spec, withCommandExitCode(2, cliErrorf(message))
	}
	if mine && !agentIdentityEnvironmentPresent(deps) {
		return usage("--mine needs a session. Use --session or a tab id.")
	}
	if group && (!session || strings.TrimSpace(flags.Lookup(browserGroupFlag).Value.String()) == "") {
		return usage("Specify a group and its Browser with --group and --session.")
	}
	switch spec.op {
	case browserCloseOp:
		if !validBrowserCloseSelection(args, mine, session) {
			return usage("Specify tab IDs, --mine or --session.")
		}
		if len(args) != 1 {
			spec.method, spec.op = http.MethodPost, browserBulkCloseOp
			spec.path = "/api/workspaces/:workspace_id/browser-close"
		}
	case browserReopenOp:
		if len(args) == 0 {
			spec.path = "/api/workspaces/:workspace_id/browser-reopen"
		} else if session {
			return usage("Specify a tab ID or --session.")
		}
	case browserUpdateOp:
		if !flags.Changed("muted") && !flags.Changed("pinned") && !flags.Changed("after") {
			return usage("Specify --muted, --pinned or --after.")
		}
	}
	return spec, nil
}

func browserListOutput(
	cmd *cobra.Command, client browserTransport, path string, query url.Values, raw json.RawMessage,
) error {
	return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
		var page browser.TabPage
		if err := json.Unmarshal(raw, &page); err != nil {
			return "", err
		}
		// The cursor follows immutable IDs. A later page can contain the first pinned tab.
		var tabs []*browser.TabSnapshot
		for {
			for i := range page.Tabs {
				tabs = append(tabs, &page.Tabs[i])
			}
			if page.NextCursor == "" {
				break
			}
			if page.NextCursor <= query.Get("cursor") {
				return "", io.ErrNoProgress
			}
			query.Set("cursor", page.NextCursor)
			page = browser.TabPage{}
			if err := client.doJSON(cmd.Context(), http.MethodGet, path, query, nil, &page); err != nil {
				return "", err
			}
		}
		if query.Get(browserClosed) == toolBoolTrue {
			// Match the order in which browser reopen selects closed tabs.
			slices.SortFunc(tabs, func(a, b *browser.TabSnapshot) int {
				return cmp.Or(b.ClosedAt.Compare(a.ClosedAt), cmp.Compare(b.TabID, a.TabID))
			})
		} else {
			slices.SortFunc(tabs, compareBrowserTabs)
		}
		if cmd.Flags().Changed(listLimitField) {
			limit, err := cmd.Flags().GetUint64(listLimitField)
			if err != nil {
				return "", err
			}
			tabs = tabs[:min(limit, uint64(len(tabs)))]
		}
		return browserTabTable(tabs), nil
	}})
}

func compareBrowserTabs(a, b *browser.TabSnapshot) int {
	if a.Pinned != b.Pinned {
		if a.Pinned {
			return -1
		}
		return 1
	}
	rank := func(g browser.TabGroup) int {
		if g.Key == "operator" {
			return -1
		}
		return g.Order
	}
	return cmp.Or(
		cmp.Compare(rank(a.Group), rank(b.Group)),
		cmp.Compare(a.Position, b.Position),
		cmp.Compare(a.TabID, b.TabID),
	)
}

func browserOperationOutput(cmd *cobra.Command, op string, raw json.RawMessage) error {
	switch op {
	case cliGetKey:
		return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				return "", err
			}
			var stream *browser.StreamStats
			if b := fields["stream"]; b != nil {
				if err := json.Unmarshal(b, &stream); err != nil {
					return "", err
				}
				delete(fields, "stream")
			}
			var waiting *browser.ServerWait
			if b := fields["waiting_for_server"]; b != nil {
				if err := json.Unmarshal(b, &waiting); err != nil {
					return "", err
				}
				delete(fields, "waiting_for_server")
			}
			data, err := json.MarshalIndent(fields, "", "  ")
			if err != nil {
				return "", err
			}
			output := string(data)
			if stream != nil {
				output += "\n" + browserStreamLine(stream)
			}
			if waiting != nil {
				output += "\n" + fmt.Sprintf(
					humanLabel("Waiting  %s since %s"),
					waiting.Address,
					waiting.Since.Local().Format(time.TimeOnly),
				)
			}
			return output, nil
		}})
	case browserReopenOp:
		return writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
			var tab browser.TabSnapshot
			if err := json.Unmarshal(raw, &tab); err != nil {
				return "", err
			}
			return fmt.Sprintf(humanLabel("Reopened %s  %s"), tab.TabID, tab.URL), nil
		}})
	case browserBulkCloseOp:
		var result browser.BulkCloseResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return err
		}
		if err := writeCommandOutput(cmd, outputBundle{jsonValue: raw, human: func() (string, error) {
			return browserCloseSummary(result), nil
		}}); err != nil {
			return err
		}
		if len(result.Failed) != 0 {
			return withCommandExitCode(1, cliErrorf("The daemon could not close all selected tabs."))
		}
		return nil
	default:
		return browserOutput(cmd, raw)
	}
}

func browserStreamLine(stream *browser.StreamStats) string {
	density, fps := fmt.Sprintf("%.3g", stream.Density), fmt.Sprintf("%.1f", stream.FPS)
	if usePortuguese() {
		density = strings.ReplaceAll(density, ".", ",")
		fps = strings.ReplaceAll(fps, ".", ",")
	}
	return fmt.Sprintf(
		humanLabel("Stream   density %s · %d×%d · %s of %d fps · %d dropped · input p95 %d ms"),
		density,
		stream.Width,
		stream.Height,
		fps,
		stream.MaxFPS,
		stream.FramesDropped,
		stream.InputP95MS,
	)
}

func browserCloseSummary(result browser.BulkCloseResult) string {
	var lines []string
	switch len(result.Closed) {
	case 0:
		if len(result.Failed) == 0 {
			return humanLabel("No tabs to close.")
		}
	case 1:
		lines = append(lines, humanLabel("Closed 1 tab."))
	default:
		lines = append(lines, fmt.Sprintf(humanLabel("Closed %s tabs."), OutputHuman.count(len(result.Closed))))
	}
	for _, failure := range result.Failed {
		lines = append(lines, fmt.Sprintf("%s  %s  %s", failure.TabID, failure.Code, humanLabel(failure.Message)))
	}
	return strings.Join(lines, "\n")
}

func browserTabTable(tabs []*browser.TabSnapshot) string {
	_, headers := humanTableLabels("", []string{"TAB", "GROUP", cliStateHeader, "CONTROL", "URL"})
	rows := [][]string{headers}
	for _, tab := range tabs {
		label := tab.Group.Label
		if tab.Group.Key == "operator" {
			label = humanLabel("You")
		} else if label == "" {
			label = tab.Group.Key
		}
		state := string(tab.State)
		switch state {
		case browserTabReady:
			state = "awake"
		case "dormant":
			state = "asleep"
		case browserClosed:
			state = OutputHuman.domainLabel("browser.", state)
		}
		control := tab.Control.Owner
		switch {
		case control == "" || control == browser.Unclaimed:
			control = "-"
		case tab.Viewer != nil && tab.Viewer.Driving || control == "human:operator":
			control = humanLabel("you")
		}
		rows = append(rows, []string{tab.TabID, sanitizeCompletionField(label), humanLabel(state), control, tab.URL})
	}
	widths := humanTableColumnWidths(rows)
	var out strings.Builder
	for _, row := range rows {
		writeHumanTableRow(&out, row, widths)
	}
	return strings.TrimSuffix(out.String(), "\n")
}
