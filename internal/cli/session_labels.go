package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const (
	labelCreateAction  = "create"
	sessionLabelKey    = "label"
	labelUpdateAction  = "update"
	labelArchiveAction = "archive"
	labelReorderAction = "reorder"
)

type sessionLabelClient interface {
	labelCatalog(context.Context, bool, int, string) (store.SessionLabelCatalog, error)
	editLabel(context.Context, store.SessionLabelEdit) (store.SessionLabelResult, error)
	rootLabels(context.Context, string, *store.RootLabelChange) (store.RootLabels, error)
}

var _ sessionLabelClient = (*daemonClient)(nil)

func (c *daemonClient) labelCatalog(
	ctx context.Context,
	archived bool,
	limit int,
	cursor string,
) (v store.SessionLabelCatalog, err error) {
	q := url.Values{}
	if archived {
		q.Set("archived", "true")
	}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	setTrimmedValue(q, "cursor", cursor)
	err = c.doJSON(ctx, http.MethodGet, "/api/session-labels", q, nil, &v)
	return v, err
}

func (c *daemonClient) editLabel(
	ctx context.Context,
	e store.SessionLabelEdit,
) (v store.SessionLabelResult, err error) {
	err = c.doJSON(ctx, http.MethodPost, "/api/session-labels/edits", nil, e, &v)
	return v, err
}

func (c *daemonClient) rootLabels(
	ctx context.Context,
	id string,
	change *store.RootLabelChange,
) (v store.RootLabels, err error) {
	path, err := c.sessionScopedPath(ctx, id, "/labels")
	if err != nil {
		return v, err
	}
	if change == nil {
		err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &v)
	} else {
		err = c.doJSON(ctx, http.MethodPatch, path, nil, change, &v)
	}
	return v, err
}

func labelAction(
	deps commandDeps,
	use, short string,
	args cobra.PositionalArgs,
	write bool,
	fn func(*cobra.Command, sessionLabelClient, []string) error,
) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: short, Args: args, RunE: func(cmd *cobra.Command, values []string) error {
		api, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		c, ok := api.(sessionLabelClient)
		if !ok {
			return cliErrorf("cli: session labels unavailable")
		}
		return fn(cmd, c, values)
	}}
	if write {
		configureProfileMutationCommand(cmd, deps)
	} else {
		configureSingleProfileReadCommand(cmd, deps)
	}
	return cmd
}
func labelOutput(cmd *cobra.Command, v any, lines []string) error {
	render := func() (string, error) { return strings.Join(lines, "\n"), nil }
	return writeCommandOutput(cmd, outputBundle{jsonValue: v, human: render, toon: render})
}
func (format OutputFormat) sessionLabelCatalogLines(v store.SessionLabelCatalog) []string {
	lines := []string{v.Revision}
	groups := map[string]string{"": format.label("Ungrouped")}
	for _, g := range v.Groups {
		groups[g.ID] = g.Name
		lines = append(lines, strings.Join([]string{g.Name, format.label(g.Mode), g.ID}, "  "))
	}
	for _, l := range v.Labels {
		lines = append(lines, strings.Join([]string{groups[l.Group()], l.Name, l.Color, l.ID}, "  "))
	}
	if v.Page != nil && v.Page.HasMore {
		lines = append(lines, format.label("Next cursor")+"  "+v.Page.NextCursor)
	}
	return lines
}

