package cli

import (
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const allWorkspacesFlagName = "all-workspaces"
const sessionSubagentsInclude = "include"

type sessionListFlags struct {
	labels *store.LabelQuery
	sessionListFacetFlags
	columns         []string
	hideChildren    bool
	subagents       string
	includeAll      bool
	workspaceFilter string
	worktreeFilter  string
	stateFilter     string
	typeFilter      string
	agentFilter     string
	parentFilter    string
	rootFilter      string
	search          string
	resumable       bool
	attention       bool
	badgeFilters    []string
	allWorkspaces   bool
	summary         bool
	archived        bool
	includeArchived bool
	later           bool
	includeLater    bool
	pinned          string
	includeHealth   bool
	limit           int
	sortKey         string
	cursor          string
}

func newSessionListCommand(deps commandDeps) *cobra.Command {
	flags := sessionListFlags{labels: &store.LabelQuery{}}
	cmd := &cobra.Command{
		Use:   sessionListKey,
		Short: "List sessions",
		Long: "List sessions. Verdict-only system judges are hidden by default; " +
			"use --type system to include them for audit. Other system sessions remain visible.",
		Example: `  # List active sessions
  compozy session list

  # Page all sessions for one agent in a workspace
  compozy session list --all --workspace checkout-api --agent reviewer --limit 25`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSessionListCommand(cmd, deps, flags)
		},
	}
	cmd.Flags().StringVar(
		&flags.subagents, "subagents", sessionSubagentsInclude,
		"Subagent visibility (include|exclude|only). The exclude option keeps subagents started by another computer",
	)
	cmd.Flags().BoolVar(&flags.includeAll, "all", false, "Include every session state when --state is omitted")
	cmd.Flags().
		StringVar(&flags.workspaceFilter, workspaceSkillSource, "", "Override workspace filter (ID, name, or path)")
	cmd.Flags().StringVar(&flags.worktreeFilter, "worktree", "", "Filter by exact worktree ID")
	cmd.Flags().StringVar(&flags.stateFilter, "state", "", "Filter by state (starting|active|stopping|stopped)")
	cmd.Flags().StringVar(
		&flags.typeFilter,
		"type",
		"",
		"Filter by session type (user|system|coordinator|spawned)",
	)
	cmd.Flags().StringVar(&flags.agentFilter, "agent", "", "Filter by exact agent definition name")
	flags.registerFacets(cmd)
	registerLabelFlags(cmd, flags.labels)
	cmd.Flags().StringVar(&flags.parentFilter, "parent", "", "Filter by exact parent session id")
	cmd.Flags().StringVar(&flags.rootFilter, "root", "", "Filter by exact root session id (includes the root itself)")
	cmd.Flags().StringVar(&flags.search, "query", "", "Search session id, name, agent, or provider")
	cmd.Flags().BoolVar(&flags.resumable, "resumable", false, "Show only sessions eligible for resume attach")
	cmd.Flags().BoolVar(&flags.attention, "attention", false, "Show only sessions that need operator attention")
	cmd.Flags().StringSliceVar(&flags.badgeFilters, "badge", nil, "Filter by exact badge (repeat or comma-separate)")
	cmd.Flags().BoolVar(&flags.allWorkspaces, allWorkspacesFlagName, false, "List sessions across every workspace")
	cmd.Flags().BoolVar(&flags.summary, "summary", false, "Show exact attention counts across workspaces")
	cmd.Flags().BoolVar(&flags.archived, "archived", false, "Show only archived sessions")
	cmd.Flags().BoolVar(&flags.includeArchived, "include-archived", false, "Include archived sessions")
	cmd.Flags().BoolVar(&flags.later, "later", false, "Show only sessions parked in Later")
	cmd.Flags().BoolVar(&flags.includeLater, "include-later", false, "Include sessions parked in Later")
	cmd.Flags().
		StringVar(
			&flags.pinned, "pinned", "",
			"Pinned sessions and the subtrees they carry: only, exclude, or include (default)",
		)
	cmd.Flags().
		BoolVar(&flags.includeHealth, "include-health", false, "Include metadata-only health for returned sessions")
	cmd.Flags().IntVar(&flags.limit, "limit", 0, "Sessions per page (1-100)")
	cmd.Flags().StringVar(
		&flags.sortKey,
		"sort",
		"",
		"Sort by recent, created, name, last_activity, attention, navigator, manual, label, or pinned (with --pinned only)",
	)
	cmd.Flags().StringVar(&flags.cursor, "cursor", "", "Continue from an opaque next_cursor")
	cmd.Flags().
		StringSliceVar(&flags.columns, "column", nil, "Filter board columns (needs_you|working|waiting|in_review|done)")
	cmd.Flags().
		BoolVar(&flags.hideChildren, "hide-children", false, "Exclude child sessions; forks and continuations stay")
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}

