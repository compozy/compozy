package contract

type ReleaseCheckoutRequest struct {
	PreviewDigest string `json:"preview_digest"`
}

type ReleaseCheckoutDifference struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

type ReleaseCheckoutIgnoredEntry struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type ReleaseCheckoutIgnored struct {
	Entries            []ReleaseCheckoutIgnoredEntry `json:"entries"`
	Count              int                           `json:"count"`
	Bytes              int64                         `json:"bytes"`
	BytesPartial       bool                          `json:"bytes_partial,omitzero"`
	RegenerablePresent []string                      `json:"regenerable_present"`
}

type ReleaseCheckoutPreview struct {
	WorktreeID     string                      `json:"worktree_id"`
	Path           string                      `json:"path"`
	Bytes          int64                       `json:"bytes"`
	BytesPartial   bool                        `json:"bytes_partial,omitzero"`
	DifferingFiles []ReleaseCheckoutDifference `json:"differing_files"`
	DifferingCount int                         `json:"differing_count"`
	Ignored        ReleaseCheckoutIgnored      `json:"ignored"`
	PreviewDigest  string                      `json:"preview_digest"`
}

type ReleaseCheckoutResponse struct {
	Removed        bool     `json:"removed"`
	Path           string   `json:"path"`
	DifferingFiles []string `json:"differing_files"`
}
