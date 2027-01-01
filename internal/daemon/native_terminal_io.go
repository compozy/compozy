package daemon

import (
	"context"
	"fmt"
	"strconv"

	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func checkTerminalAccess(info terminalpkg.Info, actor terminalpkg.Actor, run int, read bool) error {
	if (info.Ended != nil || read && run > 0 && run != info.Run) && !info.CanReadRecord(actor) {
		return &terminalpkg.Error{
			Code:    terminalpkg.ErrorCodeNotFound,
			Message: terminalpkg.ErrNotFound.Error(),
			Err:     terminalpkg.ErrNotFound,
		}
	}
	if read {
		return nil
	}
	return info.CheckRun(run)
}

func (n *daemonNativeTools) terminalWrite(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalWriteInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if scope.RemoteCaller != nil && input.Credential != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, credential.ErrRemoteUnsupported)
	}
	if (input.Data == nil) == (input.Credential == nil) || (input.Data != nil && *input.Data == "") {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "data or credential")
	}
	handle, err := manager.Handle(ctx, workspaceID, actor.ProfileID, terminalpkg.ID(input.TerminalID))
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if err := checkTerminalAccess(handle.Info(), actor, input.Run, false); err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if input.Credential != nil {
		_, err = handle.AnswerInput(
			ctx,
			actor,
			"",
			terminalpkg.InputAnswer{Credential: new(credential.Ref(input.Credential.Ref))},
		)
	} else {
		err = handle.Write(ctx, actor, []byte(*input.Data))
	}
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(map[string]any{daemonAcceptedValue: true}, "terminal input accepted")
}

func (n *daemonNativeTools) terminalRead(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalReadInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	sinceSeq, err := parseNativeTerminalSequence(req.ToolID, input.SinceSeq)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	handle, err := manager.Handle(ctx, workspaceID, actor.ProfileID, terminalpkg.ID(input.TerminalID))
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if err := checkTerminalAccess(handle.Info(), actor, input.Run, true); err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	result, err := handle.Screen(ctx, terminalpkg.ReadOptions{
		Run: input.Run, View: input.View, MaxBytes: input.MaxBytes, SinceSeq: sinceSeq,
		FromLine: input.From, ToLine: input.To, Grep: input.Grep,
	})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(terminalReadToolResult{
		Run:          result.Run,
		Ended:        result.Ended,
		Content:      result.Content,
		Seq:          strconv.FormatUint(result.Seq, 10),
		Truncated:    result.Truncated,
		Busy:         result.Busy,
		Untrusted:    result.Untrusted,
		InputPending: result.InputPending,
	}, "untrusted terminal output read")
}

type terminalReadToolResult struct {
	Run          int    `json:"run,omitzero"`
	Ended        bool   `json:"ended,omitzero"`
	Content      string `json:"content"`
	Seq          string `json:"seq"`
	Truncated    bool   `json:"truncated"`
	Busy         bool   `json:"busy"`
	Untrusted    bool   `json:"untrusted"`
	InputPending bool   `json:"input_pending,omitzero"`
}

func parseNativeTerminalSequence(id toolspkg.ToolID, value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	sequence, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, id, "terminal since_seq must be a decimal uint64", err,
			toolspkg.ReasonSchemaInvalid,
		)
	}
	return sequence, nil
}

func (n *daemonNativeTools) terminalWait(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalWaitInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	handle, err := manager.Handle(ctx, workspaceID, actor.ProfileID, terminalpkg.ID(input.TerminalID))
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if err := checkTerminalAccess(handle.Info(), actor, input.Run, false); err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	result, err := handle.Wait(ctx, terminalpkg.WaitCondition{
		Until: input.Until, Pattern: input.Pattern, TimeoutMs: input.TimeoutMS, ReturnOnInput: true,
	})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(result, terminalWaitPreview(result))
}

func (n *daemonNativeTools) terminalSignal(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalSignalInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	handle, err := manager.Handle(ctx, workspaceID, actor.ProfileID, terminalpkg.ID(input.TerminalID))
	if err == nil {
		err = checkTerminalAccess(handle.Info(), actor, input.Run, false)
	}
	if err == nil {
		err = handle.Signal(ctx, actor, terminalpkg.Signal(input.Signal))
	}
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(map[string]bool{"delivered": true}, "terminal signal delivered")
}

func terminalWaitPreview(result *terminalpkg.WaitResult) string {
	if result == nil {
		return "terminal wait returned no result"
	}
	if result.InputPending {
		return "terminal waits for operator input"
	}
	switch result.Reason {
	case "exit":
		if result.BackgroundCleanupFailed {
			return "terminal exited with incomplete background cleanup"
		}
		if result.BackgroundProcessesStopped {
			return "terminal exited and stopped background processes"
		}
		return "terminal exited"
	case "match":
		return "terminal output matched"
	case "idle":
		return "terminal became idle"
	case daemonTimeoutKey:
		return "terminal wait timed out"
	case "still_running":
		return "terminal is still running"
	case "stalled":
		return "terminal output stalled"
	default:
		return fmt.Sprintf("terminal wait ended with %s", result.Reason)
	}
}
