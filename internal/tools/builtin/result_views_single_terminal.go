package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

var singleResultTerminal = map[toolspkg.ToolID]SingleResultReason{
	toolspkg.ToolIDCredentialList:       SingleResultContent,
	toolspkg.ToolIDCredentialRequest:    SingleResultMinimal,
	toolspkg.ToolIDCredentialStatus:     SingleResultContent,
	toolspkg.ToolIDCredentialCancel:     SingleResultMinimal,
	toolspkg.ToolIDTerminalClose:        SingleResultMinimal,
	toolspkg.ToolIDTerminalRunAgain:     SingleResultContent,
	toolspkg.ToolIDTerminalExec:         SingleResultContent,
	toolspkg.ToolIDTerminalOpen:         SingleResultMinimal,
	toolspkg.ToolIDTerminalRead:         SingleResultContent,
	toolspkg.ToolIDTerminalRequestInput: SingleResultMinimal,
	toolspkg.ToolIDTerminalSignal:       SingleResultMinimal,
	toolspkg.ToolIDTerminalWait:         SingleResultContent,
	toolspkg.ToolIDTerminalWrite:        SingleResultMinimal,
}
