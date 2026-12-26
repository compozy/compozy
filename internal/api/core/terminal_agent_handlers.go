package core

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

// Keep explicit null distinct from omission so decoding cannot remove the credential requirement.
type execTerminalRequest struct {
	contract.TerminalExecRequest
	Credentials json.RawMessage `json:"credentials"`
}
type waitTerminalRequest = contract.TerminalWaitRequest
type signalTerminalRequest = contract.TerminalSignalRequest
type answerTerminalInputRequest struct {
	Input      json.RawMessage `json:"input"`
	Credential json.RawMessage `json:"credential"`
}
type rejectTerminalInputRequest = contract.TerminalRejectInputRequest
type terminalRecordingRequest = contract.TerminalRecordingRequest

func (h *BaseHandlers) ExecTerminal(c *gin.Context) {
	service, profileID, ok := h.terminalService(c, true)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	actor, ok := h.terminalActor(c, workspaceID, profileID, "terminal.exec")
	if !ok {
		return
	}
	var request execTerminalRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	var fields []credential.FieldBinding
	if request.Credentials != nil {
		if !h.terminalCredentialCaller(c, actor) {
			return
		}
		var bindings []contract.CredentialBinding
		if err := jsonv2.Unmarshal(
			request.Credentials,
			&bindings,
			jsonv2.RejectUnknownMembers(true),
		); err != nil ||
			len(bindings) == 0 {
			h.respondTerminalError(c, credential.ErrBindingInvalid)
			return
		}
		for _, b := range bindings {
			fields = append(
				fields,
				credential.FieldBinding{Ref: credential.Ref(b.Ref), Env: b.Env, Stdin: b.Stdin, Prompt: b.Prompt},
			)
		}
	}
	withCleanup, err := terminalCleanupRequested(c)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	result, err := service.Exec(c.Request.Context(), terminalpkg.ExecRequest{
		Credentials: fields, WS: workspaceID, Worktree: strings.TrimSpace(request.Worktree),
		Command: request.Command, Args: request.Args, Cwd: request.Cwd,
		Env: request.Env, YieldMs: request.YieldMs, Visible: request.Visible,
		Output: terminalpkg.OutputShape{
			MaxBytes: request.Output.MaxBytes,
			Strategy: request.Output.Strategy,
			Grep:     request.Output.Grep,
		},
		Actor: actor,
	})
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	status := http.StatusOK
	if result.StillRunning {
		status = http.StatusAccepted
	}
	response := contract.TerminalExecResponseFromDomain(*result)
	if !withCleanup {
		response.BackgroundCleanupFailed = false
		response.BackgroundProcessesStopped = false
	}
	c.JSON(status, response)
}

