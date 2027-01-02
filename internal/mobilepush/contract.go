package mobilepush

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

// ErrRouteOff reports that phones cannot reach this computer now, so it has no recipient to resolve.
var ErrRouteOff = errors.New("mobilepush: phone route is off")

// ErrAccessUnconfirmed reports that the computer cannot confirm phone access now, so it admits no phone.
var ErrAccessUnconfirmed = errors.New("mobilepush: phone access is not confirmed")

// Recipient is a phone the computer would admit now. PushKey is nil without a valid attestation.
type Recipient struct {
	DeviceID remoteproto.DeviceID
	PushKey  *remoteproto.PushKey
}

// Eligibility is the same decision remotehost makes for a mobile session request.
type Eligibility interface {
	// Identity returns the linked computer ID and its display name. The ID is empty while unlinked.
	Identity() (remoteproto.ComputerID, string)
	Recipients(ctx context.Context, now time.Time) ([]Recipient, error)
	// Phones names every phone of the account, including phones that are not eligible now.
	Phones(ctx context.Context) (map[remoteproto.DeviceID]string, error)
}

type Relay interface {
	Send(ctx context.Context, request remoteproto.PushRelayRequest) (remoteproto.PushRelayResult, error)
	Outcome(ctx context.Context, eventID string) (remoteproto.PushOutcome, error)
}

// Observation reports one relay result to hooks. It never carries notification text.
type Observation struct {
	EventID     string
	Kind        Kind
	ProfileID   string
	SessionID   string
	DeviceCount int
	State       string
	Reason      string
}

// Observation states.
const (
	ObservationSent   = "sent"
	ObservationFailed = "failed"
)

type Observer func(ctx context.Context, observation Observation)

type Options struct {
	Source      Source
	Reminders   ReminderStore
	Notices     NoticeStore
	Timezone    func() string
	Credentials *CredentialSource
	Eligibility Eligibility
	Relay       Relay
	Config      config.RemotePushConfig
	// Watched reports whether a client shows the session on a screen now. Nil means that no session is watched.
	Watched func(sessionID string) bool
	Observe Observer
	Now     func() time.Time
	Logger  *slog.Logger
}
