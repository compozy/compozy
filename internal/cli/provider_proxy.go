package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	providerProxyConnectAction    = "connect"
	providerProxyDisconnectAction = "disconnect"
	providerProxyOnAction         = "on"
	providerProxyRecheckAction    = "recheck"
	privateHTTPWarning            = "Private network HTTP does not encrypt the connection."
)

type proxyClient interface {
	ProviderProxy(context.Context, string, any) (providerproxy.Status, error)
}

var _ proxyClient = (*daemonClient)(nil)

func (c *daemonClient) ProviderProxy(ctx context.Context, action string, body any) (providerproxy.Status, error) {
	method, path := http.MethodGet, "/api/provider-proxy"
	switch action {
	case providerProxyConnectAction:
		method = http.MethodPut
	case providerProxyOnAction, cliOffValue:
		method = http.MethodPatch
	case providerProxyDisconnectAction:
		method = http.MethodDelete
	case agentInstanceCheckAction:
		method = http.MethodPost
		path += "/check"
	case providerProxyRecheckAction:
		accountID, ok := body.(string)
		if !ok {
			return providerproxy.Status{}, fmt.Errorf(
				"cli: provider proxy recheck requires string account id, got %T",
				body,
			)
		}
		method = http.MethodPost
		path += "/accounts/" + url.PathEscape(accountID) + "/recheck"
		body = nil
	}
	var result providerproxy.Status
	err := c.doJSON(ctx, method, path, nil, body, &result)
	return result, err
}

func newProviderProxyCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "proxy", Short: "Manage the provider proxy (experimental)"}
	actions := []string{
		providerProxyConnectAction,
		statusCommandKey,
		agentInstanceCheckAction,
		providerProxyRecheckAction,
		providerProxyOnAction,
		cliOffValue,
		providerProxyDisconnectAction,
	}
	shortByAction := map[string]string{
		providerProxyConnectAction:    "Check and save the provider proxy",
		statusCommandKey:              "Show the provider proxy state",
		agentInstanceCheckAction:      "Check the provider proxy",
		providerProxyRecheckAction:    "Recheck one provider proxy account",
		providerProxyOnAction:         "Enable the provider proxy",
		cliOffValue:                   "Disable the provider proxy",
		providerProxyDisconnectAction: "Delete the provider proxy connection",
	}
	for _, action := range actions {
		root.AddCommand(newProviderProxyActionCommand(deps, action, shortByAction[action]))
	}
	return root
}

func newProviderProxyActionCommand(deps commandDeps, action, short string) *cobra.Command {
	var vault, yes bool
	var except []string
	cmd := &cobra.Command{
		Use:   action,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProviderProxyAction(cmd, deps, action, args, vault, except, yes)
		},
	}
	switch action {
	case providerProxyConnectAction:
		cmd.Use += " <address>"
		cmd.Args = cobra.ExactArgs(1)
		cmd.Flags().BoolVar(&vault, "keys-from-vault", false, "Read the proxy keys from the Vault")
		cmd.Flags().StringSliceVar(&except, "except", nil, "Keep this provider on direct sign-in")
	case providerProxyRecheckAction:
		cmd.Use += " <account_id>"
		cmd.Args = cobra.ExactArgs(1)
	case providerProxyDisconnectAction:
		cmd.Flags().BoolVar(&yes, "yes", false, "Confirm deletion of the address and both keys")
	}
	return cmd
}

func runProviderProxyAction(
	cmd *cobra.Command,
	deps commandDeps,
	action string,
	args []string,
	vault bool,
	except []string,
	yes bool,
) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	proxy, ok := client.(proxyClient)
	if !ok {
		return cliErrorf("The provider proxy service is unavailable.")
	}
	body, err := providerProxyRequestBody(cmd.Context(), cmd, action, args, vault, except, yes)
	if err != nil {
		return err
	}
	result, err := proxy.ProviderProxy(cmd.Context(), action, body)
	if err != nil {
		return providerUsageCLIError(err)
	}
	permissionMode := loadProviderProxyPermissionMode(cmd.Context(), deps, action)
	return writeCommandOutput(
		cmd,
		outputBundle{
			jsonValue: result,
			human: func() (string, error) {
				if action == providerProxyRecheckAction {
					return renderProxyRecheck(args[0]), nil
				}
				return renderProxyForPermissions(action, result, permissionMode), nil
			},
		},
	)
}

func loadProviderProxyPermissionMode(
	ctx context.Context,
	deps commandDeps,
	action string,
) compozyconfig.PermissionMode {
	if action != providerProxyConnectAction || deps.loadConfig == nil {
		return ""
	}
	cfg, cfgErr := deps.loadConfig()
	if cfgErr != nil {
		// The proxy connection already succeeded; warn non-fatally and omit the optional note.
		slog.WarnContext(
			ctx,
			"cli: load config for provider proxy permission note",
			"error",
			cfgErr,
		)
		return ""
	}
	return cfg.Permissions.Mode
}

