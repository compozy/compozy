package swarm

import (
	"context"
	"database/sql"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const maxGroups = 8

var memberName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

type group struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Kind  string `json:"kind,omitempty"`
}

var groupKinds = []string{"research", "build", "review", "check", "docs", "design", "mobile", "other"}

type planInput struct {
	Title         *string  `json:"title,omitempty"`
	ObjectiveLine *string  `json:"objective_line,omitempty"`
	Groups        *[]group `json:"groups,omitempty"`
}

type planResult struct {
	SwarmID string `json:"swarm_id"`
	Title   string `json:"title"`
	Groups  int    `json:"groups"`
}

func validName(name string) bool {
	switch name {
	case mentionAll, "lead", "operator", "everyone", system:
		return false
	}
	return memberName.MatchString(name)
}

func invalidName(name string) error {
	return failure("name_invalid", "Use 1 to 32 lowercase letters, digits or hyphens, starting with a letter. "+
		"Reserved names and names shared by groups and members are unavailable.", details{fieldName: name})
}

func plan(ctx context.Context, c call, in planInput) (planResult, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return planResult{}, err
	}
	if a.role != roleLead {
		return planResult{}, forbidden("the swarm lead")
	}
	if err := validatePlan(in); err != nil {
		return planResult{}, err
	}
	result := planResult{SwarmID: a.swarmID}
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		return updatePlan(ctx, tx, a.swarmID, in, &result)
	})
	return result, err
}

func validatePlan(in planInput) error {
	if in.Title != nil && utf8.RuneCountInString(*in.Title) > 80 {
		return invalid("title", "use up to 80 characters")
	}
	if in.ObjectiveLine != nil && utf8.RuneCountInString(*in.ObjectiveLine) > 160 {
		return invalid("objective_line", "use up to 160 characters")
	}
	if in.Groups == nil {
		return nil
	}
	if len(*in.Groups) > maxGroups {
		return tooLarge("plan", "groups", maxGroups, len(*in.Groups))
	}
	names := make(map[string]bool)
	for _, group := range *in.Groups {
		if !validName(group.Name) || names[group.Name] {
			return invalidName(group.Name)
		}
		if strings.TrimSpace(group.Title) == "" {
			return invalid("groups.title", "provide a title")
		}
		if group.Kind != "" && !slices.Contains(groupKinds, group.Kind) {
			return invalid("groups.kind", "use "+strings.Join(groupKinds, ", "))
		}
		names[group.Name] = true
	}
	return nil
}

func updatePlan(ctx context.Context, tx *sql.Tx, id string, in planInput, result *planResult) error {
	var state, objective string
	err := tx.QueryRowContext(ctx, "SELECT state, objective, title FROM swarms WHERE id = ?", id).
		Scan(&state, &objective, &result.Title)
	if err != nil {
		return err
	}
	if state != stateOpen {
		return invalidState(state)
	}
	if in.Title != nil {
		result.Title = firstNonempty(*in.Title, defaultTitle(objective))
	}
	_, err = tx.ExecContext(ctx, `UPDATE swarms SET title = ?, objective_line = COALESCE(?, objective_line)
		WHERE id = ?`, result.Title, in.ObjectiveLine, id)
	if err != nil {
		return err
	}
	if in.Groups != nil {
		if err := replaceGroups(ctx, tx, id, *in.Groups); err != nil {
			return err
		}
	}
	if in.Groups != nil || in.Title != nil || in.ObjectiveLine != nil {
		if err := appendSystemMessage(ctx, tx, id, "The swarm plan changed."); err != nil {
			return err
		}
	}
	return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM groups WHERE swarm_id = ?", id).Scan(&result.Groups)
}

func replaceGroups(ctx context.Context, tx *sql.Tx, id string, groups []group) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM groups WHERE swarm_id = ?", id); err != nil {
		return err
	}
	for i, entry := range groups {
		var taken bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM members WHERE swarm_id = ? AND name = ?)",
			id, entry.Name).Scan(&taken)
		if err != nil {
			return err
		}
		if taken {
			return invalidName(entry.Name)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO groups (swarm_id, name, title, position, kind)
			VALUES (?, ?, ?, ?, NULLIF(?, ''))`, id, entry.Name, entry.Title, i, entry.Kind)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE members SET group_name = '' WHERE swarm_id = ? AND group_name <> ''
		AND group_name NOT IN (SELECT name FROM groups WHERE swarm_id = ?)`, id, id)
	return err
}
