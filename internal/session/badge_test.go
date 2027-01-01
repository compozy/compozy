package session

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
)

func TestCanonicalBadgeAttentionPrecedence(t *testing.T) {
	t.Parallel()

	t.Run("Should show credential approval while a session works (IT-012)", func(t *testing.T) {
		t.Parallel()
		info := &Info{State: StateActive, PendingCredentialCount: 1}
		if got := BadgeForInfo(info); got != BadgeWaitingForAuth {
			t.Errorf("badge = %s", got)
		}
	})
	failure := &store.SessionFailure{Kind: store.FailurePrompt}
	tests := []struct {
		name  string
		input BadgeInputs
		want  Badge
	}{
		{
			name: "Should request attention for unverified stopping despite stale stopped health",
			input: BadgeInputs{
				State:                  StateStopping,
				StopVerificationFailed: true,
				HealthState:            heartbeat.SessionHealthStateStopped,
			},
			want: BadgeNeedsAttention,
		},
		{
			name:  "Should preserve stopping when the health projection is stale",
			input: BadgeInputs{State: StateStopping, HealthState: heartbeat.SessionHealthStateStopped},
			want:  BadgeRunning,
		},
		{
			name:  "Should surface a pending clarification",
			input: BadgeInputs{State: StateActive, PendingClarify: true},
			want:  BadgeWaitingForInput,
		},
		{
			name:  "Should prefer authorization over clarification",
			input: BadgeInputs{State: StateActive, PendingAuth: true, PendingClarify: true},
			want:  BadgeWaitingForAuth,
		},
		{
			name:  "Should mark unseen settled work done",
			input: BadgeInputs{State: StateActive, Unseen: true},
			want:  BadgeDone,
		},
		{
			name:  "Should prefer a live prompt over unseen settled work",
			input: BadgeInputs{State: StateActive, ActivePrompt: true, Unseen: true},
			want:  BadgeRunning,
		},
		{
			name:  "Should prefer stopped lifecycle over unseen work",
			input: BadgeInputs{State: StateStopped, Unseen: true},
			want:  BadgeStopped,
		},
		{
			name:  "Should prefer terminal failure over stopped",
			input: BadgeInputs{State: StateStopped, Failure: failure, PendingAuth: true},
			want:  BadgeFailed,
		},
		{
			name:  "Should preserve pending authorization across a clean stop",
			input: BadgeInputs{State: StateStopped, PendingAuth: true},
			want:  BadgeWaitingForAuth,
		},
		{
			name:  "Should preserve pending clarification across a clean stop",
			input: BadgeInputs{State: StateStopped, PendingClarify: true},
			want:  BadgeWaitingForInput,
		},
		{
			name:  "Should prefer clarification over hung",
			input: BadgeInputs{State: StateActive, PendingClarify: true, Stalled: true},
			want:  BadgeWaitingForInput,
		},
		{
			name:  "Should prefer hung over unhealthy",
			input: BadgeInputs{State: StateActive, Stalled: true, Health: heartbeat.SessionHealthDegraded},
			want:  BadgeHung,
		},
		{
			name: "Should prefer unhealthy over running",
			input: BadgeInputs{
				State: StateActive, Health: heartbeat.SessionHealthDegraded, ActivePrompt: true,
			},
			want: BadgeUnhealthy,
		},
		{
			name:  "Should request attention for a turn that ended early instead of completing it",
			input: BadgeInputs{State: StateActive, EndedEarly: true, Unseen: true},
			want:  BadgeNeedsAttention,
		},
		{
			name:  "Should keep an early stop after the operator has seen the turn",
			input: BadgeInputs{State: StateActive, EndedEarly: true},
			want:  BadgeNeedsAttention,
		},
		{
			name:  "Should prefer a live prompt over an early stop",
			input: BadgeInputs{State: StateActive, EndedEarly: true, ActivePrompt: true},
			want:  BadgeRunning,
		},
		{
			name:  "Should prefer open work over an early stop",
			input: BadgeInputs{State: StateActive, EndedEarly: true, Waiting: true},
			want:  BadgeWaiting,
		},
		{
			name:  "Should prefer stopped lifecycle over an early stop",
			input: BadgeInputs{State: StateStopped, EndedEarly: true},
			want:  BadgeStopped,
		},
		{
			name:  "Should request attention for a stopped session back from Later",
			input: BadgeInputs{State: StateStopped, ReturnedFromLater: true},
			want:  BadgeNeedsAttention,
		},
		{
			name:  "Should prefer a terminal failure over a return from Later",
			input: BadgeInputs{State: StateStopped, ReturnedFromLater: true, Failure: failure},
			want:  BadgeFailed,
		},
		{
			name:  "Should read a failure the operator marked as seen as a plain stop",
			input: BadgeInputs{State: StateStopped, Failure: failure, FailureSeen: true},
			want:  BadgeStopped,
		},
		{
			name: "Should keep a seen failure in Needs you while it is back from Later",
			input: BadgeInputs{
				State: StateStopped, Failure: failure, FailureSeen: true, ReturnedFromLater: true,
			},
			want: BadgeNeedsAttention,
		},
		{
			name:  "Should derive idle for an active settled session",
			input: BadgeInputs{State: StateActive},
			want:  BadgeIdle,
		},
		{name: "Should keep zero-value input unknown", input: BadgeInputs{}, want: BadgeUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := CanonicalBadge(test.input); got != test.want {
				t.Fatalf("CanonicalBadge() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestClassForBadgeUsesCanonicalAttentionClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		badge Badge
		want  AttentionClass
	}{
		{badge: BadgeWaitingForInput, want: AttentionNeedsYou},
		{badge: BadgeNeedsAttention, want: AttentionNeedsYou},
		{badge: BadgeWaitingForAuth, want: AttentionNeedsYou},
		{badge: BadgeFailed, want: AttentionNeedsYou},
		{badge: BadgeDone, want: AttentionFinished},
		{badge: BadgeRunning, want: AttentionNone},
		{badge: BadgeWaiting, want: AttentionNone},
		{badge: BadgeIdle, want: AttentionNone},
		{badge: BadgeStopped, want: AttentionNone},
		{badge: BadgeHung, want: AttentionNone},
		{badge: BadgeUnhealthy, want: AttentionNone},
		{badge: BadgeUnknown, want: AttentionNone},
		{badge: Badge("future-badge"), want: AttentionNone},
	}
	for _, test := range tests {
		t.Run("Should classify "+string(test.badge), func(t *testing.T) {
			t.Parallel()
			if got := ClassForBadge(test.badge); got != test.want {
				t.Fatalf("ClassForBadge(%q) = %q, want %q", test.badge, got, test.want)
			}
		})
	}
}

func TestParseBadgeFiltersUsesThePublicVocabulary(t *testing.T) {
	t.Parallel()

	t.Run("Should leave omitted CLI and native search filters unrestricted", func(t *testing.T) {
		t.Parallel()
		for _, values := range [][]string{nil, {""}, {" ", ","}} {
			badges, err := ParseBadgeFilters(values)
			if err != nil || len(badges) != 0 {
				t.Fatalf("ParseBadgeFilters(%q) = %v, %v", values, badges, err)
			}
		}
	})

	t.Run("Should deduplicate and canonically order comma-separated badges", func(t *testing.T) {
		t.Parallel()
		got, err := ParseBadgeFilters([]string{"done,waiting-for-input", "done"})
		if err != nil {
			t.Fatalf("ParseBadgeFilters() error = %v", err)
		}
		want := []Badge{BadgeWaitingForInput, BadgeDone}
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("ParseBadgeFilters() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should reject unknown and internal fallback badges", func(t *testing.T) {
		t.Parallel()
		for _, value := range []string{"sleeping", string(BadgeUnknown)} {
			if _, err := ParseBadgeFilters([]string{value}); err == nil {
				t.Fatalf("ParseBadgeFilters(%q) error = nil", value)
			}
		}
	})
}

func TestBoardColumnFor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		badge Badge
		state PullRequestState
		want  BoardColumn
	}{
		{"Should prioritize input over an open PR", BadgeWaitingForInput, PullRequestOpen, BoardNeedsYou},
		{"Should prioritize running over an open PR", BadgeRunning, PullRequestOpen, BoardWorking},
		{"Should place waiting sessions without a PR in waiting", BadgeWaiting, "", BoardWaiting},
		{"Should keep waiting sessions with an open PR in waiting", BadgeWaiting, PullRequestOpen, BoardWaiting},
		{"Should place idle sessions with an open PR in review", BadgeIdle, PullRequestOpen, BoardInReview},
		{"Should place merged sessions in done", BadgeDone, PullRequestMerged, BoardDone},
		{"Should place stopped sessions without a PR in done", BadgeStopped, "", BoardDone},
		{"Should place unknown sessions with an open PR in review", BadgeUnknown, PullRequestOpen, BoardInReview},
		{"Should prioritize failure over an open PR", BadgeFailed, PullRequestOpen, BoardNeedsYou},
		{"Should prioritize failure without a PR", BadgeFailed, "", BoardNeedsYou},
		{"Should keep hung sessions working", BadgeHung, PullRequestOpen, BoardWorking},
		{"Should keep unhealthy sessions working", BadgeUnhealthy, "", BoardWorking},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := BoardColumnFor(tt.badge, tt.state); got != tt.want {
				t.Fatalf("BoardColumnFor(%q, %q) = %q, want %q", tt.badge, tt.state, got, tt.want)
			}
		})
	}
}

func TestWaitingBadgePrecedenceAndReasons(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input BadgeInputs
		want  Badge
	}{
		{"Should wait instead of completing unseen work", BadgeInputs{State: StateActive, Waiting: true, Unseen: true}, BadgeWaiting},
		{"Should preserve authorization precedence", BadgeInputs{State: StateActive, Waiting: true, PendingAuth: true}, BadgeWaitingForAuth},
		{"Should preserve running precedence", BadgeInputs{State: StateActive, Waiting: true, ActivePrompt: true}, BadgeRunning},
		{"Should preserve stopped precedence", BadgeInputs{State: StateStopped, Waiting: true}, BadgeStopped},
		{"Should preserve degraded precedence", BadgeInputs{State: StateActive, Waiting: true, Stalled: true}, BadgeHung},
		{"Should keep an ineligible session unknown", BadgeInputs{Waiting: true}, BadgeUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := CanonicalBadge(tc.input); got != tc.want {
				t.Fatalf("badge = %s, want %s", got, tc.want)
			}
		})
	}
	for _, kind := range WorkSignalKindValues() {
		t.Run("Should derive the waiting reason for "+kind, func(t *testing.T) {
			t.Parallel()
			signals := []WorkSignal{{Kind: WorkSignalKind(kind)}}
			want := WaitingOnSessions
			switch WorkSignalKind(kind) {
			case WorkSignalAgentProgress, WorkSignalToolRunning, WorkSignalHeldPermission:
				want = ""
			case WorkSignalScheduledWait, WorkSignalActiveMonitor:
				want = WaitingOnMonitor
			case WorkSignalProviderQuota:
				want = WaitingOnProviderQuota
			}
			if got := WaitingOnFor(signals); got != want {
				t.Fatalf("reason = %q, want %q", got, want)
			}
			info := &Info{
				State:               StateActive,
				LastSettledRevision: 1,
				Supervision:         &SupervisionState{WorkSignals: signals},
			}
			badge := BadgeDone
			if want != "" {
				badge = BadgeWaiting
			}
			if got := BadgeForInfo(info); got != badge {
				t.Fatalf("info badge = %s, want %s", got, badge)
			}
			if got := BadgeForHealth(
				info,
				heartbeat.SessionHealth{State: heartbeat.SessionHealthStateIdle},
			); got != badge {
				t.Fatalf("health badge = %s, want %s", got, badge)
			}
		})
	}
	t.Run("Should prefer sessions over monitors regardless of order", func(t *testing.T) {
		t.Parallel()
		for _, signals := range [][]WorkSignal{
			{{Kind: WorkSignalActiveMonitor}, {Kind: WorkSignalAwaitingReply}},
			{{Kind: WorkSignalAwaitingReply}, {Kind: WorkSignalScheduledWait}},
		} {
			if got := WaitingOnFor(signals); got != WaitingOnSessions {
				t.Fatalf("reason = %s", got)
			}
		}
		if got := WaitingOnFor(nil); got != "" {
			t.Fatalf("empty reason = %s", got)
		}
	})
}