func newLabelCommand(deps commandDeps, group bool) *cobra.Command {
	cmd := &cobra.Command{Use: sessionLabelKey, Short: "Manage session labels for one profile"}
	ops := []string{labelCreateAction, labelUpdateAction, labelReorderAction, labelArchiveAction, "restore"}
	if group {
		cmd.Use = "label-group"
		cmd.Short = "Manage session label groups"
		ops = []string{labelCreateAction, labelUpdateAction, labelReorderAction, "delete"}
	} else {
		var archived bool
		var limit int
		var cursor string
		list := labelAction(
			deps,
			"list",
			"List label groups and definitions",
			cobra.NoArgs,
			false,
			func(cmd *cobra.Command, c sessionLabelClient, _ []string) error {
				if cmd.Flags().Changed("limit") && limit < 1 {
					return cliErrorf("limit must be positive")
				}
				v, err := c.labelCatalog(cmd.Context(), archived, limit, cursor)
				if err != nil {
					return err
				}
				format, err := resolveInheritedOutputFormat(cmd)
				if err != nil {
					return err
				}
				return labelOutput(cmd, v, format.sessionLabelCatalogLines(v))
			},
		)
		list.Flags().BoolVar(&archived, "archived", false, "List archived labels")
		list.Flags().IntVar(&limit, "limit", 0, "Archived labels per page (1-100)")
		list.Flags().StringVar(&cursor, "cursor", "", "Continue the archived page")
		cmd.AddCommand(list)
	}
	for _, op := range ops {
		cmd.AddCommand(labelEditCommand(deps, group, op))
	}
	return cmd
}
func labelEditCommand(deps commandDeps, group bool, op string) *cobra.Command {
	kind := sessionLabelKey
	if group {
		kind = "group"
	}
	usage := op + " <id>"
	args := exactOneNonBlankArg()
	if op == labelCreateAction {
		usage = op + " <name>"
	}
	if op == labelReorderAction {
		usage = op + " <id>..."
		args = cobra.MinimumNArgs(1)
	}
	edit := labelEditFlags{op: op, kind: kind, group: group}
	title := " session label"
	if group {
		title += " group"
	}
	cmd := labelAction(
		deps,
		usage,
		strings.ToUpper(op[:1])+op[1:]+title,
		args,
		true,
		func(cmd *cobra.Command, c sessionLabelClient, values []string) error {
			v, err := edit.run(cmd, c, values)
			if err != nil {
				return err
			}
			return renderLabelEdit(cmd, v)
		},
	)
	f := cmd.Flags()
	f.StringVar(&edit.revision, "if-revision", "", "Expected catalog revision (defaults to latest)")
	if op == labelUpdateAction {
		f.StringVar(&edit.name, "name", "", "New name")
	}
	if op == labelUpdateAction || op == labelCreateAction {
		if group {
			f.StringVar(&edit.mode, "mode", "", "Selection mode (single or multiple)")
		} else {
			f.StringVar(&edit.color, "color", "", "Label color (#RRGGBB)")
		}
	}
	if !group && (op == labelCreateAction || op == labelUpdateAction || op == labelReorderAction) {
		f.StringVar(&edit.parent, "group", "", "Destination group ID")
		if op == labelUpdateAction {
			f.BoolVar(&edit.ungroup, "ungroup", false, "Move to Ungrouped")
		}
		if op == labelReorderAction {
			f.BoolVar(&edit.ungroup, "ungrouped", false, "Order standalone labels")
		}
	}
	return cmd
}

type labelEditFlags struct {
	op, kind, name, color, mode, parent, revision string
	group, ungroup                                bool
}

func (edit labelEditFlags) run(
	cmd *cobra.Command,
	c sessionLabelClient,
	values []string,
) (store.SessionLabelResult, error) {
	f := cmd.Flags()
	e := store.SessionLabelEdit{Op: edit.op + "_" + edit.kind, ExpectedRevision: edit.revision}
	if e.ExpectedRevision == "" {
		catalog, err := c.labelCatalog(cmd.Context(), false, 0, "")
		if err != nil {
			return store.SessionLabelResult{}, err
		}
		e.ExpectedRevision = catalog.Revision
	}
	switch {
	case edit.op == labelCreateAction:
		e.Name = &values[0]
	case edit.op == labelReorderAction && edit.group:
		e.Op = "order_groups"
		e.GroupIDs = values
	case edit.op == labelReorderAction:
		e.Op = "order_labels"
		e.LabelIDs = values
	case edit.group:
		e.GroupID = &values[0]
	default:
		e.LabelID = values[0]
	}
	if f.Changed("name") {
		e.Name = &edit.name
	}
	if f.Changed("mode") {
		e.Mode = &edit.mode
	}
	if f.Changed("color") {
		e.Color = &edit.color
	}
	if f.Changed("group") {
		if edit.ungroup {
			return store.SessionLabelResult{}, cliErrorf("choose one destination")
		}
		e.GroupID = &edit.parent
	}
	e.ChangeGroup = edit.ungroup
	return c.editLabel(cmd.Context(), e)
}

