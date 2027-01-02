package cli

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// defaultTerminalExecYield is the yield of the daemon for a request without one.
const defaultTerminalExecYield = 10 * time.Second

type TerminalExecRequest struct {
	Restartable bool                         `json:"restartable,omitzero"`
	Ready       *terminalpkg.ReadyCheck      `json:"ready,omitzero"`
	Credentials []contract.CredentialBinding `json:"credentials,omitempty"`
	Worktree    string                       `json:"worktree,omitempty"`
	Command     string                       `json:"command"`
	Args        []string                     `json:"args,omitempty"`
	Cwd         string                       `json:"cwd,omitempty"`
	Env         map[string]string            `json:"env,omitempty"`
	YieldMs     int                          `json:"yield_ms,omitzero"`
	Visible     bool                         `json:"visible,omitzero"`
	Output      terminalpkg.OutputShape      `json:"output"`
}

type TerminalReadOptions struct {
	View     string
	MaxBytes int
	SinceSeq uint64
	FromLine int
	ToLine   int
	Grep     string
}

type TerminalInputRequestQuery struct {
	TerminalID string
}

type TerminalInputRequests struct {
	Pending  []terminalpkg.PendingInputRequest  `json:"pending"`
	Resolved []terminalpkg.ResolvedInputRequest `json:"resolved"`
}

type TerminalJournalQuery struct {
	Actor      string
	Since      string
	TerminalID string
	Failed     bool
	Limit      int
	Cursor     string
}

type TerminalAgentClient interface {
	TerminalClient
	ExecTerminal(context.Context, string, TerminalExecRequest) (terminalpkg.ExecResult, error)
	ReadTerminal(context.Context, string, string, TerminalReadOptions) (terminalpkg.ReadResult, error)
	SignalTerminal(context.Context, string, string, string) error
	ListTerminalInputRequests(
		context.Context,
		string,
		TerminalInputRequestQuery,
	) (TerminalInputRequests, error)
	AnswerTerminalInputRequest(context.Context, string, string, string, []byte) (int, bool, error)
	RejectTerminalInputRequest(context.Context, string, string, string, string) error
	QueryTerminalJournal(context.Context, string, TerminalJournalQuery) (terminalpkg.Page, error)
	ControlTerminalRecording(context.Context, string, string, string) (terminalpkg.RecordingRef, error)
}

var _ TerminalAgentClient = (*daemonClient)(nil)

func (c *daemonClient) ExecTerminal(
	ctx context.Context,
	workspace string,
	request TerminalExecRequest,
) (terminalpkg.ExecResult, error) {
	var response contract.TerminalExecResponse
	yield := cmp.Or(time.Duration(request.YieldMs)*time.Millisecond, defaultTerminalExecYield)
	if request.Credentials != nil {
		if len(request.Credentials) == 0 {
			return terminalpkg.ExecResult{}, terminalBindingError()
		}
		yield += terminalCredentialWait
	}
	if err := c.doJSONWithWait(
		ctx, yield, http.MethodPost, terminalClientPath(workspace)+"/exec", terminalCleanupQuery(),
		terminalExecRequestContract(request), &response,
	); err != nil {
		return terminalpkg.ExecResult{}, err
	}
	result, err := terminalExecResultFromContract(response)
	if err != nil {
		return terminalpkg.ExecResult{}, wrapCLIError("cli: decode terminal exec response", err)
	}
	return result, nil
}

func (c *daemonClient) ReadTerminal(
	ctx context.Context,
	workspace string,
	id string,
	options TerminalReadOptions,
) (terminalpkg.ReadResult, error) {
	query := terminalContextQuery()
	query.Set("include_run", toolBoolTrue)
	query.Set("view", options.View)
	setTerminalPositiveInt(query, "max_bytes", options.MaxBytes)
	setTerminalPositiveUint64(query, "since_seq", options.SinceSeq)
	setTerminalPositiveInt(query, cliFromKey, options.FromLine)
	setTerminalPositiveInt(query, "to", options.ToLine)
	if options.Grep != "" {
		query.Set("grep", options.Grep)
	}
	var response contract.TerminalReadResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(id)) + "/read"
	if err := c.doJSON(ctx, http.MethodGet, path, query, nil, &response); err != nil {
		return terminalpkg.ReadResult{}, err
	}
	sequence, err := response.Seq.Uint64()
	if err != nil {
		return terminalpkg.ReadResult{}, wrapCLIError("cli: decode terminal read sequence", err)
	}
	spill, err := terminalSpillFromContractStrict(response.Spill)
	if err != nil {
		return terminalpkg.ReadResult{}, wrapCLIError("cli: decode terminal read spill", err)
	}
	return terminalpkg.ReadResult{
		Run:          response.Run,
		Ended:        response.Ended,
		Content:      response.Content,
		Seq:          sequence,
		Truncated:    response.Truncated,
		Busy:         response.Busy,
		Untrusted:    response.Untrusted,
		Spill:        spill,
		InputPending: response.InputPending,
	}, nil
}

