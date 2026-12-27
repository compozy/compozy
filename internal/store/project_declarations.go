package store

import "time"

type ProjectApproval struct {
	Kind, Source, Name, Digest string
	ApprovedAt                 time.Time
}