func renderLabelEdit(cmd *cobra.Command, v store.SessionLabelResult) error {
	lines := []string{v.Revision}
	if v.Label != nil {
		lines = append(lines, v.Label.Name+"  "+v.Label.ID)
	}
	if v.Group != nil {
		lines = append(lines, v.Group.Name+"  "+v.Group.ID)
	}
	if v.Ungrouped != nil {
		format, err := resolveInheritedOutputFormat(cmd)
		if err != nil {
			return err
		}
		lines = append(lines, format.label("Ungrouped")+"  "+format.count(*v.Ungrouped))
	}
	lines = append(lines, v.LabelIDs...)
	lines = append(lines, v.GroupIDs...)
	return labelOutput(cmd, v, lines)
}

func newRootLabelsCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "labels", Short: "Read or change a root session's labels"}
	for _, write := range []bool{false, true} {
		op := cliGetKey
		if write {
			op = labelUpdateAction
		}
		var change store.RootLabelChange
		sub := labelAction(
			deps,
			op+" <session-id>",
			"Inspect or change root labels",
			exactOneNonBlankArg(),
			write,
			func(cmd *cobra.Command, c sessionLabelClient, args []string) error {
				ctx := cmd.Context()
				var v store.RootLabels
				var err error
				if !write || change.ExpectedRevision == "" || change.CatalogRevision == "" {
					v, err = c.rootLabels(ctx, args[0], nil)
					if err != nil {
						return err
					}
				}
				if write {
					patch := change
					if patch.ExpectedRevision == "" {
						patch.ExpectedRevision = v.Revision
					}
					if patch.CatalogRevision == "" {
						patch.CatalogRevision = v.CatalogRevision
					}
					v, err = c.rootLabels(ctx, args[0], &patch)
					if err != nil {
						return err
					}
				}
				return renderRootLabels(cmd, c, v)
			},
		)
		if write {
			f := sub.Flags()
			f.StringArrayVar(&change.Add, "add", nil, "Add a label ID (repeatable)")
			f.StringArrayVar(&change.Remove, "remove", nil, "Remove a label ID (repeatable)")
			f.StringVar(&change.ClearGroup, "clear-group", "", "Clear one group ID")
			f.StringVar(&change.ExpectedRevision, "if-revision", "", "Expected root revision")
			f.StringVar(&change.CatalogRevision, "catalog-revision", "", "Expected definition revision")
		}
		cmd.AddCommand(sub)
	}
	return cmd
}

func renderRootLabels(cmd *cobra.Command, c sessionLabelClient, v store.RootLabels) error {
	ctx := cmd.Context()
	format, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	names := map[string]string{}
	if format != OutputJSON && format != OutputJSONL && len(v.LabelIDs) > 0 {
		catalog, err := c.labelCatalog(ctx, false, 0, "")
		if err != nil {
			return err
		}
		for _, l := range catalog.Labels {
			names[l.ID] = l.Name
		}
		for _, id := range v.LabelIDs {
			if names[id] == "" {
				cursor := ""
				for {
					archive, err := c.labelCatalog(ctx, true, 100, cursor)
					if err != nil {
						return err
					}
					for _, l := range archive.Labels {
						names[l.ID] = l.Name
					}
					if archive.Page == nil || !archive.Page.HasMore {
						break
					}
					cursor = archive.Page.NextCursor
				}
				break
			}
		}
	}
	lines := []string{v.RootID + "  " + v.Revision}
	for _, id := range v.LabelIDs {
		lines = append(lines, names[id]+"  "+id)
	}
	return labelOutput(cmd, v, lines)
}
