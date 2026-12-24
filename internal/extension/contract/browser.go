package contract

import "github.com/compozy/compozy/internal/browser"

type BrowserOpenParams struct {
	WorkspaceID    string            `json:"workspace_id"`
	URL            string            `json:"url,omitempty"`
	BrowserProfile string            `json:"browser_profile,omitempty"`
	Ephemeral      bool              `json:"ephemeral,omitempty"`
	Runtime        string            `json:"runtime,omitempty"`
	Viewport       *browser.Viewport `json:"viewport,omitempty"`
	Reveal         bool              `json:"reveal,omitempty"`
	ReuseExisting  bool              `json:"reuse_existing,omitempty"`
}

type BrowserListParams struct {
	Mine             bool    `json:"mine,omitempty"`
	SessionID        *string `json:"session_id,omitempty"`
	CreatorSessionID string  `json:"creator_session_id,omitempty"`
	Group            string  `json:"group,omitempty"`
	State            string  `json:"state,omitempty"`
	Closed           bool    `json:"closed,omitempty"`
	WorkspaceID      string  `json:"workspace_id"`
	Cursor           string  `json:"cursor,omitempty"`
	Limit            int     `json:"limit,omitempty"`
}

type BrowserGetParams struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
}

type BrowserReopenParams struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
}
type BrowserCloseParams struct {
	Mine        bool   `json:"mine,omitempty"`
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id,omitempty"`
}

type BrowserNavigateParams struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
	URL         string `json:"url,omitempty"`
	Direction   string `json:"direction,omitempty"`
	Reload      bool   `json:"reload,omitempty"`
	Readiness   string `json:"readiness,omitempty"`
	TimeoutMS   int    `json:"timeout_ms,omitempty"`
}

type BrowserSnapshotParams struct {
	WorkspaceID  string `json:"workspace_id"`
	TabID        string `json:"tab_id"`
	IncludeImage bool   `json:"include_image,omitempty"`
	MaxBytes     int    `json:"max_bytes,omitempty"`
}

type BrowserSaveScreenshotParams struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
}

// DialogResponse excludes operator credentials from the Host API.
type DialogResponse struct {
	DialogID    string `json:"dialog_id,omitempty"`
	DocumentGen uint64 `json:"document_gen,omitempty"`
	Accept      bool   `json:"accept"`
	PromptText  string `json:"prompt_text,omitempty"`
}

type BrowserActParams struct {
	WorkspaceID string            `json:"workspace_id"`
	TabID       string            `json:"tab_id"`
	Action      string            `json:"action"`
	Ref         string            `json:"ref,omitempty"`
	Selector    string            `json:"selector,omitempty"`
	X           *float64          `json:"x,omitempty"`
	Y           *float64          `json:"y,omitempty"`
	Text        *string           `json:"text,omitempty"`
	Values      []string          `json:"values,omitempty"`
	SourceRef   string            `json:"source_ref,omitempty"`
	TargetRef   string            `json:"target_ref,omitempty"`
	Key         string            `json:"key,omitempty"`
	Modifiers   []string          `json:"modifiers,omitempty"`
	DeltaX      *float64          `json:"delta_x,omitempty"`
	DeltaY      *float64          `json:"delta_y,omitempty"`
	Viewport    *browser.Viewport `json:"viewport,omitempty"`
	Zoom        *float64          `json:"zoom,omitempty"`
	ColorScheme string            `json:"color_scheme,omitempty"`
	Dialog      *DialogResponse   `json:"dialog,omitempty"`
	TimeoutMS   int               `json:"timeout_ms,omitempty"`
}

type BrowserWaitParams struct {
	ControlAvailable bool    `json:"control_available,omitempty"`
	WorkspaceID      string  `json:"workspace_id"`
	TabID            string  `json:"tab_id"`
	Selector         string  `json:"selector,omitempty"`
	Ref              string  `json:"ref,omitempty"`
	Text             *string `json:"text,omitempty"`
	URLIncludes      string  `json:"url_includes,omitempty"`
	NetworkIdle      bool    `json:"network_idle,omitempty"`
	TimeoutMS        int     `json:"timeout_ms,omitempty"`
}

type BrowserLogsParams struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
	Kind        string `json:"kind,omitempty"`
	Level       string `json:"level,omitempty"`
	FailedOnly  bool   `json:"failed_only,omitempty"`
	AfterSeq    uint64 `json:"after_seq,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}
type BrowserProfilesListParams struct {
	// Deprecated: omit workspace_id. Remove in v0.8.15.
	WorkspaceID string `json:"workspace_id,omitempty"`
}
type BrowserRequestLoginParams struct {
	WorkspaceID        string `json:"workspace_id"`
	TabID              string `json:"tab_id"`
	Reason             string `json:"reason"`
	ExpectedURLPattern string `json:"expected_url_pattern,omitempty"`
	TimeoutSeconds     int    `json:"timeout_seconds,omitempty"`
}
type BrowserJournalListParams struct {
	ActorKind   browser.ActorKind     `json:"actor_kind,omitempty"`
	Outcome     browser.ActionOutcome `json:"outcome,omitempty"`
	Q           string                `json:"q,omitempty"`
	WorkspaceID string                `json:"workspace_id"`
	TabID       string                `json:"tab_id,omitempty"`
	SessionID   string                `json:"session_id,omitempty"`
	Kind        string                `json:"kind,omitempty"`
	Since       string                `json:"since,omitempty"`
	Until       string                `json:"until,omitempty"`
	Cursor      string                `json:"cursor,omitempty"`
	Limit       int                   `json:"limit,omitempty"`
}
type BrowserJournalExportParams struct {
	ActorKind   browser.ActorKind     `json:"actor_kind,omitempty"`
	Outcome     browser.ActionOutcome `json:"outcome,omitempty"`
	Q           string                `json:"q,omitempty"`
	WorkspaceID string                `json:"workspace_id"`
	TabID       string                `json:"tab_id,omitempty"`
	SessionID   string                `json:"session_id,omitempty"`
	Kind        string                `json:"kind,omitempty"`
	Since       string                `json:"since,omitempty"`
	Until       string                `json:"until,omitempty"`
	Cursor      string                `json:"cursor,omitempty"`
	Limit       int                   `json:"limit,omitempty"`
	Format      string                `json:"format"`
}
