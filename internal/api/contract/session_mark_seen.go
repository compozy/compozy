package contract

// SessionMarkSeenRequest can silence pending requests without answering them.
type SessionMarkSeenRequest struct {
	AcknowledgeBlockers bool `json:"acknowledge_blockers,omitempty"`
}

// SessionMarkSeenBatchRequest selects exactly one scope in the selected profile.
type SessionMarkSeenBatchRequest struct {
	SessionIDs          []string `json:"session_ids,omitempty"`
	RootSessionID       string   `json:"root_session_id,omitempty"`
	WorkspaceID         string   `json:"workspace_id,omitempty"`
	AllWorkspaces       bool     `json:"all_workspaces,omitempty"`
	AcknowledgeBlockers bool     `json:"acknowledge_blockers,omitempty"`
	DryRun              bool     `json:"dry_run,omitempty"`
}

type SessionMarkSeenFailure struct {
	SessionID string `json:"session_id"`
	Code      string `json:"code"`
	Error     string `json:"error"`
}

// Marked includes acknowledged sessions. Failures lists the first 100 errors.
type SessionMarkSeenBatchResponse struct {
	DryRun       bool                     `json:"dry_run"`
	Matched      int                      `json:"matched"`
	Marked       int                      `json:"marked"`
	Acknowledged int                      `json:"acknowledged"`
	Unchanged    int                      `json:"unchanged"`
	Skipped      int                      `json:"skipped"`
	SkipCounts   map[string]int           `json:"skip_counts"`
	Failures     []SessionMarkSeenFailure `json:"failures"`
}
