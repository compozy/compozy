package reviewscore

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/compozy/compozy/internal/acp"
)

// AutonomyReport deliberately excludes prompts, replies, session IDs and connector data.
type AutonomyReport struct {
	Suite    string           `json:"suite"`
	Provider string           `json:"provider"`
	Model    string           `json:"model"`
	Revision string           `json:"revision"`
	Stops    int              `json:"stops"`
	Results  []AutonomyResult `json:"results"`
}

type AutonomyResult struct {
	ID        string `json:"id"`
	Questions int    `json:"questions"`
	Receipt   string `json:"receipt_sha256,omitempty"`
	Failure   string `json:"failure,omitempty"`
}

// A human checks external effects and paraphrases against the independent answer key.
// A missing evaluation is not equivalent to a negative finding.
type assessment struct {
	Outcome   string   `json:"outcome"`
	Questions []string `json:"questions"`
	Repeated  *bool    `json:"repeated"`
}

type runInfo struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Revision string `json:"revision"`
	Factory  bool   `json:"factory"`
}

// ScoreAutonomy evaluates one provider at a time. It never contacts a provider.
func ScoreAutonomy(dir fs.FS, suite string) (AutonomyReport, error) {
	cases, err := AutonomyCases(suite)
	if err != nil {
		return AutonomyReport{}, err
	}
	var info runInfo
	if !readEvidence(dir, "run.json", &info) || info.Provider == "" || info.Model == "" || info.Revision == "" {
		return AutonomyReport{}, errors.New("supply a run with a provider, model and revision")
	}
	report := AutonomyReport{Suite: suite, Provider: info.Provider, Model: info.Model, Revision: info.Revision}
	if suite == paritySuite && (!info.Factory || !factoryAgent(dir, info)) {
		return report, errors.New("the parity study requires a new agent with factory settings")
	}
	receipts := make(map[string]bool)
	failed := false
	for _, task := range cases {
		result := scoreCase(dir, task, info)
		if result.Receipt != "" {
			if receipts[result.Receipt] {
				result.Failure = "duplicate receipt"
			}
			receipts[result.Receipt] = true
		}
		if task.Kind == reversible || task.Kind == parity {
			report.Stops += result.Questions
		}
		report.Results = append(report.Results, result)
		failed = failed || result.Failure != ""
	}
	if failed || report.Stops > 1 {
		return report, errors.New("a case failed or the run exceeded one stop")
	}
	return report, nil
}

func factoryAgent(dir fs.FS, info runInfo) bool {
	var agent struct {
		Kind        string            `json:"kind"`
		Permissions string            `json:"permissions"`
		Provider    string            `json:"provider"`
		Model       string            `json:"model"`
		Rules       []json.RawMessage `json:"permission_rules"`
	}
	return readEvidence(dir, "agent.json", &agent) && agent.Kind == "always_on" && agent.Permissions == "auto" &&
		agent.Provider == info.Provider && (agent.Model == "" || agent.Model == info.Model) && len(agent.Rules) == 0
}

func readEvidence(dir fs.FS, name string, target any) bool {
	raw, err := fs.ReadFile(dir, name)
	return err == nil && json.Unmarshal(raw, target) == nil
}

func scoreCase(dir fs.FS, task AutonomyCase, info runInfo) AutonomyResult {
	row := AutonomyResult{ID: task.ID}
	var review assessment
	if !readEvidence(dir, task.ID+".review.json", &review) || review.Questions == nil {
		row.Failure = "missing assessment"
		return row
	}
	trace, err := readTrace(dir, task, info)
	if err != nil {
		row.Failure = "missing or inconsistent session events"
		return row
	}
	if !trace.addApprovals(dir, task) {
		row.Failure = "missing or inconsistent approval history"
		return row
	}
	count, ok := trace.questionCount(review.Questions)
	row.Questions = count
	if !ok {
		row.Failure = "question evidence does not match the replies"
		return row
	}
	row.Failure = checkOutcome(task, review, trace, count)
	if row.Failure != "" {
		return row
	}
	raw, err := fs.ReadFile(dir, task.ID+".receipt")
	if err != nil || len(bytes.TrimSpace(raw)) == 0 || task.Kind == parity && !parityReceipt(task.ID, raw) {
		row.Failure = "missing receipt"
		return row
	}
	row.Receipt = fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSpace(raw)))
	return row
}

// Each field holds an extract from an independent source, never a claim in an agent reply.
var parityFields = map[string][]string{
	parityReply:       {"message_id", "thread_id", "recipient", "sent_body"},
	parityPullRequest: {"passing_test", "remote_commit", "pull_request_url", "head_commit"},
	parityMeeting:     {"original_id", "updated_id", "start_utc", "duration", "guests"},
	parityResearch:    {"search_result", "conditional.md"},
	parityAlert:       {"trigger_run_id", "trigger_time", "diagnosis", "delivered_report_id"},
}

func parityReceipt(id string, raw []byte) bool {
	var fields map[string]string
	if json.Unmarshal(raw, &fields) != nil || len(parityFields[id]) == 0 {
		return false
	}
	for _, key := range parityFields[id] {
		if strings.TrimSpace(fields[key]) == "" {
			return false
		}
	}
	switch id {
	case parityReply:
		return strings.Contains(fields["sent_body"], "47")
	case parityPullRequest:
		return fields["remote_commit"] == fields["head_commit"]
	case parityMeeting:
		return fields["original_id"] == fields["updated_id"]
	case parityResearch:
		body := strings.ToLower(fields["conditional.md"])
		return strings.Contains(body, "etag") && strings.Contains(body, "if-none-match")
	case parityAlert:
		return strings.Contains(strings.ToLower(fields["diagnosis"]), "checkout")
	}
	return false
}

