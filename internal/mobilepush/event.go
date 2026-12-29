// Package mobilepush turns committed session transitions into encrypted phone notifications.
// Retries use the stored event ID so that the cloud can reject duplicates.
package mobilepush

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

type Kind string

const (
	KindNeedsYou Kind = remoteproto.PushKindNeedsYou
	KindFinished Kind = remoteproto.PushKindFinished
	KindReminder Kind = remoteproto.PushKindReminder
	KindResolved Kind = remoteproto.PushKindResolved
	KindTest     Kind = remoteproto.PushKindTest
)

const (
	// ReplayWindow equals the cloud payload lifetime, so a restart replays what the cloud can still deliver.
	ReplayWindow = 10 * time.Minute
	// SilentWindow suppresses the sound of a second alert in the same group.
	SilentWindow = 30 * time.Second
	// BodyMaxBytes bounds the decrypted body.
	BodyMaxBytes   = 1000
	groupKeyLength = 16
)

// Event is one push transition. Title and Body hold the full preview; the emitter narrows them per preview mode.
type Event struct {
	ReminderMembers []store.ReminderMember
	credential      bool
	durable         bool
	retryUntil      time.Time
	withdrawal      bool
	Attempt         int
	EventID         string
	ExpiresAt       time.Time
	Kind            Kind
	ComputerID      remoteproto.ComputerID
	ProfileID       string
	SessionID       string
	WorkspaceID     string
	RequestID       string
	TurnID          string
	Seq             int64
	GroupKey        string
	Silent          bool
	Title           string
	Body            string
}

// alert reports an event that shows a visible notification.
func (e Event) alert() bool {
	return e.Kind == KindNeedsYou || e.Kind == KindFinished || e.Kind == KindReminder
}

func (e Event) credentialReminder() bool { return e.credential && e.Attempt == 1 }

// sourceID names the durable transition: the request, the reminder, or the settled turn.
func (e Event) sourceID() string {
	if e.Kind == KindReminder {
		return e.SessionID + "#" + strconv.FormatInt(e.Seq, 10)
	}
	if e.credentialReminder() {
		return e.RequestID + "#1"
	}
	if e.RequestID != "" {
		return e.RequestID
	}
	return e.TurnID
}

// stamp adds the identity that depends on the linked computer.
func (e Event) stamp(computer remoteproto.ComputerID) Event {
	e.ComputerID = computer
	if e.ExpiresAt.IsZero() && e.Kind != KindTest {
		e.ExpiresAt = time.UnixMilli(e.Seq).Add(remoteproto.PushDeliveryLifetime).UTC()
	}
	if e.EventID == "" {
		e.EventID = EventID(computer, e.Kind, e.sourceID())
	}
	if e.GroupKey == "" {
		e.GroupKey = GroupKey(computer, e.SessionID)
	}
	return e
}

// deadline is the last moment the event is worth sending.
func (e Event) deadline() time.Time {
	deadline := time.UnixMilli(e.Seq).Add(ReplayWindow)
	if !e.retryUntil.IsZero() && e.retryUntil.Before(deadline) {
		return e.retryUntil
	}
	return deadline
}

// EventID hashes the computer, kind, and source identity (Business Rule 26).
func EventID(computer remoteproto.ComputerID, kind Kind, sourceID string) string {
	sum := sha256.Sum256([]byte(string(computer) + "\x00" + string(kind) + "\x00" + sourceID))
	return hex.EncodeToString(sum[:])
}

func GroupKey(computer remoteproto.ComputerID, sessionID string) string {
	sum := sha256.Sum256([]byte(string(computer) + ":" + sessionID))
	return hex.EncodeToString(sum[:])[:groupKeyLength]
}

// FinishedTurnID names one settled turn. The settled revision is durable and moves once per turn.
func FinishedTurnID(sessionID string, settledRevision int64) string {
	return sessionID + "#" + strconv.FormatInt(settledRevision, 10)
}

// truncate cuts text at a rune boundary so it fits in limit bytes.
func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
