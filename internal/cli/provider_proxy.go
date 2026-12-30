package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type proxyClient interface {
	ProviderProxy(context.Context, string, any) (providerproxy.Status, error)
}

func (c *daemonClient) ProviderProxy(ctx context.Context, action string, body any) (providerproxy.Status, error) {
	method, path := http.MethodGet, "/api/provider-proxy"
	switch action {
	case "connect":
		method = http.MethodPut
	case "on", "off":
		method = http.MethodPatch
	case "disconnect":
		method = http.MethodDelete
	case "check":
		method = http.MethodPost
		path += "/check"
	}
	var result providerproxy.Status
	err := c.doJSON(ctx, method, path, nil, body, &result)
	return result, err
}

func newProviderProxyCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "proxy", Short: "Manage the provider proxy (experimental)"}
	for _, action := range []string{"connect", "status", "check", "on", "off", "disconnect"} {
		var vault, yes bool
		var except []string
		shortText := map[string]string{
			"connect":    "Check and save the provider proxy",
			"status":     "Show the provider proxy state",
			"check":      "Check the provider proxy",
			"on":         "Enable the provider proxy",
			"off":        "Disable the provider proxy",
			"disconnect": "Delete the provider proxy connection",
		}[action]
		cmd := &cobra.Command{
			Use:   action,
			Short: shortText,
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				client, err := clientFromDeps(deps)
				if err != nil {
					return err
				}
				proxy, ok := client.(proxyClient)
				if !ok {
					return cliErrorf("The provider proxy service is unavailable.")
				}
				var body any
				switch action {
				case "connect":
					r := providerproxy.ConnectRequest{
						BaseURL:       args[0],
						KeysFromVault: vault,
						Providers:     map[string]string{},
					}
					for _, id := range except {
						r.Providers[id] = "direct"
					}
					if !vault {
						r.ClientKey, err = proxyPrompt(cmd, "Client key")
						if err != nil {
							return err
						}
						r.ManagementKey, err = proxyPrompt(cmd, "Management key")
						if err != nil {
							return err
						}
					}
					body = r
				case "on", "off":
					on := action == "on"
					body = providerproxy.Patch{Enabled: &on}
				case "disconnect":
					if !yes {
						return cliErrorf("Use --yes to delete the connection.")
					}
				}
				result, err := proxy.ProviderProxy(cmd.Context(), action, body)
				if err != nil {
					return providerUsageCLIError(err)
				}
				return writeCommandOutput(
					cmd,
					outputBundle{
						jsonValue: result,
						human:     func() (string, error) { return renderProxy(action, result), nil },
					},
				)
			},
		}
		if action == "connect" {
			cmd.Use += " <address>"
			cmd.Args = cobra.ExactArgs(1)
			cmd.Flags().BoolVar(&vault, "keys-from-vault", false, "Read the proxy keys from the Vault")
			cmd.Flags().StringSliceVar(&except, "except", nil, "Keep this provider on direct sign-in")
		}
		if action == "disconnect" {
			cmd.Flags().BoolVar(&yes, "yes", false, "Confirm deletion of the address and both keys")
		}
		root.AddCommand(cmd)
	}
	return root
}

func proxyPrompt(cmd *cobra.Command, label string) (string, error) {
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", cliErrorf("Use --keys-from-vault without a terminal.")
	}
	out := cmd.ErrOrStderr()
	fmt.Fprintf(out, "%s: ", humanLabel(label))
	value, err := readHiddenPrompt(
		cmd.Context(),
		f,
		out,
		func() ([]byte, error) { return term.ReadPassword(int(f.Fd())) },
	)
	fmt.Fprintln(out)
	return string(value), err
}

func renderProxy(action string, v providerproxy.Status) string {
	if action == "disconnect" {
		return humanLabel("Disconnected. The address and both keys are deleted.") + "\n"
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	if action == "connect" && v.Version == "" {
		fmt.Fprintln(w, humanLabel("Connected to CLIProxyAPI."))
	} else if action == "connect" {
		fmt.Fprintf(w, humanLabel("Connected to CLIProxyAPI %s.")+"\n", v.Version)
	} else {
		checked := "—"
		if v.CheckedAt != nil {
			checked = fmt.Sprintf(humanLabel("%s ago"), time.Since(*v.CheckedAt).Round(time.Second).String())
		}
		recheck := "off"
		if v.Recheck.Enabled && v.Recheck.Available {
			recheck = "on"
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
	if action == "connect" {
		fmt.Fprintln(w, humanLabel("PROVIDER\tROUTE\tACCOUNTS"))
	} else {
		fmt.Fprintln(w, humanLabel("PROVIDER\tROUTE\tSTATE\tACCOUNTS\tNEXT RETURN"))
	}
	names := map[string]string{"claude": "Claude Code", "codex": "Codex", "agy": "Google Antigravity"}
	for _, p := range v.Providers {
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
		routes := map[string]string{
			"proxy":          "through proxy",
			"direct":         "direct",
			"custom_command": "custom command",
		}
		route := routes[p.ActiveRoute]
		if action == "connect" {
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
	_ = w.Flush()
	for _, p := range v.Providers {
		if p.CommandOverride {
			note := "%s has a custom command that is not necessary:"
			if p.ActiveRoute == "custom_command" {
				note = "%s uses a custom command:"
			}
			fmt.Fprintf(
				&b,
				humanLabel(note)+"\n  compozy config unset providers.%s.command\n",
				names[p.ProviderID],
				p.ProviderID,
			)
		}
	}
	for _, warning := range v.Warnings {
		switch warning {
		case "private_http":
			fmt.Fprintln(&b, humanLabel("Private network HTTP does not encrypt the connection."))
		case "agy_route_unavailable":
			fmt.Fprintln(&b, humanLabel("Google Antigravity cannot use the proxy yet."))
		default:
			if id, ok := strings.CutSuffix(warning, "_needs_sign_in"); ok {
				fmt.Fprintf(&b, humanLabel("Sign in to %s again in CLIProxyAPI.")+"\n", names[id])
			}
		}
	}
	if v.Error != nil {
		fmt.Fprintln(&b, humanLabel(v.Error.Action))
	}
	return b.String()
}
