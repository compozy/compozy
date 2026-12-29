package cli

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

type sessionMessagesClient interface {
	ListSessionMessages(context.Context, url.Values) (contract.SessionMessagesResponse, error)
}

func (c *daemonClient) ListSessionMessages(
	ctx context.Context,
	query url.Values,
) (contract.SessionMessagesResponse, error) {
	var response contract.SessionMessagesResponse
	err := c.doJSON(ctx, http.MethodGet, contract.SessionMessagesPath, query, nil, &response)
	return response, err
}

func newSessionMessagesCommand(deps commandDeps) *cobra.Command {
	var workspace, since, cursor string
	var all bool
	var limit int
	cmd := &cobra.Command{
		Use:   "messages",
		Short: "List messages received by sessions without message text",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 || limit > 500 {
				return newCLIUsageError("--limit must be between 1 and 500")
			}
			values := url.Values{"limit": {strconv.Itoa(limit)}}
			setTrimmedValue(values, "cursor", cursor)
			if since != "" {
				start, err := messageStart(since, deps.now)
				if err != nil {
					return err
				}
				// A relative time moves between requests. The cursor keeps the first request's time.
				if _, absoluteErr := time.Parse(time.RFC3339Nano, since); cursor == "" || absoluteErr == nil {
					values.Set("since", start.Format(time.RFC3339Nano))
				}
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			reader, ok := client.(sessionMessagesClient)
			if !ok {
				return errors.New(commandLabel(cmd, "Message receipts are unavailable."))
			}
			id := ""
			if !all {
				id, err = resolveOptionalWorkspaceOverride(cmd.Context(), cmd, deps, client, workspace)
				if err != nil {
					return err
				}
			}
			if id == "" {
				values.Set("all_workspaces", "true")
			} else {
				values.Set("workspace_id", id)
			}
			ctx := withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps))
			page, err := reader.ListSessionMessages(ctx, values)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionMessagesBundle(cmd, page))
		},
	}
	cmd.Flags().StringVar(&workspace, workspaceSkillSource, "", "Override workspace filter (ID, name, or path)")
	cmd.Flags().BoolVar(&all, allWorkspacesFlagName, false, "List messages across all workspaces")
	cmd.MarkFlagsMutuallyExclusive(workspaceSkillSource, allWorkspacesFlagName)
	cmd.Flags().StringVar(&since, "since", "", "Start time or duration up to 7 days (default 1h)")
	cmd.Flags().IntVar(&limit, "limit", 100, "Messages per page (1-500)")
	cmd.Flags().StringVar(&cursor, "cursor", "", "Continue from an opaque next_cursor")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func messageStart(raw string, clock func() time.Time) (time.Time, error) {
	now := time.Now().UTC()
	if clock != nil {
		now = clock().UTC()
	}
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		n, err := strconv.ParseUint(days, 10, 32)
		if err != nil {
			return time.Time{}, newCLIUsageError("--since requires a duration or an RFC 3339 time")
		}
		if n > 7 {
			return time.Time{}, newCLIUsageError("--since accepts at most 7 days")
		}
		raw = strconv.FormatUint(n*24, 10) + "h"
	}
	since, err := parseSinceFlag(raw, func() time.Time { return now })
	if err != nil {
		return time.Time{}, newCLIUsageError("--since requires a duration or an RFC 3339 time")
	}
	if since.Before(now.Add(-store.SessionMessageRetention)) {
		return time.Time{}, newCLIUsageError("--since accepts at most 7 days")
	}
	return since, nil
}

func sessionMessagesBundle(cmd *cobra.Command, page contract.SessionMessagesResponse) outputBundle {
	human := func(item contract.SessionMessagePayload) []string {
		from := cmp.Or(item.From.AgentName, item.From.Title, item.From.SessionID)
		if item.From.Hidden {
			from = commandLabel(cmd, "another session")
		} else if item.From.ComputerName != "" {
			from += " · " + item.From.ComputerName
		}
		return []string{
			item.CreatedAt.Local().Format(time.TimeOnly),
			commandLabel(cmd, item.Kind),
			from,
			item.To.SessionID,
		}
	}
	toon := func(item contract.SessionMessagePayload) []string {
		return []string{
			item.ID,
			item.CreatedAt.Format(time.RFC3339Nano),
			item.Kind,
			item.From.SessionID,
			item.From.ComputerID,
			strconv.FormatBool(item.From.Hidden),
			item.To.SessionID,
			item.To.WorkspaceID,
		}
	}
	bundle := listBundle(
		page,
		page.Messages,
		"Messages",
		[]string{"Time", "Kind", "From", "To"},
		"messages",
		[]string{
			"id",
			"created_at",
			"kind",
			"from_session_id",
			"from_computer_id",
			"hidden",
			"to_session_id",
			"to_workspace_id",
		},
		human,
		toon,
	)
	if page.NextCursor == "" {
		return bundle
	}
	return withListPageOutput(
		bundle,
		map[string]string{listNextCursorField: page.NextCursor},
		[]keyValue{{Label: listNextCursorLabel, Value: page.NextCursor}},
		[]string{listNextCursorField},
		[]string{page.NextCursor},
	)
}
