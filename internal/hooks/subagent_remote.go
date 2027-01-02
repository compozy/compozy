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