// Invariant: direct links affect only settled sessions; activity and admission win.
// Owner: session board derivation; canonical badge suite.
func TestBoardColumnWithLinkedWork(t *testing.T) {
	t.Parallel()
	for _, badge := range []Badge{BadgeRunning, BadgeIdle, BadgeDone, BadgeStopped, BadgeUnknown, BadgeWaiting} {
		for _, linked := range []bool{false, true} {
			for _, own := range []PullRequestState{"", PullRequestOpen} {
				for _, pending := range []bool{false, true} {
					want := BoardColumnFor(badge, own)
					if (linked || own == PullRequestOpen) &&
						(badge == BadgeIdle || badge == BadgeDone || badge == BadgeStopped) {
						want = BoardInReview
						if pending && badge != BadgeStopped {
							want = BoardWorking
						}
					}
					if got := BoardColumnWithLinkedWork(badge, own, linked, pending); got != want {
						t.Errorf(
							"badge=%s linked=%v own=%s pending=%v got=%s want=%s",
							badge,
							linked,
							own,
							pending,
							got,
							want,
						)
					}
				}
			}
		}
	}

	for _, tt := range []struct {
		name    string
		badge   Badge
		pending bool
		own     PullRequestState
		want    BoardColumn
	}{
		{"Should keep running work in Working", BadgeRunning, false, "", BoardWorking},
		{"Should keep waiting work in Waiting", BadgeWaiting, false, "", BoardWaiting},
		{"Should keep unknown state unchanged", BadgeUnknown, false, "", BoardDone},
		{"Should preserve unknown own PR behavior", BadgeUnknown, false, PullRequestOpen, BoardInReview},
		{"Should keep queued input in Working", BadgeIdle, true, "", BoardWorking},
		{"Should keep attention ahead of queue", BadgeWaitingForInput, true, "", BoardNeedsYou},
		{"Should place stopped linked work in review", BadgeStopped, false, "", BoardInReview},
		{"Should place settled linked work in review", BadgeIdle, false, "", BoardInReview},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := BoardColumnWithLinkedWork(tt.badge, tt.own, true, tt.pending); got != tt.want {
				t.Fatalf("column=%s want=%s", got, tt.want)
			}
		})
	}
}

