package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
)

type releaseCheckoutClient interface {
	PreviewReleaseCheckout(context.Context, string) (contract.ReleaseCheckoutPreview, error)
	ReleaseCheckout(context.Context, string, string) (contract.ReleaseCheckoutResponse, error)
}

type releaseCheckoutStale struct {
	Message string                           `json:"error"`
	Code    string                           `json:"code"`
	Preview *contract.ReleaseCheckoutPreview `json:"preview"`
}

func (e *releaseCheckoutStale) Error() string { return e.Message }

func parseReleaseCheckoutStale(status int, _ string, body []byte) (bool, error) {
	if status != http.StatusConflict {
		return false, nil
	}
	var reply releaseCheckoutStale
	if json.Unmarshal(body, &reply) != nil || reply.Code != "release_preview_stale" || reply.Preview == nil {
		return false, nil
	}
	return true, &reply
}

func releaseCheckoutPath(id string) string {
	return "/api/sessions/" + url.PathEscape(id) + "/release-checkout"
}

func (c *daemonClient) PreviewReleaseCheckout(ctx context.Context, id string) (contract.ReleaseCheckoutPreview, error) {
	var view contract.ReleaseCheckoutPreview
	err := c.doJSONWithClient(ctx, http.MethodGet, releaseCheckoutPath(id)+"/preview", nil, nil, &view, c.streamHTTPClient())
	return view, err
}

func (c *daemonClient) ReleaseCheckout(ctx context.Context, id, digest string) (contract.ReleaseCheckoutResponse, error) {
	var result contract.ReleaseCheckoutResponse
	err := c.doJSONWithClient(ctx, http.MethodPost, releaseCheckoutPath(id), nil,
		contract.ReleaseCheckoutRequest{PreviewDigest: digest}, &result, c.streamHTTPClient())
	return result, err
}

func newSessionReleaseCheckoutCommand(deps commandDeps) *cobra.Command {
	var previewOnly, yes bool
	cmd := &cobra.Command{
		Use: "release-checkout <session>", Short: "Release a worktree kept by a moved session",
		Long: releaseCheckoutLong, Example: releaseCheckoutExample,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			release, ok := client.(releaseCheckoutClient)
			if !ok {
				return errors.New("the daemon client does not support checkout release")
			}
			return runSessionReleaseCheckout(cmd, release, args[0], previewOnly, yes)
		},
	}
	cmd.Flags().BoolVar(&previewOnly, "preview", false, "Show the worktree and changes that would be removed")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the initial release preview")
	return cmd
}

func runSessionReleaseCheckout(cmd *cobra.Command, client releaseCheckoutClient, id string, previewOnly, yes bool) error {
	ctx := cmd.Context()
	preview, err := client.PreviewReleaseCheckout(ctx, id)
	if err != nil {
		return err
	}
	if previewOnly {
		return writeCommandOutput(cmd, outputBundle{jsonValue: preview, human: func() (string, error) {
			var out strings.Builder
			printReleaseCheckoutPreview(&out, preview)
			return strings.TrimSuffix(out.String(), "\n"), nil
		}})
	}

	input := bufio.NewReader(cmd.InOrStdin())
	out := cmd.ErrOrStderr()
	for {
		printReleaseCheckoutPreview(out, preview)
		if !yes {
			fmt.Fprint(out, "Remove it? [y/N] ")
			answer, _ := input.ReadString('\n')
			switch strings.ToLower(strings.TrimSpace(answer)) {
			case "y", "yes":
			default:
				return withCommandExitCode(3, errors.New("Release cancelled."))
			}
		}
		result, err := client.ReleaseCheckout(ctx, id, preview.PreviewDigest)
		if err == nil {
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return "Removed. The branch stays.", nil
			}})
		}
		stale, ok := errors.AsType[*releaseCheckoutStale](err)
		if !ok {
			return err
		}
		format, _ := resolveOutputFormat(cmd)
		if format == OutputJSON || format == OutputJSONL {
			return stale
		}
		fmt.Fprintln(out, stale.Message)
		preview, yes = *stale.Preview, false
	}
}

func printReleaseCheckoutPreview(out io.Writer, preview contract.ReleaseCheckoutPreview) {
	fmt.Fprintf(out, "Worktree %s (%d bytes) has %d changed files.\n", preview.Path, preview.Bytes, preview.DifferingCount)
	for _, file := range preview.DifferingFiles {
		fmt.Fprintf(out, "  %s (%s)\n", file.Path, strings.ReplaceAll(file.Change, "_", " "))
	}
	if preview.Ignored.Count > 0 {
		fmt.Fprintf(out, "%d ignored items will also be removed.\n", preview.Ignored.Count)
	}
}
