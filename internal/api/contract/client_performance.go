package contract

const (
	MaxClientTimings      = 8
	MaxDesktopProcesses   = 64
	MaxClientDurationMS   = 600_000
	MaxDesktopCPUPercent  = 100_000
	MaxDesktopMemoryBytes = 1 << 50
)

// ClientPerformanceRequest carries one batch from either the renderer or the desktop shell.
type ClientPerformanceRequest struct {
	Timings   []ClientTimingSample   `json:"timings,omitempty"`
	Processes []DesktopProcessSample `json:"processes,omitempty"`
}

type ClientTimingSample struct {
	Kind       string `json:"kind"`
	Route      string `json:"route"`
	Source     string `json:"source"`
	DurationMS int    `json:"duration_ms"`
	ScriptMS   *int   `json:"script_ms"`
	LayoutMS   *int   `json:"layout_ms"`
}

type DesktopProcessSample struct {
	ProcessType string   `json:"process_type"`
	CPUPercent  *float64 `json:"cpu_percent"`
	MemoryBytes *int64   `json:"memory_bytes"`
}
