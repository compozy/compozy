package credential

import (
	"context"
	"time"
)

// Connection exposes only the metadata of a saved source.
type Connection struct {
	Revision string
	SourceInfo
	ConnectedAt, CheckedAt, LastReadAt time.Time
	LastErrorCode                      string
}

type Connections interface {
	Status(context.Context, string) (Connection, error)
	Connect(context.Context, string, Secret, bool) (Connection, []Change, error)
	Disconnect(context.Context, string) ([]Change, error)
	Check(context.Context, string) (Connection, error)
	Items(context.Context, string) ([]Item, error)
	Fields(context.Context, string, Ref) ([]Field, error)
}

func NewSourceID() string    { return newID("csr_") }
func NewAuthorityID() string { return newID("cau_") }

func (e *Engine) HasHostedRoute() bool { return e.opts.HostedName() != "" }

func (id FieldID) Ref() Ref {
	ref := "op://" + id.VaultID + "/" + id.ItemID + "/"
	if id.SectionID != "" {
		ref += id.SectionID + "/"
	}
	return Ref(ref + id.FieldID)
}