// UT-001 and UT-002. The stop attribution survives a restart, including a daemon stop from the CLI.
func TestRestartBadge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, phase string
		want        Badge
	}{
		{"held", "held", BadgeWaiting}, {"claimed", "claimed", BadgeWaiting}, {"blocked", "needs_you", BadgeNeedsAttention},
		{"question", "asking", BadgeWaitingForInput}, {"upgrade", "unchecked", BadgeIdle}, {"released", "", BadgeIdle},
	} {
		t.Run("Should project "+tc.name+" work (UT-001)", func(t *testing.T) {
			t.Parallel()
			row := &store.SessionInfo{State: string(StateStopped), StopReason: store.StopShutdown}
			if tc.phase != "" {
				row.Interruption = &store.SessionInterruption{State: tc.phase, ID: "int-1"}
			}
			info := InfoFromCatalog(row)
			if got := BadgeForInfo(info); got != tc.want {
				t.Fatalf("badge = %s, want %s", got, tc.want)
			}
			if tc.phase == "needs_you" {
				info.Later = &store.SessionLater{}
				if BadgeForInfo(info) != BadgeIdle {
					t.Fatal("Later session still needs attention")
				}
				info.Later = nil
				info.ArchivedAt = new(time.Time)
				if BadgeForInfo(info) != BadgeIdle {
					t.Fatal("archived session still needs attention")
				}
				info.ArchivedAt = nil
				info.BlockerRevision, info.BlockerAckRevision = 1, 1
				if BadgeForInfo(info) != BadgeIdle {
					t.Fatal("acknowledged interruption still needs attention")
				}
			}
		})
	}
	t.Run("Should preserve explicit cancellation, quota and failure (UT-002)", func(t *testing.T) {
		t.Parallel()
		info := &Info{
			State:      StateStopped,
			StopReason: store.StopUserCanceled,
			StopActor:  stopActorDaemon,
			StopDetail: daemonStoppedDetail,
		}
		if got := BadgeForInfo(info); got != BadgeIdle {
			t.Fatalf("daemon stop = %s", got)
		}
		info.LastSettledRevision = 1
		if got := BadgeForInfo(info); got != BadgeDone {
			t.Fatalf("unseen = %s", got)
		}
		info.StopActor = "human"
		if got := BadgeForInfo(info); got != BadgeStopped {
			t.Fatalf("explicit stop = %s", got)
		}
		info.Failure = &store.SessionFailure{Kind: store.FailurePrompt}
		if got := BadgeForInfo(info); got != BadgeFailed {
			t.Fatalf("failure = %s", got)
		}
		if got := CanonicalBadge(
			BadgeInputs{
				State:           StateStopped,
				Restart:         &RestartStatus{State: RestartStateInterrupted},
				WaitingForQuota: true,
			},
		); got != BadgeWaiting {
			t.Fatalf("quota = %s", got)
		}
	})
}
