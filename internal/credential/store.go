package credential

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type Session struct {
	Caller
	Name, Workspace, Profile, Agent, ParentSessionID string
	Ended, Active                                    bool
	Pending                                          int64
}

type Filter struct {
	Stamp                            int64
	Session, Profile, Status, Cursor string
	Limit                            int
	Since                            time.Time
	Children                         bool
}

type Decision struct{ Status, Reason, Actor, JTI string }
type Change struct {
	Request *Request
	Use     *UseRecord
}

// Transaction methods use a single timestamp and the same global writer.
type Transaction interface {
	Session(string) (Session, error)
	SourceID(string) (string, error)
	Admission() (Admission, error)
	Keys() ([]Approver, error)
	Key(string) (Approver, error)
	Register(Approver) error
	Activate(Approver, string, string) error
	RemoveKey(string) error
	Touch(string) error
	Request(string) (Request, error)
	Repeat(string, string) (Request, error)
	Open(string, string, int64) ([]Request, error)
	Insert(Request) error
	Settle(string, Decision) (Request, error)
	Active(string, string) ([]Grant, error)
	Grant(string) (Grant, error)
	CreateGrant(Grant) error
	EndGrant(string, string, string) error
	Claim(Grant, UseRecord) error
	Start(string) error
	Finish(string, string, Receipt) error
	Recover() error
	Maintain() error
	NextExpiry() (time.Time, error)
	Requests(Filter, bool) ([]Request, error)
	Grants(Filter) ([]Grant, error)
	Uses(Filter) ([]UseRecord, error)
}

type Store interface {
	CredentialTransaction(context.Context, func() time.Time, func(Transaction, time.Time) error) error
}

type Options struct {
	Store        Store
	Clock        func() time.Time
	Acquire      AcquireSource
	ComputerName func() string
	HostedName   func() string
	Authorized   func(context.Context, remoteproto.DeviceID) bool
	Prompt       func(context.Context, Caller, string) (Prompt, error)
	Limits       func() (requestTTL, maxGrant time.Duration)
	AfterCommit  func(context.Context, Change)
}
