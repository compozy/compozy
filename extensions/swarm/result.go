package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

type runOutcome string

const (
	outcomeDelivered runOutcome = "delivered"
	outcomePartly    runOutcome = "partly"
	outcomeCancelled runOutcome = "cancelled" //nolint:misspell // Wire and stored value.
)

const (
	maxResultText  = 200
	maxResultProof = 160
	maxResultLinks = 8
	maxLinkLabel   = 80
	maxLinkURL     = 2048
	maxLeftItems   = 12
	maxLeftTitle   = 160
	maxLeftDetail  = 600
)

const (
	fieldOutcome       = "outcome"
	fieldDeriveOutcome = "derive_outcome"
	fieldItem          = "item"
	unitCharacters     = "characters"
)

type resultLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type leftInput struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

type leftItem struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Detail  string `json:"detail,omitempty"`
	Handled bool   `json:"handled"`
}

// runResult is the structured end of a swarm. The full summary stays a separate text.
type runResult struct {
	Outcome  runOutcome   `json:"outcome,omitempty"`
	Sentence string       `json:"sentence,omitempty"`
	Links    []resultLink `json:"links,omitempty"`
	Proof    string       `json:"proof,omitempty"`
	Left     []leftItem   `json:"left,omitempty"`
}

// leftDetail returns the detail of an item, or nothing for an ID that the result does not have.
func (r *runResult) leftDetail(id string) string {
	if r == nil {
		return ""
	}
	for i := range r.Left {
		if strconv.Itoa(r.Left[i].ID) == id {
			return r.Left[i].Detail
		}
	}
	return ""
}

type finishInput struct {
	controlInput
	Summary string       `json:"summary"`
	Outcome runOutcome   `json:"outcome,omitempty"`
	Result  string       `json:"result,omitempty"`
	Links   []resultLink `json:"links,omitempty"`
	Proof   string       `json:"proof,omitempty"`
	Left    []leftInput  `json:"left,omitempty"`
	// DeriveOutcome is for the operator only. It makes Summary optional and excludes Outcome.
	DeriveOutcome bool `json:"derive_outcome,omitempty"`
}

func (in *finishInput) validate(operator bool) error {
	if in.DeriveOutcome && !operator {
		return invalid(fieldDeriveOutcome, "Only the operator can use this field")
	}
	if in.DeriveOutcome && in.Outcome != "" {
		return invalid(fieldOutcome, "do not combine outcome with derive_outcome")
	}
	if strings.TrimSpace(in.Summary) == "" && !in.DeriveOutcome {
		return invalid(fieldSummary, "provide a summary")
	}
	if len(in.Summary) > maxMessageBytes {
		return tooLarge(fieldSummary, "bytes", maxMessageBytes, len(in.Summary))
	}
	switch in.Outcome {
	case "", outcomeDelivered, outcomePartly, outcomeCancelled:
	default:
		return invalid(fieldOutcome, fmt.Sprintf("use %s, %s or %s", outcomeDelivered, outcomePartly, outcomeCancelled))
	}
	if err := validateResultLine("result", in.Result, maxResultText); err != nil {
		return err
	}
	if err := validateResultLine("proof", in.Proof, maxResultProof); err != nil {
		return err
	}
	if err := validateResultLinks(in.Links); err != nil {
		return err
	}
	return validateLeftItems(in.Left)
}

func validateResultLine(field, value string, limit int) error {
	if strings.ContainsFunc(value, isLineBreak) {
		return invalid(field, "Use one line")
	}
	return validateResultLength(field, value, limit)
}

func validateResultLength(field, value string, limit int) error {
	if count := utf8.RuneCountInString(value); count > limit {
		return tooLarge(field, unitCharacters, limit, count)
	}
	return nil
}

func validateResultLinks(links []resultLink) error {
	if len(links) > maxResultLinks {
		return tooLarge("links", "links", maxResultLinks, len(links))
	}
	for i, link := range links {
		field := fmt.Sprintf("links[%d]", i)
		if strings.TrimSpace(link.Label) == "" {
			return invalid(field+".label", "provide a label")
		}
		if err := validateResultLine(field+".label", link.Label, maxLinkLabel); err != nil {
			return err
		}
		if err := validateResultLength(field+".url", link.URL, maxLinkURL); err != nil {
			return err
		}
		if !validResultURL(link.URL) {
			return invalid(field+".url", "Use an http or https URL")
		}
	}
	return nil
}

