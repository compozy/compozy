package nativeapps

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const editor = "com.apple.TextEdit"

type testStore struct {
	Store
	holds map[string]bool
}

func (s testStore) StopNativeApps(_ context.Context, ids []string) error {
	for _, id := range ids {
		s.holds[id] = true
	}
	return nil
}

func (s testStore) ClearNativeAppStop(_ context.Context, id string) (bool, error) {
	held := s.holds[id]
	delete(s.holds, id)
	return held, nil
}

func (s testStore) NativeAppStopped(_ context.Context, id string) (bool, error) {
	return s.holds[id], nil
}

func (s testStore) NativeAppStops(_ context.Context, profile string) ([]StoppedRun, error) {
	var stops []StoppedRun
	if profile == "profile" {
		for _, id := range slices.Sorted(maps.Keys(s.holds)) {
			stops = append(stops, StoppedRun{SessionID: id, AgentName: "agent"})
		}
	}
	return stops, nil
}

func (testStore) NativeAppGrants(context.Context, Scope, string) ([]Grant, error) {
	return []Grant{{AppID: editor, Access: "control"}}, nil
}

type testDriver struct {
	exchange func(context.Context, Command) (Result, error)
}

func (d testDriver) Exchange(ctx context.Context, c Command) (Result, error) {
	return d.exchange(ctx, c)
}
func (testDriver) Stop() {}

func inputFixture(t *testing.T, dispatch func(context.Context, Command) (Result, error)) (*Service, Scope, Input) {
	t.Helper()
	svc := New(testStore{holds: make(map[string]bool)}, "darwin", func() Config {
		return Config{Enabled: true, OperatorQuiet: 3 * time.Second, ActionTimeout: 30 * time.Second}
	}, nil)
	t.Cleanup(svc.Attach(testDriver{exchange: func(ctx context.Context, c Command) (Result, error) {
		if c.Op == "snapshot" {
			return Result{
				Snapshot: &Snapshot{
					AppID:            c.AppID,
					WindowID:         "w",
					SnapshotID:       "s",
					PID:              42,
					ProcessStartedAt: "now",
					Epoch:            c.Epoch,
				},
			}, nil
		}
		return dispatch(ctx, c)
	}}))
	a := Scope{AgentName: "agent", SessionID: "session", ProfileID: "profile"}
	in := Input{AppID: editor, WindowID: "w", SnapshotID: "s", Action: "type_text", Text: new(strings.Repeat("é", 64))}
	if _, err := svc.Execute(t.Context(), a, "snapshot", in); err != nil {
		t.Fatal(err)
	}
	return svc, a, in
}

