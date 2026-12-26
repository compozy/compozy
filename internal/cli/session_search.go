package cli

import (
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/spf13/cobra"
)

const (
	sessionSearchAllFlag     = "all"
	sessionSearchArchiveFlag = "archive"
	sessionSearchLaterFlag   = "later"
	sessionSearchMatchFlag   = "match"
)

type sessionSearchFlags struct {
	all           bool
	workspace     string
	allWorkspaces bool
	archive       string
	later         string
	badges        []string
	match         string
	limit         int
}

func newSessionSearchCommand(deps commandDeps) *cobra.Command {
	flags := &sessionSearchFlags{}
	cmd := &cobra.Command{
		Use: "search <id> <query>", Short: "Search the full retained session transcript",
		Long: "Search the retained transcript of one session. " +
			"With --all, search the titles and the messages of every session, and give only the query.",
		Example: `  compozy session search sess_1234 lifecycle --limit 50 -o json

  # Find messages that have both words, in any order
  compozy session search sess_1234 "flaky playwright" --match words

  # Search every session of the current project
  compozy session search --all "flaky playwright"`,
		Args: flags.validateArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSessionSearchAll(cmd, deps, flags, args[0])
		},
	}
	// Only the search of all sessions reads across profiles. A session ID names its own profile.
	configureProfileReadCommand(cmd, deps)
	searchAll := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := flags.validate(cmd); err != nil {
			return err
		}
		if flags.all {
			return searchAll(cmd, args)
		}
		return runSessionSearch(cmd, deps, flags, args[0], args[1])
	}
	cmd.Flags().BoolVar(&flags.all, sessionSearchAllFlag, false,
		"Search every session; the command then takes only the query")
	cmd.Flags().StringVar(&flags.workspace, workspaceFlagName, "",
		"With --all, search another project (ID, name, or path)")
	cmd.Flags().BoolVar(&flags.allWorkspaces, allWorkspacesFlagName, false, "With --all, search every project")
	cmd.Flags().StringVar(&flags.archive, sessionSearchArchiveFlag, string(session.ArchiveInclude),
		"With --all, archived sessions (include|only|exclude)")
	cmd.Flags().StringVar(&flags.later, sessionSearchLaterFlag, string(session.LaterInclude),
		"With --all, sessions parked in Later (include|only|exclude)")
	cmd.Flags().StringSliceVar(&flags.badges, "badge", nil,
		"With --all, filter by exact badge (repeat or comma-separate)")
	cmd.Flags().StringVar(&flags.match, sessionSearchMatchFlag, string(transcript.SearchMatchLiteral),
		"How to match the query in one session (literal|words)")
	cmd.Flags().IntVar(&flags.limit, listLimitField, 200,
		"Maximum matches (1 to 1000); omitted matches set truncated. "+
			"With --all, results in each group (1 to 50, default 20)")
	return cmd
}

func (flags *sessionSearchFlags) validateArgs(_ *cobra.Command, args []string) error {
	if (flags.all && len(args) == 1) || (!flags.all && len(args) == 2) {
		return nil
	}
	return withCommandExitCode(2, cliErrorf(
		"cli: use \"session search <id> <query>\" for one session, or \"session search --all <query>\" for every session",
	))
}

// validate refuses a flag that the selected form cannot apply.
func (flags *sessionSearchFlags) validate(cmd *cobra.Command) error {
	if flags.all {
		if cmd.Flags().Changed(sessionSearchMatchFlag) {
			return withCommandExitCode(
				2,
				cliErrorf("cli: --match applies to one session and cannot be used with --all"),
			)
		}
		for name, value := range map[string]string{
			sessionSearchArchiveFlag: flags.archive, sessionSearchLaterFlag: flags.later,
		} {
			switch value {
			case string(session.ArchiveInclude), string(session.ArchiveOnly), string(session.ArchiveExclude):
			default:
				return withCommandExitCode(2, cliErrorf(
					"cli: invalid --%s %q (allowed: include, only, exclude)", name, value,
				))
			}
		}
		if _, err := session.ParseBadgeFilters(flags.badges); err != nil {
			return withCommandExitCode(65, err)
		}
		if cmd.Flags().Changed(listLimitField) && (flags.limit < 1 || flags.limit > sessionsearch.MaxLimit) {
			return withCommandExitCode(2, cliErrorf("cli: --limit must be from 1 to 50 with --all"))
		}
		return nil
	}
	for _, name := range []string{
		workspaceFlagName, allWorkspacesFlagName, allProfilesFlagName,
		sessionSearchArchiveFlag, sessionSearchLaterFlag, "badge",
	} {
		if cmd.Flags().Changed(name) {
			return withCommandExitCode(2, cliErrorf("cli: --%s requires --all", name))
		}
	}
	return nil
}

func runSessionSearch(cmd *cobra.Command, deps commandDeps, flags *sessionSearchFlags, id, text string) error {
	query, err := (transcript.SearchQuery{
		Query: text, Limit: flags.limit, Match: transcript.SearchMatchMode(flags.match),
	}).Normalize()
	if err != nil {
		return &cliContextError{label: err.Error()}
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	result, err := client.SearchSessionTranscript(cmd.Context(), id, query)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, sessionSearchBundle(result))
}

func runSessionSearchAll(cmd *cobra.Command, deps commandDeps, flags *sessionSearchFlags, text string) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	query := SessionSearchAllQuery{
		Badge: strings.Join(flags.badges, ","),
		Text:  text, Archive: flags.archive, Later: flags.later, Limit: sessionsearch.DefaultLimit,
	}
	if cmd.Flags().Changed(listLimitField) {
		query.Limit = flags.limit
	}
	if !flags.allWorkspaces {
		resolution, resolveErr := resolveCommandWorkspace(
			cmd.Context(), cmd, deps, client, workspaceResolutionRequest{FlagRef: flags.workspace},
		)
		if resolveErr != nil {
			return resolveErr
		}
		query.Workspace = resolution.ID
	}
	result, err := client.SearchSessions(cmd.Context(), query)
	if err != nil {
		return err
	}
	format, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	var projects map[string]string
	if format == OutputHuman && len(result.Sessions)+len(result.Messages)+len(result.Targets) > 0 {
		projects, err = aggregateProjectLabels(cmd, client)
		if err != nil {
			return err
		}
	}
	return writeCommandOutput(cmd, sessionSearchAllBundle(&result, projects, deps.now))
}

func sessionSearchBundle(result contract.SessionTranscriptSearchResponse) outputBundle {
	title := "Session Search"
	if result.Truncated {
		title += " (more matches omitted; increase --limit)"
	}
	return listBundle(
		result,
		result.Matches,
		title,
		[]string{sessionSequenceLabel, sessionTurnLabel, "Role", "Snippet"},
		"matches",
		[]string{sessionSequenceKey, sessionTurnIDKey, sessionRoleKey, sessionSearchSnippetKey},
		OutputHuman.sessionSearchRow,
		OutputToon.sessionSearchRow,
	)
}

func (format OutputFormat) sessionSearchRow(match transcript.SearchMatch) []string {
	return []string{strconv.FormatInt(match.Sequence, 10), match.TurnID, format.label(match.Role), match.Snippet}
}