// validResultURL accepts only what the panel host accepts, so a stored link never breaks the panel.
func validResultURL(raw string) bool {
	if strings.TrimSpace(raw) != raw || strings.Contains(raw, `\`) {
		return false
	}
	target, err := url.Parse(raw)
	return err == nil && (target.Scheme == "http" || target.Scheme == "https") &&
		target.Hostname() != "" && target.User == nil
}

func validateLeftItems(items []leftInput) error {
	if len(items) > maxLeftItems {
		return tooLarge("left", "items", maxLeftItems, len(items))
	}
	for i, item := range items {
		field := fmt.Sprintf("left[%d]", i)
		if strings.TrimSpace(item.Title) == "" {
			return invalid(field+".title", "provide a title")
		}
		if err := validateResultLength(field+".title", item.Title, maxLeftTitle); err != nil {
			return err
		}
		if err := validateResultLength(field+".detail", item.Detail, maxLeftDetail); err != nil {
			return err
		}
	}
	return nil
}

// deriveOutcome reads the task states that apply after the end of the swarm. It returns no outcome when all
// tasks are finished or no task exists, because only the lead can say that a swarm delivered.
func deriveOutcome(tasks []taskStatus) runOutcome {
	finished := finishedTasks(tasks)
	switch {
	case finished == len(tasks):
		return ""
	case finished == 0:
		return outcomeCancelled
	default:
		return outcomePartly
	}
}

func finishedTasks(tasks []taskStatus) int {
	finished := 0
	for _, task := range tasks {
		if task == taskFinished {
			finished++
		}
	}
	return finished
}

func derivedSummary(tasks []taskStatus) string {
	if len(tasks) == 0 {
		return "The operator closed the swarm. It had no tasks."
	}
	return fmt.Sprintf("The operator closed the swarm. %d of %d tasks finished.", finishedTasks(tasks), len(tasks))
}

// recordResult runs only in the transaction that starts the finish. A later call never changes a stored result.
func recordResult(ctx context.Context, tx *sql.Tx, id string, end *finishInput) error {
	outcome, summary := end.Outcome, end.Summary
	if end.DeriveOutcome {
		tasks, err := finalTasks(ctx, tx, id)
		if err != nil {
			return err
		}
		outcome = deriveOutcome(tasks)
		if strings.TrimSpace(summary) == "" {
			summary = derivedSummary(tasks)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE swarms SET final_summary = ?, outcome = NULLIF(?, ''),
		result_text = NULLIF(?, ''), result_proof = NULLIF(?, '') WHERE id = ?`,
		summary, string(outcome), strings.TrimSpace(end.Result), strings.TrimSpace(end.Proof), id); err != nil {
		return fmt.Errorf("swarm %s: record result: %w", id, err)
	}
	for i, link := range end.Links {
		if _, err := tx.ExecContext(ctx, "INSERT INTO swarm_links (swarm_id, position, label, url) VALUES (?, ?, ?, ?)",
			id, i, link.Label, link.URL); err != nil {
			return fmt.Errorf("swarm %s: record result link: %w", id, err)
		}
	}
	for i, item := range end.Left {
		if _, err := tx.ExecContext(ctx, `INSERT INTO swarm_left (swarm_id, id, title, detail)
			VALUES (?, ?, ?, NULLIF(?, ''))`, id, i+1, item.Title, item.Detail); err != nil {
			return fmt.Errorf("swarm %s: record left item: %w", id, err)
		}
	}
	return nil
}