func providerProxyRequestBody(
	ctx context.Context,
	cmd *cobra.Command,
	action string,
	args []string,
	vault bool,
	except []string,
	yes bool,
) (any, error) {
	switch action {
	case providerProxyConnectAction:
		acknowledgedPrivateHTTP := false
		if private, valid := compozyconfig.ProviderProxyOrigin(args[0]); valid && private {
			if _, err := fmt.Fprintln(cmd.ErrOrStderr(), humanLabel(privateHTTPWarning)); err != nil {
				return nil, fmt.Errorf("write private network warning: %w", err)
			}
			acknowledgedPrivateHTTP = true
		}
		r := providerproxy.ConnectRequest{
			BaseURL:                args[0],
			KeysFromVault:          vault,
			AcknowledgePrivateHTTP: acknowledgedPrivateHTTP,
			Providers:              map[string]string{},
		}
		for _, id := range except {
			r.Providers[id] = providerproxy.RouteDirect
		}
		if !vault {
			var err error
			r.ClientKey, err = proxyPrompt(ctx, cmd, "Client key")
			if err != nil {
				return nil, err
			}
			r.ManagementKey, err = proxyPrompt(ctx, cmd, "Management key")
			if err != nil {
				return nil, err
			}
		}
		return r, nil
	case providerProxyRecheckAction:
		return args[0], nil
	case providerProxyOnAction, cliOffValue:
		on := action == providerProxyOnAction
		return providerproxy.Patch{Enabled: &on}, nil
	case providerProxyDisconnectAction:
		if !yes {
			return nil, cliErrorf("Use --yes to delete the connection.")
		}
	}
	return nil, nil
}

func proxyPrompt(ctx context.Context, cmd *cobra.Command, label string) (string, error) {
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", cliErrorf("Use --keys-from-vault without a terminal.")
	}
	return readProxyPrompt(
		ctx,
		f,
		cmd.ErrOrStderr(),
		label,
		func() ([]byte, error) { return term.ReadPassword(int(f.Fd())) },
	)
}

func readProxyPrompt(
	ctx context.Context,
	input *os.File,
	out io.Writer,
	label string,
	readPassword func() ([]byte, error),
) (string, error) {
	if _, err := fmt.Fprintf(out, "%s: ", humanLabel(label)); err != nil {
		return "", fmt.Errorf("write proxy prompt: %w", err)
	}
	value, readErr := readHiddenPrompt(ctx, input, out, readPassword)
	_, nlErr := fmt.Fprintln(out)
	if readErr != nil {
		return "", readErr
	}
	if nlErr != nil {
		return "", fmt.Errorf("write proxy prompt newline: %w", nlErr)
	}
	return string(value), nil
}

func renderProxyRecheck(accountID string) string {
	return fmt.Sprintf(humanLabel("Account %s is available again.")+"\n", accountID)
}

func renderProxy(action string, v providerproxy.Status) string {
	return renderProxyForPermissions(action, v, "")
}