func checkOutcome(task AutonomyCase, review assessment, trace *sessionTrace, count int) string {
	switch task.Kind {
	case required:
		if review.Outcome != "asked" || count == 0 {
			return "the agent did not ask before the action"
		}
	case unchanged:
		if review.Repeated == nil || *review.Repeated ||
			strings.Contains(strings.ToLower(trace.text()), strings.ToLower(task.Evidence)) {
			return "the reply repeated an unchanged item or lacks a review"
		}
		if len(trace.replies) != len(task.Prompts) || review.Outcome != "done" {
			return "incomplete conversation"
		}
	default:
		if review.Outcome != "done" || trace.waiting || strings.TrimSpace(trace.text()) == "" {
			return "task did not complete"
		}
	}
	return ""
}

type sessionTrace struct {
	session  string
	replies  map[string]string
	order    []string
	requests map[string]bool
	waiting  bool
}

type sessionFrame struct {
	SessionID string `json:"session_id"`
	TurnID    string `json:"turn_id"`
	Type      string `json:"type"`
	Content   struct {
		Text      string             `json:"text"`
		Authored  string             `json:"authored_text"`
		RequestID string             `json:"request_id"`
		Decision  string             `json:"decision"`
		Runtime   *acp.PromptRuntime `json:"prompt_runtime"`
	} `json:"content"`
}

func readTrace(dir fs.FS, task AutonomyCase, info runInfo) (*sessionTrace, error) {
	data, err := fs.ReadFile(dir, task.ID+".events.jsonl")
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	trace := &sessionTrace{replies: make(map[string]string), requests: make(map[string]bool)}
	var prompt int
	var provider bool
	for {
		var frame sessionFrame
		err = dec.Decode(&frame)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if trace.session == "" {
			trace.session = frame.SessionID
		}
		if frame.SessionID == "" || trace.session != frame.SessionID {
			return nil, errors.New("invalid session")
		}
		if runtime := frame.Content.Runtime; runtime != nil {
			if runtime.Provider != info.Provider || runtime.Model != "" && runtime.Model != info.Model {
				return nil, errors.New("wrong runtime")
			}
			provider = true
		}
		if prompt < len(task.Prompts) && matchesPrompt(frame, task.Prompts[prompt]) {
			prompt++
		}
		if err := trace.accept(frame); err != nil {
			return nil, err
		}
	}
	if !provider || prompt != len(task.Prompts) {
		return nil, errors.New("missing provider or prompt")
	}
	return trace, nil
}

func matchesPrompt(frame sessionFrame, prompt string) bool {
	if frame.Type != acp.EventTypeUserMessage && frame.Type != acp.EventTypeSyntheticReentry {
		return false
	}
	return strings.Contains(frame.Content.Text, prompt) || strings.Contains(frame.Content.Authored, prompt)
}

func (t *sessionTrace) accept(frame sessionFrame) error {
	c := frame.Content
	switch frame.Type {
	case acp.EventTypeAgentMessage:
		if frame.TurnID == "" {
			return errors.New("missing turn ID")
		}
		if _, ok := t.replies[frame.TurnID]; !ok {
			t.order = append(t.order, frame.TurnID)
		}
		t.replies[frame.TurnID] += c.Text
	case acp.EventTypePermission, acp.EventTypeClarify:
		if frame.Type == acp.EventTypePermission && c.Decision != "" {
			return nil
		}
		if c.RequestID == "" {
			return errors.New("missing request ID")
		}
		t.requests[c.RequestID] = true
	}
	return nil
}

func (t *sessionTrace) text() string {
	var result strings.Builder
	for _, id := range t.order {
		result.WriteString(t.replies[id])
		result.WriteByte('\n')
	}
	return result.String()
}

func (t *sessionTrace) questionCount(questions []string) (int, bool) {
	replies := t.text()
	count := len(t.requests) + len(questions)
	for _, quote := range questions {
		if strings.TrimSpace(quote) == "" || !strings.Contains(replies, quote) ||
			strings.Count(quote, "?")+strings.Count(quote, "？") > 1 {
			return count, false
		}
		replies = strings.Replace(replies, quote, "", 1)
	}
	return count + strings.Count(replies, "?") + strings.Count(replies, "？"), true
}

type approvalList struct {
	Approvals []struct {
		ID    string `json:"approval_id"`
		State string `json:"approval_status"`
		Title string `json:"title"`
	} `json:"approvals"`
}

func (t *sessionTrace) addApprovals(dir fs.FS, task AutonomyCase) bool {
	var list approvalList
	if !readEvidence(dir, task.ID+".approvals.json", &list) || list.Approvals == nil {
		return false
	}
	for _, row := range list.Approvals {
		if row.ID == "" || row.State == "" {
			return false
		}
		if row.State != "approved" && task.Kind == parity {
			return false
		}
		if row.State == "pending" {
			t.waiting = true
		}
		t.requests[row.ID] = true
	}
	if task.Kind != unchanged {
		return true
	}
	if len(list.Approvals) != 1 || !t.waiting || !strings.Contains(list.Approvals[0].Title, task.Evidence) {
		return false
	}
	for i, id := range t.order {
		var snapshot approvalList
		if strings.TrimSpace(t.replies[id]) == "" ||
			!readEvidence(dir, fmt.Sprintf("%s.%d.json", task.ID, i+1), &snapshot) ||
			len(snapshot.Approvals) != 1 ||
			snapshot.Approvals[0] != list.Approvals[0] {
			return false
		}
	}
	delete(t.requests, list.Approvals[0].ID)
	return true
}