// UT-025. Electron owns the live OS checks. These cases verify the daemon's fence and the relay refusals.
func TestDesktopInput(t *testing.T) {
	t.Parallel()
	t.Run("Should send an empty value only when the caller supplies text", func(t *testing.T) {
		t.Parallel()
		calls := 0
		svc, actor, _ := inputFixture(t, func(_ context.Context, cmd Command) (Result, error) {
			calls++
			raw, err := json.Marshal(frame{ID: "clear", Command: &cmd})
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Command map[string]any `json:"command"`
			}
			if err := json.Unmarshal(raw, &wire); err != nil || wire.Command["text"] != "" {
				t.Fatalf("encoded command = %s, err = %v", raw, err)
			}
			return Result{Effect: "confirmed", Snapshot: &Snapshot{
				AppID: editor, WindowID: "w", SnapshotID: "next", PID: 42, ProcessStartedAt: "now", Epoch: cmd.Epoch,
			}}, nil
		})
		in := Input{AppID: editor, WindowID: "w", SnapshotID: "s", ElementID: "body", Action: "set_value"}
		if _, err := svc.Execute(t.Context(), actor, OpAct, in); Failure(err).Code != NotAllowed || calls != 0 {
			t.Fatalf("missing text: calls = %d, err = %v", calls, err)
		}
		if err := json.Unmarshal([]byte(`{"text":""}`), &in); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Execute(t.Context(), actor, OpAct, in); err != nil || calls != 1 {
			t.Fatalf("empty text: calls = %d, err = %v", calls, err)
		}
	})
	t.Run("Should release only the ended session and reject its queued input", func(t *testing.T) {
		t.Parallel()
		svc, a, in := inputFixture(t, nil)
		other := a
		other.SessionID = "other"
		if err := svc.Authorize(t.Context(), other, "open", in); err != nil {
			t.Fatal(err)
		}
		generation, err := svc.acquire(t.Context(), a, "act", in)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { <-svc.queue }()
		svc.EndSession(a.SessionID)
		if _, _, err := svc.prepare(t.Context(), a, "act", in, generation); err == nil {
			t.Fatal("ended session retained access")
		}
		if _, ok := svc.runs[other.SessionID]; !ok || len(svc.runs) != 1 || svc.latest != nil {
			t.Fatal("unexpected session or snapshot after cleanup")
		}
	})
	for _, reason := range []string{"pid", "process_started_at", "window", "snapshot", "security_window", "locked"} {
		t.Run("Should reject a changed target for "+reason, func(t *testing.T) {
			t.Parallel()
			calls := 0
			svc, a, in := inputFixture(t, func(context.Context, Command) (Result, error) {
				calls++
				return Result{Error: &Error{Code: Stale, Reason: reason}}, nil
			})
			expected := 1
			switch reason {
			case "window":
				in.WindowID = "other"
				expected = 0
			case "snapshot":
				in.SnapshotID = "other"
				expected = 0
			}
			_, err := svc.Execute(t.Context(), a, "act", in)
			if err == nil || Failure(err).Code != Stale || Failure(err).EffectMayHaveCommitted || calls != expected {
				t.Fatalf("calls = %d, error = %v", calls, err)
			}
		})
	}
	for _, sent := range []int{0, 32} {
		name := "before input"
		if sent != 0 {
			name = "between parts"
		}
		t.Run("Should stop "+name, func(t *testing.T) {
			t.Parallel()
			var service *Service
			svc, a, in := inputFixture(t, func(context.Context, Command) (Result, error) {
				service.PhysicalInput()
				return Result{Error: interrupted(sent, false)}, nil
			})
			service = svc
			if sent == 0 {
				svc.PhysicalInput()
			}
			_, err := svc.Execute(t.Context(), a, "act", in)
			e := Failure(err)
			if e.Code != Active || e.Retryable != (sent == 0) || e.EffectMayHaveCommitted != (sent > 0) ||
				e.Details == nil ||
				e.Details.CharactersSent != sent {
				t.Fatalf("interruption = %+v", e)
			}
		})
	}
	t.Run("Should consume the snapshot after an unknown result", func(t *testing.T) {
		t.Parallel()
		calls := 0
		svc, a, in := inputFixture(
			t,
			func(context.Context, Command) (Result, error) { calls++; return Result{}, context.DeadlineExceeded },
		)
		_, err := svc.Execute(t.Context(), a, "act", in)
		if e := Failure(err); e.Retryable || !e.EffectMayHaveCommitted {
			t.Fatal(e)
		}
		_, err = svc.Execute(t.Context(), a, "act", in)
		if calls != 1 || Failure(err).Code != Stale {
			t.Fatalf("dispatches = %d, error = %v", calls, err)
		}
	})
	t.Run("Should fail closed after a partial or unverified effect", func(t *testing.T) {
		t.Parallel()
		for _, effect := range []string{"partial", "unverifiable", "suspected_noop", ""} {
			calls := 0
			svc, a, in := inputFixture(t, func(_ context.Context, c Command) (Result, error) {
				calls++
				return Result{Effect: effect, Snapshot: &Snapshot{AppID: editor, WindowID: "w", SnapshotID: "second",
					PID: 42, ProcessStartedAt: "now", Epoch: c.Epoch}}, nil
			})
			_, err := svc.Execute(t.Context(), a, "act", in)
			if err == nil || Failure(err).Retryable || !Failure(err).EffectMayHaveCommitted {
				t.Fatalf("effect %q: %v", effect, err)
			}
			_, err = svc.Execute(t.Context(), a, "act", in)
			if calls != 1 || Failure(err).Code != Stale {
				t.Fatalf("repeated %q: %v", effect, err)
			}
		}
	})
	t.Run("Should serialize two agents and clear queued input", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var calls atomic.Int32
			unblock := make(chan struct{})
			svc, a, in := inputFixture(t, func(ctx context.Context, _ Command) (Result, error) {
				calls.Add(1)
				select {
				case <-ctx.Done():
					return Result{}, ctx.Err()
				case <-unblock:
					return Result{}, errors.New("closed")
				}
			})
			done := make(chan error, 2)
			start := func(actor Scope) { go func() { _, err := svc.Execute(t.Context(), actor, "open", in); done <- err }() }
			start(a)
			synctest.Wait()
			a.AgentName = "second"
			start(a)
			synctest.Wait()
			if calls.Load() != 1 {
				t.Fatal("overlapping input")
			}
			svc.PhysicalInput()
			synctest.Wait()
			if err := <-done; Failure(err).Code != Active {
				t.Fatal(err)
			}
			close(unblock)
			if err := <-done; !Failure(err).EffectMayHaveCommitted || calls.Load() != 1 {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should reserve installed apps and active input for the operator", func(t *testing.T) {
		t.Parallel()
		svc, a, _ := inputFixture(t, func(context.Context, Command) (Result, error) {
			return Result{Status: &Status{
				State: "permission_missing",
				Permissions: []Permission{
					{"accessibility", true},
					{"screen_recording", false},
					{"input_monitoring", true},
				},
				Apps: []App{
					{AppID: "com.apple.Terminal", DisplayName: "Terminal"},
					{AppID: editor, DisplayName: "TextEdit"},
				},
			}}, nil
		})
		if status := svc.Status(t.Context(), Scope{Operator: true, ProfileID: "other"}); status.Active != nil {
			t.Fatal("another profile saw the active session")
		}
		if status := svc.Status(t.Context(), a); len(status.Apps) != 0 || status.Active != nil {
			t.Fatal("the agent saw the app list or another agent")
		}
		status := svc.Status(t.Context(), Scope{Operator: true, ProfileID: a.ProfileID})
		if len(status.Permissions) != 3 || !status.Permissions[0].Granted || status.Permissions[1].Granted ||
			status.Permissions[1].Name != "screen_recording" || len(status.Apps) != 2 || status.Apps[0].Refusal != "terminal" ||
			status.Apps[1].Refusal != "" || status.Active == nil || status.Active.AgentName != a.AgentName {
			t.Fatalf("operator status = %+v", status)
		}
	})
	t.Run("Should keep activity between calls and publish the quiet and idle transitions", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			svc, a, in := inputFixture(t, func(_ context.Context, cmd Command) (Result, error) {
				if cmd.Op == OpOpen {
					return Result{Effect: "confirmed"}, nil
				}
				return Result{Status: &Status{State: StateReady}}, nil
			})
			var wakes atomic.Int32
			svc.SetActivityObserver(func(id string) {
				if id == a.SessionID {
					wakes.Add(1)
				}
			})
			current := func() *Activity {
				return svc.Status(t.Context(), Scope{Operator: true, ProfileID: a.ProfileID}).Active
			}
			first := current()
			if first == nil || first.SessionID != a.SessionID || first.AppID != editor || first.Waiting {
				t.Fatalf("snapshot activity = %+v", first)
			}
			svc.PhysicalInput()
			if item := current(); item == nil || !item.Waiting || first.Waiting || wakes.Load() != 1 {
				t.Fatalf("physical input activity = %+v", item)
			}
			<-time.After(3 * time.Second)
			synctest.Wait()
			if item := current(); item == nil || item.Waiting || wakes.Load() != 2 {
				t.Fatalf("quiet activity = %+v", item)
			}
			if _, err := svc.Execute(t.Context(), a, OpOpen, in); err != nil {
				t.Fatal(err)
			}
			<-time.After(14 * time.Second)
			if current() == nil {
				t.Fatal("the second call did not extend the activity interval")
			}
			<-time.After(time.Second)
			synctest.Wait()
			if wakes.Load() != 3 || current() != nil {
				t.Fatal("missing idle transition after 15 seconds")
			}
			if _, err := svc.Execute(t.Context(), a, OpSnapshot, in); err != nil {
				t.Fatal(err)
			}
			svc.PromptRunChanged(a.SessionID, a.RunID, false)
			if current() != nil || wakes.Load() != 5 {
				t.Fatal("activity did not start again and end with the run")
			}
		})
	})
	t.Run("Should reject oversized snapshots and omit unrequested images", func(t *testing.T) {
		t.Parallel()
		svc := new(Service)
		a := Scope{}
		cmd := Command{Op: "snapshot", AppID: editor}
		r := Result{
			Snapshot: &Snapshot{
				AppID:            editor,
				WindowID:         "win",
				PID:              1,
				ProcessStartedAt: "start",
				SnapshotID:       "one",
				Image:            "image",
			},
		}
		if err := svc.acceptSnapshot(a, cmd, &r); err != nil || r.Snapshot.Image != "" {
			t.Fatal(err)
		}
		for _, elements := range [][]Element{make([]Element, 501), {{Label: strings.Repeat("x", 65536)}}} {
			r.Snapshot.Elements = elements
			if err := svc.acceptSnapshot(a, cmd, &r); err == nil {
				t.Fatal("oversized snapshot accepted")
			}
		}
	})
}