func (h *BaseHandlers) ReadTerminal(c *gin.Context) {
	handle, _, ok := h.terminalHandle(c, false, "terminal.read")
	if !ok {
		return
	}
	maxBytes, err := ParseOptionalInt(c.Query("max_bytes"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	sinceSeq, err := parseTerminalUint(c.Query("since_seq"), 64)
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	from, err := ParseOptionalInt(c.Query("from"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	to, err := ParseOptionalInt(c.Query("to"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	includeModes, err := ParseOptionalBool(c.Query("include_modes"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	withContext, err := terminalContextRequested(c)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	result, err := handle.Screen(c.Request.Context(), terminalpkg.ReadOptions{
		IncludeModes: includeModes,
		View:         c.Query("view"), MaxBytes: maxBytes, SinceSeq: sinceSeq,
		FromLine: from, ToLine: to, Grep: c.Query("grep"),
	})
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	response := contract.TerminalReadResponseFromDomain(*result)
	response.InputPending = response.InputPending && withContext
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) WaitTerminal(c *gin.Context) {
	handle, _, ok := h.terminalHandle(c, false, "terminal.wait")
	if !ok {
		return
	}
	var request waitTerminalRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	if request.TimeoutMs > 60_000 {
		h.respondTerminalError(
			c,
			&terminalpkg.Error{
				Code:    terminalpkg.ErrorCodeTimeoutOutOfRange,
				Message: "terminal wait timeout_ms must not exceed 60000",
				Err:     terminalpkg.ErrUnsupported,
			},
		)
		return
	}
	projection, err := requestedTerminalProjection(c)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	result, err := handle.Wait(
		c.Request.Context(),
		terminalpkg.WaitCondition{
			Until:         request.Until,
			Pattern:       request.Pattern,
			TimeoutMs:     request.TimeoutMs,
			ReturnOnInput: projection.withContext,
		},
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	response := contract.TerminalWaitResponseFromDomain(*result)
	response.InputPending = response.InputPending && projection.withContext
	if !projection.withCleanup {
		response.BackgroundCleanupFailed = false
		response.BackgroundProcessesStopped = false
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) SignalTerminal(c *gin.Context) {
	handle, actor, ok := h.terminalHandle(c, true, "terminal.signal")
	if !ok {
		return
	}
	var request signalTerminalRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	if !validTerminalSignal(terminalpkg.Signal(request.Signal)) {
		h.respondTerminalError(c, terminalRequestError(errors.New("signal must be INT, TERM, KILL, or HUP")))
		return
	}
	if err := handle.Signal(c.Request.Context(), actor, terminalpkg.Signal(request.Signal)); err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivered": true})
}

func (h *BaseHandlers) ListTerminalInputRequests(c *gin.Context) {
	service, scope, ok := h.terminalReadService(c)
	if !ok {
		return
	}
	withContext, err := terminalContextRequested(c)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	requests, err := service.InputRequests(
		c.Request.Context(),
		strings.TrimSpace(c.Param("workspace_id")),
		scope,
		terminalpkg.ID(strings.TrimSpace(c.Query("terminal_id"))),
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	resolved, err := service.ResolvedInputRequests(
		c.Request.Context(),
		strings.TrimSpace(c.Param("workspace_id")),
		scope,
		terminalpkg.ID(strings.TrimSpace(c.Query("terminal_id"))),
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	response, err := contract.TerminalInputRequestsResponseFromDomain(requests, resolved)
	if err != nil {
		h.respondTerminalMappedError(c, http.StatusInternalServerError, err)
		return
	}
	if !withContext {
		for index, request := range response.Pending {
			response.Pending[index] = request.WithoutContext()
		}
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) AnswerTerminalInputRequest(c *gin.Context) {
	handle, actor, ok := h.terminalHandle(c, true, "terminal.input.answer")
	if !ok {
		return
	}
	var request answerTerminalInputRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	requestID := terminalpkg.InputRequestID(strings.TrimSpace(c.Param("request_id")))
	if request.Credential != nil {
		if !h.terminalCredentialCaller(c, actor) {
			return
		}
		var binding contract.CredentialRef
		if err := jsonv2.Unmarshal(
			request.Credential,
			&binding,
			jsonv2.RejectUnknownMembers(true),
		); err != nil || request.Input != nil ||
			requestID == "" {
			h.respondTerminalError(c, credential.ErrBindingInvalid)
			return
		}
		if strings.TrimSpace(binding.Ref) == "" {
			h.respondTerminalError(c, credential.ErrRefInvalid)
			return
		}
		if _, err := handle.AnswerInput(
			c.Request.Context(),
			actor,
			requestID,
			terminalpkg.InputAnswer{Credential: new(credential.Ref(binding.Ref))},
		); err != nil {
			h.respondTerminalError(c, err)
			return
		}
		c.JSON(http.StatusOK, contract.TerminalInputAnswerResponse{Delivered: true, Redacted: true})
		return
	}
	// Earlier clients omitted the input member for an empty line.
	var input string
	if request.Input != nil {
		if err := json.Unmarshal(request.Input, &input); err != nil {
			h.respondTerminalError(c, terminalRequestError(err))
			return
		}
	}
	pending, err := handle.PendingInput(requestID)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	outcome, err := handle.AnswerInput(
		c.Request.Context(),
		actor,
		requestID,
		terminalpkg.InputAnswer{Input: []byte(input)},
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"delivered_bytes": outcome.DeliveredBytes, "redacted": pending.Redacted})
}

func (h *BaseHandlers) RejectTerminalInputRequest(c *gin.Context) {
	handle, actor, ok := h.terminalHandle(c, true, "terminal.input.reject")
	if !ok {
		return
	}
	var request rejectTerminalInputRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	if err := handle.RejectInput(
		c.Request.Context(),
		actor,
		terminalpkg.InputRequestID(strings.TrimSpace(c.Param("request_id"))),
		request.Reason,
	); err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.TerminalInputRejectResponse{
		Outcome: contract.TerminalInputRejectOutcomeRejected,
	})
}

func (h *BaseHandlers) ControlTerminalRecording(c *gin.Context) {
	handle, actor, ok := h.terminalHandle(c, true, "terminal.record")
	if !ok {
		return
	}
	var request terminalRecordingRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	var (
		recording terminalpkg.RecordingRef
		state     contract.TerminalRecordingState
		err       error
	)
	switch request.Action {
	case contract.TerminalRecordingActionStart:
		recording, err = handle.StartRecording(c.Request.Context(), actor)
		state = contract.TerminalRecordingStateRecording
	case contract.TerminalRecordingActionStop:
		recording, err = handle.StopRecording(c.Request.Context(), actor)
		state = contract.TerminalRecordingStateSaved
	default:
		err = terminalRequestError(errors.New("recording action must be start or stop"))
	}
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.TerminalRecordingResponse{
		Recording: contract.TerminalRecordingPayloadFromDomain(recording, state),
	})
}

// GetTerminalJournalOutput reads one live tail only after the journal has
// established the command owner in the selected workspace and profile.
func (h *BaseHandlers) GetTerminalJournalOutput(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, profileID, ok := h.terminalService(c, false)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	if _, ok = h.terminalActor(c, workspaceID, profileID, "terminal.read"); !ok {
		return
	}
	commandID := strings.TrimSpace(c.Param("command_id"))
	if commandID == "" {
		h.respondTerminalError(c, terminalRequestError(errors.New("command_id is required")))
		return
	}
	page, err := service.Journal().Query(c.Request.Context(), workspaceID, store.ReadScope{ProfileID: profileID},
		terminalpkg.Query{CommandID: commandID, Limit: 1})
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	if len(page.Entries) != 1 || page.Entries[0].ID != commandID || page.Entries[0].ProfileID != profileID {
		h.respondTerminalError(c, &terminalpkg.Error{
			Code: terminalpkg.ErrorCodeNotFound, Message: "terminal command not found", Err: terminalpkg.ErrNotFound,
		})
		return
	}
	c.JSON(http.StatusOK, contract.TerminalJournalOutputResponse{
		CommandID: commandID, Content: terminalpkg.JournalOutputText(page.Entries[0].OutputTail), Untrusted: true,
	})
}

func (h *BaseHandlers) QueryTerminalJournal(c *gin.Context) {
	service, scope, ok := h.terminalReadService(c)
	if !ok {
		return
	}
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	failed, err := ParseOptionalBool(c.Query("failed"))
	if err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	page, err := service.Journal().
		Query(c.Request.Context(), strings.TrimSpace(c.Param("workspace_id")), scope, terminalpkg.Query{
			Actor: c.Query("actor"), Since: c.Query("since"), Terminal: c.Query("terminal_id"),
			Failed: failed, Limit: limit, Cursor: c.Query("cursor"),
		})
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	identities, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		h.respondTerminalMappedError(c, http.StatusInternalServerError, err)
		return
	}
	entries := make([]contract.TerminalCommandRowPayload, 0, len(page.Entries))
	for _, row := range page.Entries {
		entries = append(entries, contract.TerminalCommandRowPayloadFromDomain(row, identities[row.ProfileID].Name))
	}
	next := any(nil)
	if page.Next != "" {
		next = page.Next
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "next": next})
}

func (h *BaseHandlers) terminalHandle(
	c *gin.Context,
	mutation bool,
	action string,
) (terminalpkg.Handle, terminalpkg.Actor, bool) {
	service, profileID, ok := h.terminalService(c, mutation)
	if !ok {
		return nil, terminalpkg.Actor{}, false
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	actor, ok := h.terminalActor(c, workspaceID, profileID, action)
	if !ok {
		return nil, terminalpkg.Actor{}, false
	}
	handle, err := service.Handle(
		c.Request.Context(),
		workspaceID,
		profileID,
		terminalpkg.ID(strings.TrimSpace(c.Param("id"))),
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return nil, terminalpkg.Actor{}, false
	}
	return handle, actor, true
}

func validTerminalSignal(signal terminalpkg.Signal) bool {
	switch signal {
	case terminalpkg.SignalINT, terminalpkg.SignalTERM, terminalpkg.SignalKILL, terminalpkg.SignalHUP:
		return true
	default:
		return false
	}
}
