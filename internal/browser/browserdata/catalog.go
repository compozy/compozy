// Package browserdata defines the records shared by the browser and its durable catalog.
package browserdata

import "errors"

var ErrBrowserProfileConflict = errors.New("browser profile changed")

type BrowserProfile struct {
	UpdatedAt, ClearedAt, RuntimeSwitchedAt int64
	RequestedRuntime                        string
	ProfileID, ID, Name, PartitionHash      string
	ProfileGen                              int64
	CookieSyncBlob                          []byte
}

type BrowserVisit struct {
	URL, Title string
	VisitedAt  int64
}

type HeadlessPurge struct{ ProfileID, ID string }

type DesktopPartitionPurge struct {
	ID, Partition, ProfileID, WorkspaceID string
	Generation                            uint64
}
