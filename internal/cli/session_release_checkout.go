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
	err := c.doJSONWithClient(
		ctx,
		http.MethodGet,
		releaseCheckoutPath(id)+"/preview",
		nil,
		nil,
		&view,
		c.streamHTTPClient(),
	)
	return view, err
}

func (c *daemonClient) ReleaseCheckout(
	ctx context.Context,
	id, digest string,
) (contract.ReleaseCheckoutResponse, error) {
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
				return cliErrorf("the daemon client does not support checkout release")
			}
			return runSessionReleaseCheckout(cmd, release, args[0], previewOnly, yes)
		},
	}
	cmd.Flags().BoolVar(&previewOnly, "preview", false, "Show the worktree and changes that would be removed")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the initial release preview")
	return cmd
}

func runSessionReleaseCheckout(
	cmd *cobra.Command,
	client releaseCheckoutClient,
	id string,
	previewOnly, yes bool,
) error {
	ctx := cmd.Context()
	preview, err := client.PreviewReleaseCheckout(ctx, id)
	if err != nil {
		return err
	}
	if previewOnly {
		return writeCommandOutput(cmd, outputBundle{jsonValue: preview, human: func() (string, error) {
			var out strings.Builder
			printReleaseCheckoutPreview(&out, preview, usePortuguese())
			return strings.TrimSuffix(out.String(), "\n"), nil
		}})
	}

	input := bufio.NewReader(cmd.InOrStdin())
	out := cmd.ErrOrStderr()
	for {
		printReleaseCheckoutPreview(out, preview, localizedCommand(cmd))
		if !yes {
			fmt.Fprint(out, commandLabel(cmd, "Remove it? [y/N] "))
			if err := readMoveConfirmation(cmd, input, commandLabel(cmd, "release canceled")); err != nil {
				return err
			}
		}
		result, err := client.ReleaseCheckout(ctx, id, preview.PreviewDigest)
		if err == nil {
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return humanLabel("Removed. The branch stays."), nil
			}})
		}
		stale, ok := errors.AsType[*releaseCheckoutStale](err)
		if !ok {
			return err
		}
		format, err := resolveOutputFormat(cmd)
		if err != nil {
			return err
		}
		if format == OutputJSON || format == OutputJSONL {
			return stale
		}
		fmt.Fprintln(out, stale.Message)
		preview, yes = *stale.Preview, false
	}
}

func printReleaseCheckoutPreview(out io.Writer, preview contract.ReleaseCheckoutPreview, localized bool) {
	if localized {
		files := fmt.Sprintf(humanLabel("%s changed files"), OutputHuman.count(preview.DifferingCount))
		if preview.DifferingCount == 1 {
			files = humanLabel("1 changed file")
		}
		fmt.Fprintf(out, humanLabel("Worktree %s (%s) has %s.\n"), preview.Path, humanBytes(preview.Bytes), files)
	} else {
		fmt.Fprintf(
			out,
			"Worktree %s (%d bytes) has %d changed files.\n",
			preview.Path,
			preview.Bytes,
			preview.DifferingCount,
		)
	}
	for _, file := range preview.DifferingFiles {
		change := strings.ReplaceAll(file.Change, "_", " ")
		if localized {
			change = humanLabel(change)
		}
		fmt.Fprintf(out, "  %s (%s)\n", file.Path, change)
	}
	if count := preview.Ignored.Count; count > 0 {
		switch {
		case !localized:
			fmt.Fprintf(out, "%d ignored items will also be removed.\n", count)
		case count == 1:
			fmt.Fprint(out, humanLabel("1 ignored item will also be removed.\n"))
		default:
			fmt.Fprintf(out, humanLabel("%s ignored items will also be removed.\n"), OutputHuman.count(count))
		}
	}
}

func printMoveIgnoredWarning(cmd *cobra.Command, capture *contract.ComputerMoveCapture, source string) {
	size := moveIgnoredSize(capture.IgnoredBytes)
	localized := localizedCommand(cmd)
	if localized {
		size = strings.Replace(size, ".", ",", 1)
	}
	if capture.IgnoredBytesPartial {
		size = commandLabel(cmd, "at least ") + size
	}
	if localized {
		items := fmt.Sprintf(humanLabel("%s ignored items"), OutputHuman.count(capture.IgnoredEntries))
		if capture.IgnoredEntries == 1 {
			items = humanLabel("1 ignored item")
		}
		fmt.Fprintf(
			cmd.ErrOrStderr(),
			humanLabel("Warning   Removing the worktree deletes %s (%s) on %s.\n"),
			items,
			size,
			source,
		)
		return
	}
	fmt.Fprintf(
		cmd.ErrOrStderr(),
		"Warning   %d ignored items (%s) in the worktree on %s are deleted when the worktree is removed.\n",
		capture.IgnoredEntries,
		size,
		source,
	)
}
