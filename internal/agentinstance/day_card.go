package agentinstance

import "time"

const (
	DefaultDayCardLimit = 14
	MaxDayCardLimit     = 90
)

type DayCard struct {
	InstanceID     string           `json:"instance_id"`
	Day            string           `json:"day"`
	TimeZone       string           `json:"time_zone"`
	AnchorReportID string           `json:"anchor_report_id"`
	Revision       int64            `json:"revision"`
	Sections       []DayCardSection `json:"sections"`
	CheckedAt      time.Time        `json:"checked_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type DayCardRef struct {
	Day            string `json:"day"`
	AnchorReportID string `json:"anchor_report_id"`
	Revision       int64  `json:"revision"`
}

type DayCardSection struct {
	JobID      string        `json:"job_id"`
	Title      string        `json:"title"`
	Body       string        `json:"body"`
	Quiet      bool          `json:"quiet"`
	Incomplete bool          `json:"incomplete"`
	Items      []DayCardItem `json:"items"`
}

type DayCardItem struct {
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	ResourceRef string    `json:"resource_ref,omitempty"`
	NewRevision int64     `json:"new_revision,omitzero"`
	NewAt       time.Time `json:"new_at,omitzero"`
}
