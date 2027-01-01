package contract

// Agent memory surfaces are experimental for one release.
type AgentMemoryBudget struct {
	Lines    int `json:"lines"`
	MaxLines int `json:"max_lines"`
	Bytes    int `json:"bytes"`
	MaxBytes int `json:"max_bytes"`
}

type AgentMemorySource struct {
	SessionID string `json:"session_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
	ImportID  string `json:"import_id,omitempty"`
}

type AgentMemoryEntry struct {
	Sources     []AgentMemorySource `json:"sources,omitempty"`
	EntryDigest string              `json:"entry_digest"`
	Text        string              `json:"text"`
	Learned     bool                `json:"learned"`
	SessionID   string              `json:"session_id,omitempty"`
	TurnID      string              `json:"turn_id,omitempty"`
}

type AgentMemoryEditRequest struct {
	Text string `json:"text"`
}

type AgentMemoryDocument struct {
	SearchReady *bool              `json:"search_ready,omitempty"`
	Entries     []AgentMemoryEntry `json:"entries,omitzero"`
	Content     string             `json:"content"`
	Digest      string             `json:"digest"`
	Budget      AgentMemoryBudget  `json:"budget"`
}

type AgentMemoryWriteRequest struct {
	Content        string `json:"content"`
	ExpectedDigest string `json:"expected_digest"`
}

type AgentMemoryAddRequest struct {
	Text  string `json:"text"`
	Until string `json:"until,omitempty"`
	// Kind is "note" (default) or "rule". A rule is an operator instruction that binds
	// the agent every turn; it takes no expiry.
	Kind string `json:"kind,omitempty" enum:"note,rule"`
}

type AgentMemoryReplaceRequest struct {
	Match string `json:"match"`
	Text  string `json:"text"`
}

type AgentMemoryRemoveRequest struct {
	Match string `json:"match"`
}
type AgentMemoryRemoveResponse struct {
	Digest  string `json:"digest"`
	Removed int    `json:"removed"`
}
type AgentMemorySearchRequest struct {
	Query           string `json:"query"`
	IncludeSessions bool   `json:"include_sessions,omitempty"`
}
type AgentMemorySearchResult struct {
	Source    string  `json:"source"`
	Text      string  `json:"text"`
	File      string  `json:"file,omitempty"`
	Line      int     `json:"line,omitempty"`
	Score     float64 `json:"score,omitempty"`
	SessionID string  `json:"session_id,omitempty"`
}
type AgentMemorySearchResponse struct {
	Results []AgentMemorySearchResult `json:"results"`
}
type AgentMemoryValidateRequest struct {
	Content string `json:"content"`
}
type AgentMemoryValidateResponse struct {
	Valid       bool     `json:"valid"`
	Diagnostics []string `json:"diagnostics"`
}
type AgentMemoryRevision struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}
type AgentMemoryHistoryResponse struct {
	Revisions []AgentMemoryRevision `json:"revisions"`
}
type AgentMemoryRollbackRequest struct {
	Revision string `json:"revision"`
}

type AgentMemoryChangesResponse struct {
	Changes []AgentMemoryChange `json:"changes"`
}

type AgentMemoryChange struct {
	ID            string   `json:"id"`
	CreatedAt     int64    `json:"created_at"`
	Author        string   `json:"author"                enum:"operator,agent,daemon"`
	Kind          string   `json:"kind"                  enum:"add,edit,remove,archive,merge,rollback,undo"`
	Before        []string `json:"before"`
	After         []string `json:"after"`
	ArchiveBefore []string `json:"archive_before"`
	ArchiveAfter  []string `json:"archive_after"`
	CanUndo       bool     `json:"can_undo"`
	Undone        bool     `json:"undone"`
	UndoReason    string   `json:"undo_reason,omitempty" enum:"memory_changed_again,memory_already_back,agent_memory_budget_exceeded"`
}
