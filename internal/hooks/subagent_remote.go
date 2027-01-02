package hooks

import "time"

type SubagentCodeReturnPayload struct {
	State             string     `json:"state"`
	Ref               string     `json:"ref,omitempty"`
	BaseSHA           string     `json:"base_sha,omitempty"`
	HeadSHA           string     `json:"head_sha,omitempty"`
	Commits           int        `json:"commits"`
	ChangedFiles      []string   `json:"changed_files,omitempty"`
	ChangedFilesTotal int        `json:"changed_files_total"`
	UncommittedFiles  int        `json:"uncommitted_files"`
	Merge             string     `json:"merge"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
}

type SubagentPlacementPayload struct {
	Reason  string `json:"reason"`
	Cause   string `json:"cause,omitempty"`
	Message string `json:"message"`
}

type SubagentAbsentPayload struct {
	Skills          []string `json:"skills"`
	SkillsTotal     int      `json:"skills_total"`
	MCPServers      []string `json:"mcp_servers"`
	MCPServersTotal int      `json:"mcp_servers_total"`
}

type SubagentFailurePayload struct {
	Code string `json:"code"`
	Name string `json:"name,omitempty"`
}

type SubagentComputerPayload struct {
	Failure       *SubagentFailurePayload `json:"failure,omitempty"`
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	SessionID     string                  `json:"session_id,omitempty"`
	WorkspaceID   string                  `json:"workspace_id,omitempty"`
	Connection    string                  `json:"connection"`
	Start         string                  `json:"start"`
	Cancel        string                  `json:"cancel"`
	WaitingFor    *string                 `json:"waiting_for"             typescript:"nullable"`
	AccountLabel  string                  `json:"account_label,omitempty"`
	LastContactAt string                  `json:"last_contact_at"`
	Absent        *SubagentAbsentPayload  `json:"absent,omitempty"`
}
