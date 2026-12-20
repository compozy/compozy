package browser

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

type fenceDriver struct {
	generation uint64
	fence      func(context.Context, uint64) error
}

func (d fenceDriver) DriverGeneration() uint64 { return d.generation }
func (d fenceDriver) FenceTakeover(ctx context.Context, epoch uint64) error {
	if d.fence != nil {
		return d.fence(ctx, epoch)
	}
	return nil
}

func TestSessionControl(t *testing.T) {
	t.Parallel()
	agent := Actor{Kind: ActorAgent, ID: "a", RunID: "r", RunGeneration: 1}
	human := Actor{Kind: ActorHuman, ID: "h"}
	t.Run("Should derive driving rights for each viewer without claiming control at open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		tab, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		if tab.Control.Owner != Unclaimed || tab.Viewer == nil || tab.Viewer.Driving || !tab.Viewer.CanDrive ||
			!tab.Viewer.CanClose {
			t.Fatalf("Opening viewer = %+v", tab)
		}
		_, err = m.Act(ctx, agent, tab.TabID, ActRequest{Action: actionPress, Key: "Enter"})
		requireOK(t, err)
		agentView, err := m.Get(ctx, agent, tab.TabID)
		requireOK(t, err)
		humanView, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if !agentView.Viewer.Driving || humanView.Viewer.Driving || !humanView.Viewer.CanDrive {
			t.Fatal("The viewer inherited another actor's control.")
		}
		live, err := m.lookup(ctx, operator, tab.TabID)
		requireOK(t, err)
		requireCode(t, live.control.takeInput(ctx, operator), ErrorCodePermissionDenied)
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlTake)
		requireOK(t, err)
		second := operator
		second.ID = "other"
		view, err := m.Get(ctx, second, tab.TabID)
		requireOK(t, err)
		if view.Viewer.CanDrive || view.Viewer.Driving {
			t.Fatal("Direct input can displace another operator.")
		}
		requireCode(t, live.control.takeInput(ctx, second), ErrorCodePermissionDenied)
	})
	t.Run("Should keep agent control until the operator explicitly takes the page", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		calls := 0
		stream := testInputStream(t, AttachOperate, mockPage{
			call: func(context.Context, string, uint64, string, any, any) error {
				calls++
				return nil
			},
		})
		control := stream.tab.control
		t.Cleanup(control.Close)
		driver := agent
		driver.ProfileID = stream.viewer.actor.ProfileID
		driver.WorkspaceID = stream.viewer.actor.WorkspaceID
		requireOK(t, control.Take(ctx, driver))
		before := control.Observe()
		requireCode(t, stream.Handle(ctx, []byte(`{"type":"mouse","action":"mouseMoved"}`)), ErrorCodePermissionDenied)
		press := []byte(`{"type":"mouse","action":"mousePressed","button":"left"}`)
		for _, input := range [][]byte{
			press, []byte(`{"type":"wheel","deltaY":1}`),
			[]byte(`{"type":"key","action":"keyDown","key":"a"}`), []byte(`{"type":"text","text":"a"}`),
		} {
			requireCode(t, stream.Handle(ctx, input), ErrorCodePermissionDenied)
		}
		if after := control.Observe(); after.Owner != before.Owner || after.Epoch != before.Epoch || calls != 0 {
			t.Fatalf("Operator input changed agent control = %+v, calls = %d", after, calls)
		}
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(t, stream.Handle(ctx, press))
		if calls != 1 || control.Observe().Owner != stream.viewer.actor.OwnerKey() {
			t.Fatal("The explicit takeover did not admit the operator press.")
		}
	})
	t.Run("Should release a finished prompt across tabs without releasing another run or a human", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		next := agent
		next.RunID = "next"
		next.RunGeneration++
		user := agent
		user.WorkspaceID = userWorkspace
		manager := &Manager{tabs: map[string]*liveTab{"opening": {}}}
		for id, owner := range map[string]Actor{"first": agent, "user": user, "other": next, "manual": human} {
			c := NewSessionControl(fenceDriver{})
			t.Cleanup(c.Close)
			requireOK(t, c.Take(ctx, owner))
			manager.tabs[id] = &liveTab{control: c, ready: true}
		}
		requireOK(t, manager.TurnSettled(ctx, agent))
		for _, id := range []string{"first", "user"} {
			c := manager.tabs[id].control
			if c.Observe().Owner != Unclaimed {
				t.Fatalf("tab %q retained the settled prompt", id)
			}
		}
		requireOK(t, manager.tabs["first"].control.Take(ctx, next))
		requireOK(t, manager.TurnSettled(ctx, agent))
		for _, id := range []string{"first", "other"} {
			if manager.tabs[id].control.Observe().Owner != next.OwnerKey() {
				t.Fatalf("late settlement released the next prompt on %q", id)
			}
		}
		requireOK(t, manager.SessionStopped(ctx, agent.ID))
		if manager.tabs["first"].control.Observe().Owner != Unclaimed ||
			manager.tabs["other"].control.Observe().Owner != Unclaimed ||
			manager.tabs["manual"].control.Observe().Owner != human.OwnerKey() {
			t.Fatal("session stop released the wrong tabs")
		}
	})
	t.Run("Should prevent concurrent writers and reject observer release", func(t *testing.T) {
		t.Parallel()
		for _, owner := range []Actor{
			agent, human,
			{Kind: ActorExtension, ID: "a"},
			{Kind: ActorApp, ID: "a", AppAllowed: true},
			{Kind: ActorSystem, ID: "a"},
		} {
			c := NewSessionControl(fenceDriver{})
			requireOK(t, c.Take(t.Context(), owner))
			other := Actor{Kind: ActorHuman, ID: "other"}
			requireCode(t, c.Release(t.Context(), other), ErrorCodePermissionDenied)
			if c.Observe().Owner != owner.OwnerKey() {
				t.Fatal("owner changed")
			}
			want := ErrorCodeControlAgentConflict
			if owner == human {
				want = ErrorCodeControlHuman
			}
			requireCode(t, c.Take(t.Context(), Actor{Kind: ActorExtension, ID: "other"}), want)
			requireOK(t, c.Release(t.Context(), owner))
		}
	})
	t.Run("Should serialize the same owner and preserve order when a waiter cancels", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c := NewSessionControl(fenceDriver{})
			defer c.Close()
			first := make(chan struct{})
			done := make(chan error, 3)
			var order []int
			for i := range 3 {
				ctx, cancel := context.WithCancel(t.Context())
				t.Cleanup(cancel)
				go func() {
					done <- c.Mutate(ctx, agent, func(context.Context, uint64) error {
						order = append(order, i)
						if i == 0 {
							<-first
						}
						return nil
					})
				}()
				synctest.Wait()
				if i == 1 {
					cancel()
					synctest.Wait()
				}
			}
			if len(order) != 1 || <-done != context.Canceled {
				t.Fatal(order)
			}
			close(first)
			requireOK(t, <-done)
			requireOK(t, <-done)
			if len(order) != 2 || order[1] != 2 {
				t.Fatal(order)
			}
		})
	})
	t.Run("Should cancel queued and active writes while observers see the drain", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			resume := make(chan struct{})
			c := NewSessionControl(fenceDriver{fence: func(context.Context, uint64) error { <-resume; return nil }})
			writes := make(chan error, 2)
			go func() {
				writes <- c.Mutate(t.Context(), agent, func(ctx context.Context, _ uint64) error { <-ctx.Done(); return ctx.Err() })
			}()
			synctest.Wait()
			go func() {
				writes <- c.Mutate(t.Context(), agent, func(context.Context, uint64) error {
					t.Error("queued mutation executed")
					return nil
				})
			}()
			synctest.Wait()
			taken := make(chan error, 1)
			go func() { taken <- c.Take(t.Context(), human) }()
			synctest.Wait()
			if s := c.Observe(); !s.Draining || s.Epoch != 2 || s.Owner != "human:h" {
				t.Fatal(s)
			}
			requireCode(t, <-writes, ErrorCodeControlLost)
			requireCode(t, <-writes, ErrorCodeControlLost)
			close(resume)
			requireOK(t, <-taken)
			if c.Observe().Draining {
				t.Fatal("gate still closed")
			}
		})
	})
	t.Run("Should retain the gate after timeout or disconnect until a clean generation arrives", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			for _, timeout := range []bool{true, false} {
				d := fenceDriver{generation: 2, fence: func(ctx context.Context, _ uint64) error {
					if timeout {
						<-ctx.Done()
						return ctx.Err()
					}
					return context.Canceled
				}}
				c := NewSessionControl(d)
				start := time.Now()
				requireCode(t, c.Take(t.Context(), human), ErrorCodeControlLost)
				if !c.Observe().Draining || timeout && time.Since(start) != 250*time.Millisecond {
					t.Fatal(c.Observe())
				}
				requireCode(t, c.Recover(t.Context(), d), ErrorCodeControlLost)
				requireOK(t, c.Recover(t.Context(), fenceDriver{generation: 3}))
			}
		})
	})
	t.Run("Should release only the active agent run on settle stop or idle", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c := NewSessionControl(fenceDriver{})
			requireOK(t, c.Take(t.Context(), agent))
			stale := agent
			stale.RunGeneration++
			requireOK(t, c.TurnSettled(t.Context(), stale))
			if c.Observe().Owner != agent.OwnerKey() {
				t.Fatal("stale release")
			}
			requireOK(t, c.TurnSettled(t.Context(), agent))
			if c.Observe().Owner != Unclaimed {
				t.Fatal(c.Observe())
			}
			requireOK(t, c.Take(t.Context(), agent))
			requireOK(t, c.SessionStopped(t.Context(), agent.ID))
			if c.Observe().Owner != Unclaimed {
				t.Fatal(c.Observe())
			}
			requireOK(t, c.Take(t.Context(), agent))
			time.Sleep(5 * time.Minute)
			synctest.Wait()
			if c.Observe().Owner != Unclaimed {
				t.Fatal(c.Observe())
			}
		})
	})
}