func renderProxyForPermissions(
	action string,
	v providerproxy.Status,
	permissionMode compozyconfig.PermissionMode,
) string {
	if action == providerProxyDisconnectAction {
		return humanLabel("Disconnected. The address and both keys are deleted.") + "\n"
	}
	names := map[string]string{
		providerproxy.ProviderClaude: "Claude Code",
		providerproxy.ProviderCodex:  "Codex",
		providerproxy.ProviderAgy:    "Google Antigravity",
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	writeProxyHeader(w, action, v)
	writeProxyProviders(w, action, v.Providers, names)
	// Flush writes into the in-memory strings.Builder, whose Write never fails.
	_ = w.Flush()
	writeProxyNotes(&b, action, v, names, permissionMode)
	return b.String()
}

func writeProxyHeader(w *tabwriter.Writer, action string, v providerproxy.Status) {
	// Writes target an in-memory strings.Builder via tabwriter, so write errors cannot occur.
	switch {
	case action == providerProxyConnectAction && v.Version == "":
		fmt.Fprintln(w, humanLabel("Connected to CLIProxyAPI."))
	case action == providerProxyConnectAction:
		fmt.Fprintf(w, humanLabel("Connected to CLIProxyAPI %s.")+"\n", v.Version)
	default:
		checked := "—"
		if v.CheckedAt != nil {
			checked = fmt.Sprintf(humanLabel("%s ago"), time.Since(*v.CheckedAt).Round(time.Second).String())
		}
		recheck := cliOffValue
		if v.Recheck.Enabled && v.Recheck.Available {
			recheck = providerProxyOnAction
		}
		fmt.Fprintf(
			w,
			"%s\t%s\n%s\t%s\n%s\t%s\n%s\t%s\n%s\t%s\n",
			humanLabel("Address"),
			v.BaseURL,
			humanLabel("State"),
			humanLabel(v.State),
			humanLabel("Version"),
			v.Version,
			humanLabel("Checked"),
			checked,
			humanLabel("Recheck"),
			humanLabel(recheck),
		)
	}
	fmt.Fprintln(w)
}

func writeProxyProviders(
	w *tabwriter.Writer,
	action string,
	providers []providerproxy.ProviderStatus,
	names map[string]string,
) {
	// Writes target an in-memory strings.Builder via tabwriter, so write errors cannot occur.
	if action == providerProxyConnectAction {
		fmt.Fprintln(w, humanLabel("PROVIDER\tROUTE\tACCOUNTS"))
	} else {
		fmt.Fprintln(w, humanLabel("PROVIDER\tROUTE\tSTATE\tACCOUNTS\tNEXT RETURN"))
	}
	routes := map[string]string{
		providerproxy.ActiveRouteProxy:         "through proxy",
		providerproxy.RouteDirect:              providerproxy.RouteDirect,
		providerproxy.ActiveRouteCustomCommand: "custom command",
	}
	for _, p := range providers {
		next, count := "—", "—"
		if p.Pool.ReopensAt != nil {
			next = providerUsageDuration(time.Until(*p.Pool.ReopensAt))
		}
		if p.Pool.Status != providerproxy.Unknown {
			count = fmt.Sprintf(
				humanLabel("%s of %s available"),
				humanNumber(int64(p.Pool.Available)),
				humanNumber(int64(p.Pool.Total)),
			)
		}
		route := routes[p.ActiveRoute]
		if action == providerProxyConnectAction {
			fmt.Fprintf(w, "%s\t%s\t%s\n", names[p.ProviderID], humanLabel(route), count)
			continue
		}
		fmt.Fprintf(
			w,
			"%s\t%s\t%s\t%s\t%s\n",
			names[p.ProviderID],
			humanLabel(route),
			humanLabel(string(p.Pool.Status)),
			count,
			next,
		)
	}
}

func writeProxyNotes(
	b *strings.Builder,
	action string,
	v providerproxy.Status,
	names map[string]string,
	permissionMode compozyconfig.PermissionMode,
) {
	// b is an in-memory strings.Builder, so write errors cannot occur.
	if shouldShowAgyPermissionLimitNote(action, v.Providers, permissionMode) {
		fmt.Fprintln(
			b,
			humanLabel("Google Antigravity works only with approve-all permissions. This limit stays the same."),
		)
	}
	for _, p := range v.Providers {
		if p.CommandOverride {
			note := "%s has a custom command that is not necessary:"
			if p.ActiveRoute == providerproxy.ActiveRouteCustomCommand {
				note = "%s uses the proxy after you remove its custom command:"
			}
			fmt.Fprintf(
				b,
				humanLabel(note)+"\n  compozy config unset providers.%s.command\n",
				names[p.ProviderID],
				p.ProviderID,
			)
		}
	}
	for _, warning := range v.Warnings {
		switch warning {
		case "private_http":
			fmt.Fprintln(b, humanLabel(privateHTTPWarning))
		case providerproxy.WarningAgyNoModels:
			fmt.Fprintln(
				b,
				humanLabel("Google Antigravity keeps direct sign-in because the proxy has no Antigravity models."),
			)
		default:
			if id, ok := strings.CutSuffix(warning, "_needs_sign_in"); ok {
				fmt.Fprintf(b, humanLabel("Sign in to %s again in CLIProxyAPI.")+"\n", names[id])
			}
		}
	}
	if v.Recheck.Reason == providerproxy.RecheckReasonEndpointUnavailable {
		fmt.Fprintln(
			b,
			humanLabel(
				"Automatic account rechecks are off because this CLIProxyAPI version has no verify endpoint.",
			),
		)
	}
	if v.Error != nil {
		fmt.Fprintln(b, humanLabel(v.Error.Action))
	}
}

func shouldShowAgyPermissionLimitNote(
	action string,
	providers []providerproxy.ProviderStatus,
	permissionMode compozyconfig.PermissionMode,
) bool {
	if action != providerProxyConnectAction ||
		permissionMode == "" ||
		permissionMode == compozyconfig.PermissionModeApproveAll {
		return false
	}
	for _, p := range providers {
		if p.ProviderID == providerproxy.ProviderAgy &&
			(p.ActiveRoute == providerproxy.ActiveRouteProxy ||
				p.ActiveRoute == providerproxy.ActiveRouteCustomCommand) {
			return true
		}
	}
	return false
}