// finalTasks reads the task states after recordSwarmPause marked the members that leave.
func finalTasks(ctx context.Context, tx *sql.Tx, id string) (tasks []taskStatus, err error) {
	// Step 3 commits to a new assignment before the switch clears the old report.
	rows, err := tx.QueryContext(ctx, `SELECT m.name, m.kind, m.state,
		CASE WHEN r.id IS NULL THEN m.assignment_state ELSE 'open' END,
		CASE WHEN r.id IS NULL THEN COALESCE(m.done_summary_seq, 0) ELSE 0 END
		FROM members m LEFT JOIN member_restarts r ON r.swarm_id=m.swarm_id AND r.member_name=m.name
			AND r.state='running' AND r.step=3
		WHERE m.swarm_id = ? AND m.kind <> 'lead' ORDER BY m.rowid`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read final tasks: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m memberRecord
		if err := rows.Scan(&m.name, &m.kind, &m.state, &m.assignmentState, &m.doneSummarySeq); err != nil {
			return nil, fmt.Errorf("swarm %s: read final task: %w", id, err)
		}
		if m.joined() {
			tasks = append(tasks, taskState(m, true))
		}
	}
	return tasks, rows.Err()
}

func loadRunResult(ctx context.Context, tx *sql.Tx, id string) (*runResult, error) {
	var result runResult
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(outcome, ''), COALESCE(result_text, ''), COALESCE(result_proof, '')
		FROM swarms WHERE id = ?`, id).Scan(&result.Outcome, &result.Sentence, &result.Proof)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read result: %w", id, err)
	}
	if result.Links, err = loadResultLinks(ctx, tx, id); err != nil {
		return nil, fmt.Errorf("swarm %s: read result links: %w", id, err)
	}
	if result.Left, err = loadLeftItems(ctx, tx, id); err != nil {
		return nil, fmt.Errorf("swarm %s: read left items: %w", id, err)
	}
	if result.Outcome == "" && result.Sentence == "" && result.Proof == "" &&
		len(result.Links) == 0 && len(result.Left) == 0 {
		return nil, nil
	}
	return &result, nil
}

func loadResultLinks(ctx context.Context, tx *sql.Tx, id string) (links []resultLink, err error) {
	rows, err := tx.QueryContext(ctx, "SELECT label, url FROM swarm_links WHERE swarm_id = ? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var link resultLink
		if err := rows.Scan(&link.Label, &link.URL); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

func loadLeftItems(ctx context.Context, tx *sql.Tx, id string) (items []leftItem, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, COALESCE(detail, ''), handled_at IS NOT NULL
		FROM swarm_left WHERE swarm_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var item leftItem
		if err := rows.Scan(&item.ID, &item.Title, &item.Detail, &item.Handled); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type markHandledInput struct {
	controlInput
	Item    int  `json:"item"`
	Handled bool `json:"handled"`
}

type markHandledResult struct {
	SwarmID string `json:"swarm_id"`
	Item    int    `json:"item"`
	Handled bool   `json:"handled"`
	Open    int    `json:"open"`
}

func markHandled(ctx context.Context, c call, in markHandledInput) (markHandledResult, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return markHandledResult{}, err
	}
	if a.role != roleOperator {
		return markHandledResult{}, forbidden("the operator")
	}
	id, err := resolveSwarm(a, in.SwarmID)
	if err != nil {
		return markHandledResult{}, err
	}
	result := markHandledResult{SwarmID: id, Item: in.Item, Handled: in.Handled}
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		state, err := messageSwarmState(ctx, tx, id)
		if err != nil {
			return err
		}
		if state != stateFinished {
			return invalidState(state)
		}
		update, err := tx.ExecContext(ctx, `UPDATE swarm_left SET handled_at = CASE WHEN ?
			THEN COALESCE(handled_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')) END
			WHERE swarm_id = ? AND id = ?`, in.Handled, id, in.Item)
		if err != nil {
			return fmt.Errorf("swarm %s: mark left item %d: %w", id, in.Item, err)
		}
		changed, err := update.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return invalid(fieldItem, "use the ID of an item in result.left of ext__swarm__status")
		}
		if err := recordLeadFacts(ctx, tx, id); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM swarm_left WHERE swarm_id = ? AND handled_at IS NULL", id).
			Scan(&result.Open)
	})
	if err != nil {
		return markHandledResult{}, err
	}
	return result, nil
}
