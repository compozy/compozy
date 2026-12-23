package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type agentSkillReviewsClient interface {
	ListAgentSkillReviews(context.Context, url.Values) (contract.AgentSkillReviewsResponse, error)
	GetAgentSkillReview(context.Context, string) (contract.AgentSkillReviewResponse, error)
	DecideAgentSkillReview(context.Context, string, string, string) (contract.AgentSkillReviewResponse, error)
}

func (c *daemonClient) ListAgentSkillReviews(
	ctx context.Context,
	query url.Values,
) (contract.AgentSkillReviewsResponse, error) {
	var result contract.AgentSkillReviewsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-skill-reviews", query, nil, &result)
	return result, err
}
func (c *daemonClient) GetAgentSkillReview(ctx context.Context, id string) (contract.AgentSkillReviewResponse, error) {
	var result contract.AgentSkillReviewResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-skill-reviews/"+url.PathEscape(id), nil, nil, &result)
	return result, err
}

func (c *daemonClient) DecideAgentSkillReview(
	ctx context.Context,
	id, action, digest string,
) (contract.AgentSkillReviewResponse, error) {
	var result contract.AgentSkillReviewResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-skill-reviews/"+url.PathEscape(id)+"/"+action, nil,
		contract.AgentSkillReviewDecisionRequest{Digest: digest}, &result)
	return result, err
}

func newAgentSkillCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "Manage proposed agent skills (experimental)"}
	review := &cobra.Command{Use: "review", Short: "Review proposed skill contents before activation"}
	root.AddCommand(review, newAgentSkillInstallConflictCommand(deps))
	for _, action := range []string{agentListKey, configShowKey, loopApproveKey, "reject", skillReviewRevertAction} {
		review.AddCommand(newAgentSkillReviewAction(deps, action))
	}
	return root
}

func newAgentSkillReviewAction(deps commandDeps, action string) *cobra.Command {
	var instance, state, kind, decidedVia, cursor, digest string
	var limit int
	cmd := &cobra.Command{
		Use:   action + " <review-id>",
		Short: "Manage skill reviews: " + action,
		Args:  exactOneNonBlankArg(),
	}
	if action == agentListKey {
		cmd.Use, cmd.Args = agentListKey, cobra.NoArgs
		addWorkspaceFlag(cmd)
		cmd.Flags().StringVar(&instance, cliInstanceKey, "", "Filter by instance ID")
		cmd.Flags().StringVar(&state, appTokenStateFlag, "", "pending, approved, rejected or reverted")
		cmd.Flags().StringVar(&kind, cliKindKey, "", "new or edit")
		cmd.Flags().StringVar(&decidedVia, "decided-via", "", "operator or auto_approve")
		cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Continue from next_cursor")
		cmd.Flags().IntVar(&limit, listLimitField, 50, "Page size (1-100)")
	}
	if action == loopApproveKey || action == "reject" || action == skillReviewRevertAction {
		cmd.Flags().StringVar(&digest, "expected-digest", "", "Require the digest shown during review")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(agentSkillReviewsClient)
		if !ok {
			return cliErrorf("cli: skill reviews unavailable")
		}
		if action == agentListKey {
			scope, err := agentQueryFromCommand(cmd, deps, base)
			if err != nil {
				return err
			}
			query := url.Values{
				workspaceSkillSource: {scope.Workspace},
				"instance_id":        {instance},
				appTokenStateFlag:    {state},
				cliKindKey:           {kind},
				"decided_via":        {decidedVia},
				cliCursorKey:         {cursor},
				listLimitField:       {strconv.Itoa(limit)},
			}
			result, err := client.ListAgentSkillReviews(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeInstanceResult(cmd, result, func() string {
				output := agentSkillReviewTable(result.Reviews)
				if result.NextCursor != "" {
					output += fmt.Sprintf(humanLabel("Next cursor: %s\n"), result.NextCursor)
				}
				return output
			})
		}
		result, err := client.GetAgentSkillReview(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if action == configShowKey {
			return writeInstanceResult(cmd, result, func() string { return agentSkillReviewText(result.Review) })
		}
		if digest == "" {
			digest = result.Review.Digest
		}
		result, err = client.DecideAgentSkillReview(cmd.Context(), args[0], action, digest)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return agentSkillDecisionText(action, result.Review) })
	}
	return cmd
}

const skillReviewRevertAction = "revert"

func agentSkillDecisionText(action string, review contract.AgentSkillReviewPayload) string {
	switch {
	case action != skillReviewRevertAction:
		return fmt.Sprintf("%s: %s\n", review.Name, humanLabel(review.State))
	case review.Kind == skillReviewKindEdit:
		return fmt.Sprintf(humanLabel("Reverted %s to its previous contents.\n"), review.Name)
	default:
		return fmt.Sprintf(humanLabel("Reverted %s. The skill was removed.\n"), review.Name)
	}
}

func agentSkillReviewTable(reviews []contract.AgentSkillReviewPayload) string {
	rows := make([][]string, 0, len(reviews))
	for _, review := range reviews {
		decidedAt := ""
		if review.DecidedAt != nil {
			decidedAt = humanTimestamp(review.DecidedAt.UTC())
		}
		rows = append(rows, []string{
			review.ID,
			review.Name,
			humanSkillKind(review.Kind),
			humanLabel(review.State),
			humanLabel(review.DecidedVia),
			decidedAt,
		})
	}
	headers := []string{"ID", cliNameHeader, cliKindHeader, cliStateHeader, "DECIDED VIA", "DECIDED AT"}
	return renderHumanTable("", headers, rows) + "\n"
}

func agentSkillReviewText(review contract.AgentSkillReviewPayload) string {
	var text strings.Builder
	kind := review.Kind
	if kind == "" {
		kind = "new"
	}
	fmt.Fprintf(
		&text,
		"%s (%s) · %s\nDigest: %s",
		review.Name,
		humanSkillKind(kind),
		humanLabel(review.State),
		review.Digest,
	)
	if review.BaseDigest != "" {
		fmt.Fprintf(&text, "   Base: %s", review.BaseDigest)
	}
	text.WriteString("\n")
	if lesson := review.Lesson; lesson != nil {
		fmt.Fprintf(&text, humanLabel("Lesson (%s confidence)\n  Cue:      %s\n  Lesson:   %s\n  Evidence: %s\n"),
			humanLabel(lesson.Confidence), lesson.Cue, lesson.Lesson, lesson.Evidence)
	} else {
		text.WriteString(humanLabel("No lesson recorded\n"))
	}
	if len(review.EvidenceSessionIDs) > 0 {
		fmt.Fprintf(&text, humanLabel("  Sessions: %s\n"), strings.Join(review.EvidenceSessionIDs, ", "))
	}
	if kind == skillReviewKindEdit {
		agentSkillEditText(&text, review)
		return text.String()
	}
	fmt.Fprintf(
		&text,
		humanLabel("Runs automatically: %s\nSupporting scripts: %s\n"),
		automaticSkillRunText(review.RunsAutomatically),
		OutputHuman.count(review.RunsAutomatically.Scripts),
	)
	for _, file := range review.Files {
		fmt.Fprintf(&text, "--- %s\n%s\n", file.Path, file.Content)
	}
	return text.String()
}

func humanSkillKind(kind string) string {
	return humanState("skill_kind.", kind)
}

func automaticSkillRunText(contents contract.AgentSkillAutomaticContents) string {
	return humanQuantity(int64(contents.Hooks), "1 hook", "%s hooks") + ", " +
		humanQuantity(int64(contents.MCPServers), "1 MCP server", "%s MCP servers")
}