func runSessionListCommand(cmd *cobra.Command, deps commandDeps, flags sessionListFlags) error {
	badges, err := validateSessionListFlags(cmd, flags)
	if err != nil {
		return err
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	if flags.summary {
		summary, summaryErr := client.GetSessionAttentionSummary(cmd.Context())
		if summaryErr != nil {
			return summaryErr
		}
		return writeCommandOutput(cmd, sessionAttentionSummaryBundle(summary))
	}
	workspaceID := ""
	if !flags.allWorkspaces {
		workspaceID, err = resolveOptionalWorkspaceOverride(
			cmd.Context(),
			cmd,
			deps,
			client,
			flags.workspaceFilter,
		)
		if err != nil {
			return err
		}
	}
	page, err := client.ListSessions(cmd.Context(), buildSessionListQuery(flags, badges, workspaceID))
	if err != nil {
		return err
	}
	format, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	if flags.allWorkspaces && len(page.Sessions) > 0 && format != OutputJSON && format != OutputJSONL {
		labels, err := aggregateProjectLabels(cmd, client)
		if err != nil {
			return err
		}
		return writeCommandOutput(cmd, sessionListBundle(page, deps.now, labels))
	}
	return writeCommandOutput(cmd, sessionListBundle(page, deps.now))
}

func buildSessionListQuery(flags sessionListFlags, badges []session.Badge, workspaceID string) SessionListQuery {
	return SessionListQuery{
		Labels:           flags.labels,
		Facets:           flags.listFacets(),
		WorkspaceIDs:     trimNonEmptyStrings(flags.workspaceIDs),
		IncludeAncestors: flags.includeAncestors,
		AncestorScope:    flags.ancestorScope,
		Columns:          flags.columns,
		HideChildren:     flags.hideChildren,
		Subagents:        flags.subagents,
		Workspace:        workspaceID,
		Worktree:         flags.worktreeFilter,
		State:            sessionListState(flags, badges),
		Type:             flags.typeFilter,
		Agent:            flags.agentFilter,
		Parent:           flags.parentFilter,
		Root:             flags.rootFilter,
		Query:            flags.search,
		Resumable:        flags.resumable,
		Attention:        flags.attention,
		Badges:           badges,
		Archive:          sessionListArchive(flags),
		Later:            sessionListLater(flags),
		Pinned:           strings.TrimSpace(flags.pinned),
		IncludeHealth:    flags.includeHealth,
		Limit:            flags.limit,
		Sort:             sessionListSort(flags, badges),
		Cursor:           flags.cursor,
	}
}

func sessionListState(flags sessionListFlags, badges []session.Badge) string {
	state := strings.TrimSpace(flags.stateFilter)
	if state == "" && !flags.labels.Enabled() && !flags.includeAll && !flags.resumable && !flags.attention &&
		len(badges) == 0 &&
		len(flags.columns) == 0 &&
		!flags.archived &&
		!flags.includeArchived &&
		!flags.later &&
		!flags.includeLater &&
		// Pins outlive stop, so --pinned only lists stopped pins too; exclude keeps the default.
		strings.TrimSpace(flags.pinned) != string(session.PinnedOnly) {
		return string(session.StateActive)
	}
	return state
}

func sessionListArchive(flags sessionListFlags) string {
	if flags.archived {
		return string(session.ArchiveOnly)
	}
	if flags.includeArchived {
		return string(session.ArchiveInclude)
	}
	return string(session.ArchiveExclude)
}

func sessionListLater(flags sessionListFlags) string {
	if flags.later {
		return string(session.LaterOnly)
	}
	if flags.includeLater {
		return string(session.LaterInclude)
	}
	return ""
}

func sessionListSort(flags sessionListFlags, badges []session.Badge) string {
	sort := strings.TrimSpace(flags.sortKey)
	if sort == "" && flags.resumable {
		return session.ListSortLastActivity
	}
	if sort == "" && (flags.attention || len(badges) > 0) {
		return session.ListSortAttention
	}
	return sort
}

func validateSessionListFlags(cmd *cobra.Command, flags sessionListFlags) ([]session.Badge, error) {
	if err := flags.labels.Normalize(
		strings.TrimSpace(flags.sortKey),
		store.ReadScope{},
		store.SessionPinnedFilter(flags.pinned),
	); err != nil {
		return nil, withCommandExitCode(2, err)
	}
	if err := flags.validateFacets(cmd); err != nil {
		return nil, err
	}
	for _, column := range flags.columns {
		if _, err := session.ParseBoardColumns([]string{column}); err != nil {
			return nil, withCommandExitCode(
				2,
				cliErrorf("invalid --column %q (allowed: needs_you, working, waiting, in_review, done)", column),
			)
		}
	}
	switch flags.subagents {
	case "", sessionSubagentsInclude, "exclude", "only":
	default:
		return nil, cliErrorf("cli: --subagents must be include, exclude, or only")
	}
	if err := validateSessionListShelfFlags(&flags); err != nil {
		return nil, err
	}
	if flags.allWorkspaces && cmd.Flags().Changed(workspaceSkillSource) {
		return nil, cliErrorf("cli: --all-workspaces and --workspace are mutually exclusive")
	}
	badges, err := session.ParseBadgeFilters(flags.badgeFilters)
	if err != nil {
		return nil, withCommandExitCode(65, err)
	}
	if flags.attention && len(badges) > 0 {
		return nil, cliErrorf("cli: --attention and --badge are mutually exclusive")
	}
	if (flags.attention || len(badges) > 0) && flags.sortKey != "" && flags.sortKey != session.ListSortAttention &&
		flags.sortKey != store.LabelSort {
		return nil, cliErrorf("cli: attention filters require --sort attention")
	}
	if flags.summary && sessionListHasRowFilters(flags) {
		return nil, cliErrorf("cli: --summary cannot be combined with session row filters")
	}
	return badges, nil
}

func validateSessionListShelfFlags(flags *sessionListFlags) error {
	if flags.archived && flags.includeArchived {
		return cliErrorf("cli: --archived and --include-archived are mutually exclusive")
	}
	if flags.later && flags.includeLater {
		return cliErrorf("cli: --later and --include-later are mutually exclusive")
	}
	switch strings.TrimSpace(flags.pinned) {
	case "", string(session.PinnedOnly), string(session.PinnedExclude), string(session.PinnedInclude):
		return nil
	default:
		return cliErrorf("cli: --pinned must be only, exclude, or include")
	}
}

func sessionListHasRowFilters(flags sessionListFlags) bool {
	return flags.labels.Enabled() || sessionListHasVisibilityFilters(flags) ||
		strings.TrimSpace(flags.workspaceFilter) != "" ||
		strings.TrimSpace(flags.worktreeFilter) != "" ||
		strings.TrimSpace(flags.stateFilter) != "" ||
		strings.TrimSpace(flags.typeFilter) != "" ||
		strings.TrimSpace(flags.agentFilter) != "" ||
		strings.TrimSpace(flags.parentFilter) != "" ||
		strings.TrimSpace(flags.rootFilter) != "" ||
		strings.TrimSpace(flags.search) != "" ||
		flags.resumable ||
		flags.attention ||
		len(flags.badgeFilters) > 0 ||
		flags.archived ||
		flags.includeArchived ||
		flags.includeHealth ||
		flags.limit != 0 ||
		strings.TrimSpace(flags.sortKey) != "" ||
		strings.TrimSpace(flags.cursor) != ""
}

func sessionListBundle(page SessionListPage, now func() time.Time, projectLabels ...map[string]string) outputBundle {
	headers := sessionListHumanHeaders()
	row := sessionListHumanRow(now)
	if len(projectLabels) > 0 {
		headers = append([]string{cliProjectHeader}, headers...)
		baseRow := row
		row = func(item SessionRecord) []string {
			return append([]string{aggregateProjectName(projectLabels[0], item.WorkspaceID)}, baseRow(item)...)
		}
	}
	if page.labelResponse != nil {
		headers = append(headers, "Labels")
		base := row
		row = func(item SessionRecord) []string {
			var names []string
			for _, v := range item.SessionLabels {
				names = append(names, v.Name)
			}
			return append(base(item), strings.Join(names, ", "))
		}
	}
	items := page.Sessions
	bundle := listBundle(
		page,
		items,
		"Sessions",
		headers,
		"sessions",
		sessionListToonFields(),
		row,
		sessionListToonRow,
	)
	bundle.layout.headers = sessionListTerminalHeaders(len(projectLabels) > 0)
	bundle = decorateSessionListBundle(bundle, page, sessionListAncestorBundle(page, headers, row))
	if page.labelResponse != nil {
		return decorateLabelOutput(bundle, page)
	}
	if page.computerID != "" {
		if page.includeAncestors {
			bundle.jsonValue = struct {
				SessionListPage
				ComputerID string `json:"computer_id"`
			}{SessionListPage: page, ComputerID: page.computerID}
		} else {
			bundle.jsonValue = remoteSessionList(page)
		}
	}
	return bundle
}

type remoteSessionRecord struct {
	SessionRecord
	ComputerID string `json:"computer_id"`
}

func remoteSessionList(page SessionListPage) []remoteSessionRecord {
	items := make([]remoteSessionRecord, 0, len(page.Sessions))
	for i := range page.Sessions {
		items = append(items, remoteSessionRecord{SessionRecord: page.Sessions[i], ComputerID: page.computerID})
	}
	return items
}

func sessionListHumanHeaders() []string {
	return []string{
		"ID", sessionProfileValue, sessionNameValue, sessionAgentValue, "Parent", sessionProviderValue,
		sessionStateValue, sessionBadgeValue, "Failure", sessionWorkspaceValue,
		"Health State", "Health", sessionUpdatedValue, "BRANCH", "PR", "CHECKS", "REVIEW",
	}
}

func sessionListToonFields() []string {
	return []string{
		"id", profileNameOutputKey, sessionNameKey, sessionAgentNameKey, "parent_session_id", sessionProviderKey,
		sessionStateKey, sessionBadgeKey, cliFailureKindKey, workspaceSkillSource,
		"health_state", extensionHealthKey, sessionUpdatedAtKey, "branch", "pr", "checks", "review",
	}
}

func sessionListHumanRow(now func() time.Time) func(SessionRecord) []string {
	return func(item SessionRecord) []string {
		return []string{
			stringOrDash(item.ID),
			stringOrDash(item.ProfileName),
			stringOrDash(item.Name),
			stringOrDash(item.AgentName),
			stringOrDash(sessionParentID(&item)),
			stringOrDash(sessionRuntimeProvider(&item)),
			stringOrDash(humanSessionState(string(item.State))),
			stringOrDash(humanSessionState(string(item.Badge))),
			stringOrDash(humanLabel(sessionFailureKind(&item))),
			stringOrDash(displaySessionWorkspace(&item)),
			stringOrDash(humanSessionState(sessionHealthState(&item))),
			stringOrDash(humanSessionState(sessionHealthStatus(&item))),
			stringOrDash(formatAge(now, item.UpdatedAt)),
			stringOrDash(
				item.Branch,
			),
			stringOrDash(sessionPRNumber(&item)),
			stringOrDash(humanLabel(sessionPRChecks(&item))),
			stringOrDash(humanLabel(sessionPRReview(&item))),
		}
	}
}

//nolint:gocritic // listBundle's generic row-renderer contract passes list items by value.
func sessionListToonRow(item SessionRecord) []string {
	return []string{
		item.ID, item.ProfileName, item.Name, item.AgentName, sessionParentID(&item),
		sessionRuntimeProvider(&item), string(item.State), string(item.Badge),
		sessionFailureKind(&item), displaySessionWorkspace(&item),
		sessionHealthState(&item), sessionHealthStatus(&item), formatTime(item.UpdatedAt),
		item.Branch, sessionPRNumber(&item), sessionPRChecks(&item), sessionPRReview(&item),
	}
}

func sessionParentID(item *SessionRecord) string {
	if item.Lineage == nil {
		return ""
	}
	return strings.TrimSpace(item.Lineage.ParentSessionID)
}

func sessionHealthState(item *SessionRecord) string {
	if item.Health == nil {
		return ""
	}
	return string(item.Health.State)
}

func sessionHealthStatus(item *SessionRecord) string {
	if item.Health == nil {
		return ""
	}
	return string(item.Health.Health)
}

func sessionPageHuman(page contract.CountedCursorPagePayload) string {
	return renderHumanSection("Page", []keyValue{
		{Label: "Total", Value: OutputHuman.count(page.Total)},
		{Label: "Limit", Value: OutputHuman.count(page.Limit)},
		{Label: "Has More", Value: humanBool(page.HasMore)},
		{Label: "Next Cursor", Value: stringOrDash(page.NextCursor)},
	})
}

func sessionPRNumber(item *SessionRecord) string {
	if item.PullRequest == nil {
		return ""
	}
	return "#" + strconv.Itoa(item.PullRequest.Number)
}
func sessionPRChecks(item *SessionRecord) string {
	if item.PullRequest == nil {
		return ""
	}
	return string(item.PullRequest.Checks.State)
}
func sessionPRReview(item *SessionRecord) string {
	if item.PullRequest == nil {
		return ""
	}
	return string(item.PullRequest.ReviewDecision)
}

func sessionListHasVisibilityFilters(flags sessionListFlags) bool {
	return flags.subagents != "" && flags.subagents != sessionSubagentsInclude ||
		flags.hasFacetFlags() ||
		len(flags.columns) > 0 || flags.hideChildren || flags.includeAll || flags.archived || flags.includeArchived ||
		flags.later || flags.includeLater || strings.TrimSpace(flags.pinned) != ""
}