func (c *daemonClient) SignalTerminal(ctx context.Context, workspace, id, signal string) error {
	path := terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(id)) + "/signal"
	if !slices.Contains(contract.TerminalSignalValues(), signal) {
		return cliErrorf("unsupported terminal signal %q", signal)
	}
	info, err := c.GetTerminal(ctx, workspace, id)
	if err != nil {
		return err
	}
	return c.doJSON(ctx, http.MethodPost, path, nil, contract.TerminalSignalRequest{Run: info.Run,
		Signal: contract.TerminalSignal(signal),
	}, nil)
}

func (c *daemonClient) ListTerminalInputRequests(
	ctx context.Context,
	workspace string,
	queryInput TerminalInputRequestQuery,
) (TerminalInputRequests, error) {
	query := terminalContextQuery()
	if queryInput.TerminalID != "" {
		query.Set("terminal_id", queryInput.TerminalID)
	}
	var response contract.TerminalInputRequestsResponse
	if err := c.doJSON(
		ctx,
		http.MethodGet,
		terminalClientPath(workspace)+"/input-requests",
		query,
		nil,
		&response,
	); err != nil {
		return TerminalInputRequests{}, err
	}
	requests, err := terminalInputRequestsFromContract(response)
	if err != nil {
		return TerminalInputRequests{}, wrapCLIError("cli: decode terminal input response", err)
	}
	return requests, nil
}

func (c *daemonClient) AnswerTerminalInputRequest(
	ctx context.Context,
	workspace, terminalID, requestID string,
	input []byte,
) (int, bool, error) {
	var response contract.TerminalInputAnswerResponse
	path := terminalInputRequestPath(workspace, terminalID, requestID) + "/answer"
	if err := c.doJSON(
		ctx,
		http.MethodPost,
		path,
		nil,
		contract.TerminalAnswerInputRequest{Input: new(string(input))},
		&response,
	); err != nil {
		return 0, false, err
	}
	if response.DeliveredBytes == nil {
		return 0, response.Redacted, nil
	}
	return *response.DeliveredBytes, response.Redacted, nil
}

func (c *daemonClient) RejectTerminalInputRequest(
	ctx context.Context,
	workspace, terminalID, requestID, reason string,
) error {
	path := terminalInputRequestPath(workspace, terminalID, requestID) + "/reject"
	return c.doJSON(ctx, http.MethodPost, path, nil, contract.TerminalRejectInputRequest{Reason: reason}, nil)
}

func (c *daemonClient) QueryTerminalJournal(
	ctx context.Context,
	workspace string,
	queryInput TerminalJournalQuery,
) (terminalpkg.Page, error) {
	query := make(url.Values)
	setTerminalString(query, "actor", queryInput.Actor)
	setTerminalString(query, "since", queryInput.Since)
	setTerminalString(query, "terminal_id", queryInput.TerminalID)
	setTerminalString(query, "cursor", queryInput.Cursor)
	setTerminalPositiveInt(query, "limit", queryInput.Limit)
	if queryInput.Failed {
		query.Set("failed", "true")
	}
	var response contract.TerminalJournalResponse
	if err := c.doJSON(
		ctx,
		http.MethodGet,
		terminalClientPath(workspace)+"/journal",
		query,
		nil,
		&response,
	); err != nil {
		return terminalpkg.Page{}, err
	}
	entries := make([]terminalpkg.CommandRow, 0, len(response.Entries))
	for _, row := range response.Entries {
		entries = append(entries, contract.TerminalCommandRowFromPayload(row))
	}
	next := ""
	if response.Next != nil {
		next = *response.Next
	}
	return terminalpkg.Page{Entries: entries, Next: next}, nil
}

func (c *daemonClient) ControlTerminalRecording(
	ctx context.Context,
	workspace, terminalID, action string,
) (terminalpkg.RecordingRef, error) {
	request, err := terminalRecordingRequest(action)
	if err != nil {
		return terminalpkg.RecordingRef{}, err
	}
	var response contract.TerminalRecordingResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(terminalID)) + "/recording"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return terminalpkg.RecordingRef{}, err
	}
	recording, err := terminalRecordingFromContract(response.Recording)
	if err != nil {
		return terminalpkg.RecordingRef{}, wrapCLIError("cli: decode terminal recording response", err)
	}
	return recording, nil
}

func terminalInputRequestPath(workspace, terminalID, requestID string) string {
	return terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(terminalID)) +
		"/input-requests/" + url.PathEscape(strings.TrimSpace(requestID))
}

func setTerminalString(query url.Values, key, value string) {
	if value != "" {
		query.Set(key, value)
	}
}

func setTerminalPositiveInt(query url.Values, key string, value int) {
	if value > 0 {
		query.Set(key, strconv.Itoa(value))
	}
}

func setTerminalPositiveUint64(query url.Values, key string, value uint64) {
	if value > 0 {
		query.Set(key, strconv.FormatUint(value, 10))
	}
}