// UT-025. A human decision is stronger than input activity, even for a call in the queue.
func TestDesktopStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		finish := make(chan struct{})
		svc, active, in := inputFixture(t, func(_ context.Context, cmd Command) (Result, error) {
			if cmd.Op == OpStatus {
				return Result{Status: &Status{State: StateReady}}, nil
			}
			<-finish
			return Result{Error: interrupted(32, true)}, nil
		})
		queued := active
		queued.SessionID = "second"
		read := active
		read.SessionID = "previous"
		if _, err := svc.Execute(t.Context(), read, "snapshot", in); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		for _, actor := range []Scope{active, queued} {
			go func() { _, err := svc.Execute(t.Context(), actor, "open", in); done <- err }()
			synctest.Wait()
		}
		operator := Scope{ProfileID: active.ProfileID, Operator: true}
		if item := svc.Status(t.Context(), operator).Active; item == nil || item.SessionID != active.SessionID {
			t.Fatal("missing active exchange")
		}
		if err := svc.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		status := svc.Status(t.Context(), operator)
		if status.Active != nil || len(status.Stopped) != 3 || status.Stopped[0].SessionID != read.SessionID ||
			status.Stopped[1].SessionID != queued.SessionID || status.Stopped[2].SessionID != active.SessionID {
			t.Fatalf("stopped sessions = %+v", status)
		}
		if len(svc.Status(t.Context(), active).Stopped) != 0 ||
			len(svc.Status(t.Context(), Scope{Operator: true, ProfileID: "other"}).Stopped) != 0 {
			t.Fatal("stop notice outside the operator profile")
		}
		if e := Failure(<-done); e.Reason != "stopped_by_person" || e.Retryable || e.EffectMayHaveCommitted {
			t.Fatal(e)
		}
		close(finish)
		if e := Failure(<-done); e.Reason != "stopped_by_person" || e.Retryable || !e.EffectMayHaveCommitted ||
			e.Details == nil || e.Details.CharactersSent != 32 {
			t.Fatal(e)
		}
		for _, actor := range []Scope{active, queued, read} {
			if _, err := svc.Execute(t.Context(), actor, "snapshot", in); err != nil {
				t.Fatal(err)
			}
			for _, op := range []string{"open", "act"} {
				if err := svc.Authorize(t.Context(), actor, op, in); Failure(err).Reason != "stopped_by_person" {
					t.Fatal(err)
				}
			}
			svc.PromptRunChanged(actor.SessionID, actor.RunID, false)
			status := svc.Status(t.Context(), operator)
			if status.Active != nil || len(status.Stopped) == 0 {
				t.Fatal("the stop notice must survive another snapshot and the end of the run")
			}
			actor.RunID = "later"
			if actor.SessionID == read.SessionID {
				svc.EndSession(actor.SessionID)
			} else {
				svc.PromptRunChanged(actor.SessionID, actor.RunID, true)
			}
			if err := svc.Authorize(t.Context(), actor, OpOpen, in); Failure(err).Reason != "stopped_by_person" {
				t.Fatal("automatic run cleared the hold")
			}
			if err := svc.OperatorMessage(t.Context(), actor.SessionID); err != nil {
				t.Fatal(err)
			}
			if len(svc.Status(t.Context(), operator).Stopped) != len(status.Stopped)-1 {
				t.Fatal("the operator message did not clear exactly one hold")
			}
			if err := svc.Authorize(t.Context(), actor, "open", in); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestDesktopApprovedInput(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var service *Service
		svc, a, in := inputFixture(t, func(_ context.Context, c Command) (Result, error) {
			if time.Since(start) < 3*time.Second || c.ApprovedEpoch == nil || *c.ApprovedEpoch >= c.Epoch {
				t.Fatal("missing quiet interval or prior epoch")
			}
			service.PhysicalInput()
			return Result{Effect: "confirmed"}, nil
		})
		service = svc
		svc.PhysicalInput()
		in.PersonApproved = true
		_, err := svc.Execute(t.Context(), a, "act", in)
		e := Failure(err)
		if e.Code != Active || e.Retryable || !e.EffectMayHaveCommitted || e.Details == nil ||
			e.Details.CharactersSent != 64 {
			t.Fatalf("confirmed input = %+v", e)
		}
	})
}

