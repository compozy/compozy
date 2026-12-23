package contract

import "time"

// FilePreviewPathPrefix starts every preview URL. The next segment is a secret, so traces skip it.
const FilePreviewPathPrefix = "/api/file-previews/"

type FileRootPayload struct {
	Kind        string `json:"kind"`
	WorkspaceID string `json:"workspace_id"`
	WorktreeID  string `json:"worktree_id,omitempty"`
	Name        string `json:"name"`
	Branch      string `json:"branch,omitempty"`
}
type FileEntryPayload struct {
	Name            string `json:"name"`
	Path            string `json:"path"`
	Kind            string `json:"kind"`
	Size            int64  `json:"size,omitzero"`
	Symlink         bool   `json:"symlink,omitzero"`
	Ignored         bool   `json:"ignored,omitzero"`
	Sensitive       bool   `json:"sensitive,omitzero"`
	GitStatus       string `json:"git_status,omitempty"`
	ContainsChanges bool   `json:"contains_changes,omitzero"`
}
type FileEntriesResponse struct {
	Root              FileRootPayload    `json:"root"`
	Path              string             `json:"path"`
	Entries           []FileEntryPayload `json:"entries"`
	Truncated         bool               `json:"truncated"`
	StatusUnavailable bool               `json:"status_unavailable,omitzero"`
}

// FileContentResponse carries one file's content. Revision is opaque. It differs from the last one
// when the returned text or image changed, or when a file that is returned without its bytes changed
// on disk. A sensitive file that is not revealed has none.
type FileContentResponse struct {
	Root        FileRootPayload `json:"root"`
	Path        string          `json:"path"`
	Kind        string          `json:"kind"`
	Size        int64           `json:"size"`
	Language    string          `json:"language,omitempty"`
	Text        *string         `json:"text,omitempty"`
	ImageMIME   string          `json:"image_mime,omitempty"`
	ImageBase64 string          `json:"image_base64,omitempty"`
	Sensitive   bool            `json:"sensitive,omitzero"`
	Truncated   bool            `json:"truncated"`
	Revision    string          `json:"revision,omitempty"`
}

// FilePreviewRequest names the HTML file to preview, relative to the project root.
type FilePreviewRequest struct {
	Path string `json:"path"`
}

// FilePreviewPayload carries a root-relative URL that a browser opens without other credentials.
// Revision is opaque. It differs from the last one when a file that the page uses changed on disk.
type FilePreviewPayload struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Revision  string    `json:"revision"`
}
type FilePreviewResponse struct {
	Preview FilePreviewPayload `json:"preview"`
}
