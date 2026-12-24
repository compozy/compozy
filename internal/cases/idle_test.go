package cases

import (
	"slices"
	"testing"
	"time"
)

const (
	idleOpened = "2026-01-01T01:00:00Z"
	idleAt0115 = "2026-01-01T01:15:00Z"
	idleAt0200 = "2026-01-01T02:00:00Z"
	idleAt0300 = "2026-01-01T03:00:00Z"
)

func idleAttempt(id, status, from, to string) AttemptRecord {
	return AttemptRecord{ID: id, Status: status, StartedAt: from, EndedAt: to}
}

func TestIdleStretches(t *testing.T) {
	t.Parallel()
	done := func(id, from, to string) AttemptRecord { return idleAttempt(id, statusCompleted, from, to) }
	readAt := time.Date(2026, 1, 1, 3, 10, 0, 0, time.UTC)
	for _, test := range []struct {
		name     string
		attempts []AttemptRecord
		gaps     []Gap
		want     []IdleStretch
	}{
		{
			name: "Should not fold a stretch of exactly 15 minutes",
			attempts: []AttemptRecord{
				done("a", idleOpened, idleOpened), done("b", idleAt0115, idleAt0300),
			},
		},
		{
			name: "Should fold a stretch of 15 minutes and one second",
			attempts: []AttemptRecord{
				done("a", idleOpened, idleOpened), done("b", "2026-01-01T01:15:01Z", idleAt0300),
			},
			want: []IdleStretch{{From: idleOpened, To: "2026-01-01T01:15:01Z", Complete: true}},
		},
		{
			name: "Should cover the stretch with any overlapping attempt",
			attempts: []AttemptRecord{
				done("long", idleOpened, idleAt0300),
				done("short", idleOpened, "2026-01-01T01:05:00Z"),
				done("late", idleAt0200, idleAt0300),
			},
		},
		{
			name:     "Should keep a live attempt open",
			attempts: []AttemptRecord{idleAttempt("a", statusRunning, idleOpened, "")},
		},
		{
			name:     "Should keep an attempt that waits open",
			attempts: []AttemptRecord{idleAttempt("a", statusWaiting, idleOpened, "")},
		},
		{
			name: "Should not call a stretch complete after an end that is not recorded",
			attempts: []AttemptRecord{
				idleAttempt("a", statusUnknown, idleOpened, ""), done("b", idleAt0200, idleAt0300),
			},
			want: []IdleStretch{{From: idleOpened, To: idleAt0200}},
		},
		{
			name:     "Should not call a stretch complete when a session was deleted",
			attempts: []AttemptRecord{done("a", idleOpened, idleOpened), done("b", idleAt0200, idleAt0300)},
			gaps:     []Gap{{Kind: "session_deleted"}},
			want:     []IdleStretch{{From: idleOpened, To: idleAt0200}},
		},
		{
			name:     "Should leave the end absent while the stretch goes on",
			attempts: []AttemptRecord{done("a", idleOpened, idleAt0200)},
			want:     []IdleStretch{{From: idleAt0200, Complete: true}},
		},
		{
			name: "Should fold from the opening to the read without attempts",
			want: []IdleStretch{{From: idleOpened, Complete: true}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := idleStretches(idleOpened, readAt, test.attempts, test.gaps)
			if !slices.Equal(got, test.want) {
				t.Fatalf("idleStretches() = %#v, want %#v", got, test.want)
			}
		})
	}
}