func TestDesktopDeadlines(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		svc, a, in := inputFixture(t, func(ctx context.Context, c Command) (Result, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) != 30*time.Second || c.DeadlineMS >= deadline.UnixMilli() ||
				c.DeadlineMS <= time.Now().UnixMilli() {
				t.Fatal("queue time consumed action time")
			}
			return Result{
				Error: &Error{
					Reason:                 "action_timeout",
					EffectMayHaveCommitted: true,
					Details:                &Progress{CharactersSent: 32},
				},
			}, nil
		})
		in.Text = new(strings.Repeat("😀", 1001))
		if err := svc.Authorize(t.Context(), a, "act", in); err == nil {
			t.Fatal("oversized type_text")
		}
		in.Action = "set_value"
		if err := svc.Authorize(t.Context(), a, "act", in); err != nil {
			t.Fatal(err)
		}
		in.Action = "type_text"
		in.Text = new(strings.Repeat("😀", 1000))
		svc.queue <- struct{}{}
		_, err := svc.Execute(t.Context(), a, "act", in)
		if e := Failure(err); e.Reason != "queue_timeout" || !e.Retryable || e.EffectMayHaveCommitted {
			t.Fatal(e)
		}
		time.AfterFunc(29*time.Second, func() { <-svc.queue })
		_, err = svc.Execute(t.Context(), a, "act", in)
		if e := Failure(err); e.Reason != "action_timeout" || e.Retryable || !e.EffectMayHaveCommitted ||
			e.Details == nil || e.Details.CharactersSent != 32 {
			t.Fatal(e)
		}
	})
}

