package cli

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

type TerminalCreateRequest = contract.TerminalCreateRequest

type TerminalExitRecord struct {
	BackgroundCleanupFailed    bool      `json:"background_cleanup_failed,omitzero"`
	BackgroundProcessesStopped bool      `json:"background_processes_stopped,omitzero"`
	Cause                      string    `json:"cause"`
	Code                       *int      `json:"code,omitzero"`
	Signal                     *string   `json:"signal,omitzero"`
	At                         time.Time `json:"at"`
}

type TerminalAttachOptions struct {
	Mode     string
	Flow     string
	AfterSeq uint64
	Cols     uint16
	Rows     uint16
}

type TerminalClient interface {
	workspaceLookupClient
	CreateTerminal(context.Context, string, string, TerminalCreateRequest) (contract.TerminalInfoPayload, error)
	ListTerminals(context.Context, string) ([]contract.TerminalInfoPayload, error)
	GetTerminal(context.Context, string, string) (contract.TerminalInfoPayload, error)
	DeleteTerminal(context.Context, string, string, string) (TerminalExitRecord, error)
	AttachTerminal(context.Context, string, string, TerminalAttachOptions, io.Reader, io.Writer) error
}

var _ TerminalClient = (*daemonClient)(nil)

func (c *daemonClient) CreateTerminal(
	ctx context.Context,
	workspace, sessionID string,
	request TerminalCreateRequest,
) (contract.TerminalInfoPayload, error) {
	query := terminalInfoQuery()
	setTerminalString(query, "session_id", strings.TrimSpace(sessionID))
	var response contract.TerminalResponse
	if err := c.doJSON(ctx, http.MethodPost, terminalClientPath(workspace), query, request, &response); err != nil {
		return contract.TerminalInfoPayload{}, err
	}
	return response.Terminal, nil
}

func (c *daemonClient) ListTerminals(
	ctx context.Context,
	workspace string,
) ([]contract.TerminalInfoPayload, error) {
	var response contract.TerminalListResponse
	if err := c.doJSON(
		ctx, http.MethodGet, terminalClientPath(workspace), terminalInfoQuery(), nil, &response,
	); err != nil {
		return nil, err
	}
	return response.Terminals, nil
}

func (c *daemonClient) GetTerminal(
	ctx context.Context,
	workspace, id string,
) (contract.TerminalInfoPayload, error) {
	var response contract.TerminalResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(id))
	if err := c.doJSON(ctx, http.MethodGet, path, terminalInfoQuery(), nil, &response); err != nil {
		return contract.TerminalInfoPayload{}, err
	}
	return response.Terminal, nil
}

func (c *daemonClient) DeleteTerminal(
	ctx context.Context,
	workspace, id, signal string,
) (TerminalExitRecord, error) {
	var response contract.TerminalExitResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(strings.TrimSpace(id))
	info, err := c.GetTerminal(ctx, workspace, id)
	if err != nil {
		return TerminalExitRecord{}, err
	}
	if info.Ended != nil {
		query := url.Values{"run": {strconv.Itoa(info.Run)}}
		if err := c.doJSON(ctx, http.MethodDelete, path+"/record", query, nil, nil); err != nil {
			return TerminalExitRecord{}, err
		}
		return TerminalExitRecord{Cause: info.Ended.Reason, At: info.Ended.At}, nil
	}
	request := contract.TerminalCloseRequest{Run: info.Run, Signal: contract.TerminalSignal(signal)}
	if err := c.doJSON(ctx, http.MethodDelete, path, terminalCleanupQuery(), request, &response); err != nil {
		return TerminalExitRecord{}, err
	}
	if response.Exit == nil {
		return TerminalExitRecord{}, cliErrorf("terminal close response is missing exit")
	}
	var exitSignal *string
	if response.Exit.Signal != nil {
		exitSignal = new(string(*response.Exit.Signal))
	}
	return TerminalExitRecord{
		BackgroundCleanupFailed:    response.Exit.BackgroundCleanupFailed,
		BackgroundProcessesStopped: response.Exit.BackgroundProcessesStopped,
		Cause: string(
			response.Exit.Cause,
		),
		Code:   response.Exit.Code,
		Signal: exitSignal,
		At:     response.Exit.At,
	}, nil
}

// terminalContextQuery asks for the owner, the program, and the input state of a terminal.
func terminalContextQuery() url.Values {
	return url.Values{"include_context": {toolBoolTrue}}
}

func terminalCleanupQuery() url.Values {
	return url.Values{"include_cleanup": {toolBoolTrue}}
}

func terminalInfoQuery() url.Values {
	query := terminalCleanupQuery()
	query.Set("include_context", toolBoolTrue)
	query.Set("include_run", toolBoolTrue)
	return query
}

func terminalClientPath(workspace string) string {
	return "/api/workspaces/" + url.PathEscape(strings.TrimSpace(workspace)) + "/terminals"
}
