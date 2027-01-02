package daemon

import (
	jsonv2 "encoding/json/v2"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// An explicit null must never downgrade a credential command to a plain command.
type terminalBindings []credential.FieldBinding

func (fields *terminalBindings) UnmarshalJSON(data []byte) error {
	var refs []contract.CredentialBinding
	if err := jsonv2.Unmarshal(data, &refs, jsonv2.RejectUnknownMembers(true)); err != nil || len(refs) == 0 {
		return credential.ErrBindingInvalid
	}
	for _, ref := range refs {
		*fields = append(
			*fields,
			credential.FieldBinding{Ref: credential.Ref(ref.Ref), Env: ref.Env, Stdin: ref.Stdin, Prompt: ref.Prompt},
		)
	}
	return nil
}

type terminalExecInput struct {
	Restartable bool                    `json:"restartable,omitzero"`
	Ready       *terminalpkg.ReadyCheck `json:"ready,omitzero"`
	Workspace   string                  `json:"workspace,omitempty"`
	Credentials terminalBindings        `json:"credentials,omitempty"`
	Worktree    string                  `json:"worktree,omitempty"`
	Command     string                  `json:"command"`
	Args        []string                `json:"args,omitempty"`
	Cwd         string                  `json:"cwd,omitempty"`
	Env         map[string]string       `json:"env,omitempty"`
	YieldMS     int                     `json:"yield_ms,omitzero"`
	Visible     bool                    `json:"visible,omitzero"`
	Output      terminalpkg.OutputShape `json:"output,omitzero"`
}

type terminalOpenInput struct {
	Workspace string `json:"workspace,omitempty"`
	Worktree  string `json:"worktree,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	Shell     string `json:"shell,omitempty"`
	Cols      uint16 `json:"cols,omitzero"`
	Rows      uint16 `json:"rows,omitzero"`
	Title     string `json:"title"`
}

type terminalIDInput struct {
	Run        int    `json:"run,omitzero"`
	TerminalID string `json:"terminal_id"`
}

type terminalWriteInput struct {
	Run        int                     `json:"run,omitzero"`
	TerminalID string                  `json:"terminal_id"`
	Credential *contract.CredentialRef `json:"credential,omitzero"`
	Data       *string                 `json:"data,omitempty"`
}

type terminalReadInput struct {
	Run        int    `json:"run,omitzero"`
	TerminalID string `json:"terminal_id"`
	View       string `json:"view"`
	MaxBytes   int    `json:"max_bytes,omitzero"`
	SinceSeq   string `json:"since_seq,omitempty"`
	From       int    `json:"from,omitzero"`
	To         int    `json:"to,omitzero"`
	Grep       string `json:"grep,omitempty"`
}

type terminalWaitInput struct {
	Run        int    `json:"run,omitzero"`
	TerminalID string `json:"terminal_id"`
	Until      string `json:"until"`
	Pattern    string `json:"pattern,omitempty"`
	TimeoutMS  int    `json:"timeout_ms,omitzero"`
}

type terminalSignalInput struct {
	Run        int    `json:"run,omitzero"`
	TerminalID string `json:"terminal_id"`
	Signal     string `json:"signal"`
}

type terminalInputRequestInput struct {
	TerminalID    string `json:"terminal_id"`
	Reason        string `json:"reason"`
	PromptExcerpt string `json:"prompt_excerpt"`
	Redact        bool   `json:"redact,omitzero"`
}

type terminalToolInfo = contract.TerminalInfoPayload