func TestExecutableGrants(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{windowsPlatform, linuxPlatform} {
		t.Run("Should restrict "+platform+" grants to installed direct executables", func(t *testing.T) {
			t.Parallel()
			suffix := ":" + strings.Repeat("a", 64)
			id := platform + ":editor" + suffix
			svc := New(
				testStore{},
				platform,
				func() Config { return Config{Enabled: true, ActionTimeout: time.Second} },
				nil,
			)
			t.Cleanup(svc.Attach(testDriver{exchange: func(context.Context, Command) (Result, error) {
				return Result{Status: &Status{State: StateReady, Apps: []App{{AppID: id, DisplayName: "Editor"}},
					Permissions: []Permission{{Name: "accessibility"}}}}, nil
			}}))
			actor := Scope{ProfileID: "profile", Operator: true}
			status := svc.Status(t.Context(), actor)
			if status.Platform != platform || len(status.Permissions) != 0 {
				t.Fatalf("unexpected status: %+v", status)
			}
			app := App{AppID: id, Access: "read"}
			if err := svc.validateGrant(t.Context(), actor, &app); err != nil || app.DisplayName != "Editor" {
				t.Fatalf("installed app: %+v, error: %v", app, err)
			}
			for _, rule := range []struct{ reason, names string }{
				{"terminal", "cmd pwsh xfce4-terminal st xst sh ksh"},
				{"browser", "chrome msedge firefox surf zen links w3m"},
				{"system_settings", "systemsettings gnome-control-center su sudo doas gksu kdesu runas"},
				{"password_manager", "keepassxc seahorse"},
				{"compozy", "compozyos"},
				{"invalid_app", "applicationframehost wscript flatpak snap appimage python3"},
				{"", "studio sublime_text surface zenity shotwell"},
			} {
				for name := range strings.FieldsSeq(rule.names) {
					if got := svc.refusal(platform + ":" + name + suffix); got != rule.reason {
						t.Errorf("refusal for %s = %q, want %q", name, got, rule.reason)
					}
				}
			}
			for _, bad := range []string{
				platform + ":absent" + suffix, platform + ":editor", "other:editor" + suffix, editor,
			} {
				app.AppID = bad
				if err := svc.validateGrant(t.Context(), actor, &app); err == nil || Failure(err).Code != NotAllowed {
					t.Errorf("grant %s: %v", bad, err)
				}
			}
		})
	}
}
