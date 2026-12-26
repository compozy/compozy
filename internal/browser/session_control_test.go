package browser

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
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

type waitingLeasePage struct {
	*servicePage
	waiting chan struct{}
}

func (p *waitingLeasePage) WithInputLease(ctx context.Context, _ uint64, _ func(context.Context) error) error {
	close(p.waiting)
	<-ctx.Done()
	return ctx.Err()
}

func TestSessionControl(t *testing.T) {
	t.Parallel()
	agent := Actor{Kind: ActorAgent, ID: "a", RunID: "r", RunGeneration: 1}
	human := Actor{Kind: ActorHuman, ID: "h"}
	testControlRecovery(t, agent, human)
	t.Run("Should transfer control during a lease wait before target resolution", func(t *testing.T) {
		t.Parallel()
		for _, action := range []string{actionClick, actionDoubleClick, actionHover, actionDrag, actionPress, actionType, actionFill, actionSelect, actionScroll} {
			t.Run(action, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					ctx := t.Context()
					driver := &waitingLeasePage{servicePage: new(servicePage), waiting: make(chan struct{})}
					c := NewSessionControl(driver)
					defer c.Close()
					tab := &liveTab{driver: driver, control: c}
					finished := make(chan error, 1)
					go func() {
						finished <- c.Mutate(ctx, agent, func(work context.Context, epoch uint64) error {
							return tab.actWithLease(work, agent, epoch, ActRequest{Action: action, Selector: "input"})
						})
					}()
					<-driver.waiting
					start := time.Now()
					requireOK(t, c.Take(ctx, human))
					requireCode(t, <-finished, ErrorCodeControlLost)
					if state := c.Observe(); state.Owner != human.OwnerKey() || state.Draining ||
						time.Since(start) > DrainTimeout ||
						len(driver.recordedMethods()) != 0 {
						t.Fatal(state)
					}
				})
			})
		}
	})
	t.Run("Should give a hidden desktop page more time to release its input", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, client string
			visible      bool
			drain, wait  time.Duration
			lost         bool
		}{
			{"streamed page", "", false, time.Second, DrainTimeout, true},
			{"visible page", "desk", true, time.Second, DrainTimeout, true},
			{"hidden page", "desk", false, time.Second, time.Second, false},
			{"hidden page without an answer", "desk", false, time.Minute, hiddenDrainTimeout, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := NewSessionControl(fenceDriver{fence: func(ctx context.Context, _ uint64) error {
						select {
						case <-time.After(tc.drain):
							return nil
						case <-ctx.Done():
							return ctx.Err()
						}
					}})
					defer c.Close()
					c.page.desktopClient = tc.client
					c.page.views = map[*Viewer]clientView{{}: {id: "desk", visible: tc.visible, desktop: true}}
					start := time.Now()
					err := c.Take(t.Context(), human)
					if waited := time.Since(start); waited != tc.wait {
						t.Fatalf("The takeover ended after %s, want %s", waited, tc.wait)
					}
					if tc.lost {
						requireCode(t, err, ErrorCodeControlLost)
						return
					}
					requireOK(t, err)
					if state := c.Observe(); state.Owner != human.OwnerKey() || state.Draining {
						t.Fatal(state)
					}
				})
			})
		}
	})
	t.Run("Should expire a paused desktop viewer after its last current input", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s := testInputStream(t, AttachOperate, mockPage{})
			c := s.tab.control
			defer c.Close()
			s.viewer.actor.IsOperator = true
			s.tab.owner = s.viewer.actor
			c.bindPage(s.tab)
			c.page.desktopClient = "desk"
			s.window.Pause(true)
			requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","on_screen":true,"client_id":"desk"}`)))
			requireOK(t, c.Take(ctx, s.viewer.actor))
			time.Sleep(29 * time.Second)
			requireOK(t, c.takeInput(ctx, s.viewer.actor, s.viewer))
			time.Sleep(29 * time.Second)
			if c.Observe().Owner == Unclaimed {
				t.Fatal("Input did not renew the lease.")
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if c.Observe().Owner != Unclaimed {
				t.Fatal("A visible viewer kept the idle lease.")
			}
		})
	})
	t.Run("Should honor each hold and release when the last hold ends", func(t *testing.T) {
		t.Parallel()
		for _, hold := range []string{"login", "devtools", "annotation", "dialog", "file_chooser"} {
			t.Run(hold, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := NewSessionControl(fenceDriver{})
					defer c.Close()
					tab := &liveTab{control: c}
					c.bindPage(tab)
					requireOK(t, c.Take(t.Context(), human))
					mutationCode := ErrorCodeControlHuman
					tab.mu.Lock()
					c.mu.Lock()
					switch hold {
					case "login":
						c.state.LoginReqID = "sign-in"
					case "devtools":
						c.state.DevTools = true
						mutationCode = ErrorCodeDevToolsOpen
					case "annotation":
						c.state.Annotating = true
						mutationCode = ErrorCodeAnnotating
					case "dialog":
						tab.info.PendingDialog = &Dialog{}
					case "file_chooser":
						tab.info.PendingFileChoosers = []FileChooser{{}}
					}
					c.mu.Unlock()
					tab.mu.Unlock()
					time.Sleep(31 * time.Second)
					synctest.Wait()
					err := c.Take(t.Context(), agent)
					detail, ok := errors.AsType[*Error](err)
					if !ok || detail.Code != ErrorCodeControlHuman || detail.HeldBy != hold ||
						detail.ReleaseAfterSeconds != 0 || strings.Contains(err.Error(), "30s") {
						t.Fatalf("Held conflict = %+v", err)
					}
					err = c.Mutate(t.Context(), agent, func(context.Context, uint64) error { return nil })
					requireCode(t, err, mutationCode)
					tab.mu.Lock()
					c.mu.Lock()
					c.state.LoginReqID = ""
					c.state.DevTools = false
					c.state.Annotating = false
					tab.info.PendingDialog = nil
					tab.info.PendingFileChoosers = nil
					c.mu.Unlock()
					tab.mu.Unlock()
					time.Sleep(time.Second)
					synctest.Wait()
					if c.Observe().Owner != Unclaimed {
						t.Fatal("The expired hold kept control.")
					}
				})
			})
		}
	})
	t.Run("Should release only the departing controller even on a legacy desktop", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s := testInputStream(t, AttachOperate, mockPage{})
			c := s.tab.control
			defer c.Close()
			c.mu.Lock()
			c.page.legacy = true
			c.page.views = map[*Viewer]clientView{{mode: AttachRead}: {id: "other", visible: true}}
			c.mu.Unlock()
			show := []byte(`{"type":"on_screen","client_id":"main","on_screen":true}`)
			requireOK(t, s.Handle(ctx, show))
			requireOK(t, c.Take(ctx, s.viewer.actor))
			time.Sleep(time.Minute)
			c.mu.Lock()
			typed := c.page.typed
			c.mu.Unlock()
			if c.Observe().Owner == Unclaimed || !typed {
				t.Fatal("The legacy client expired by time or lost its typed hold.")
			}
			requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"main","on_screen":false}`)))
			if c.Observe().Owner != Unclaimed || !c.sleepHeld() {
				t.Fatal("The other viewer kept control or lost its visibility hold.")
			}
			requireOK(t, s.Handle(ctx, show))
			requireOK(t, c.Take(ctx, s.viewer.actor))
			requireOK(t, s.viewer.Disconnect(ctx))
			if c.Observe().Owner != Unclaimed {
				t.Fatal("The disconnected client retained control.")
			}
		})
	})
	t.Run("Should reject a desktop client ID without a matching operator ticket", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			kind   ActorKind
			client string
			remote bool
		}{
			{"remote reader", ActorHuman, "desk", true},
			{"app", ActorApp, "desk", false},
			{"other local reader", ActorHuman, "other", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				s := testInputStream(t, AttachRead, &mediaPage{})
				s.viewer.actor.Kind = tc.kind
				s.viewer.actor.IsOperator = tc.kind == ActorHuman
				s.viewer.actor.AppAllowed = tc.kind == ActorApp
				s.tab.owner = s.viewer.actor
				s.SetRemote(tc.remote)
				c := s.tab.control
				defer c.Close()
				c.bindPage(s.tab)
				c.page.desktopClient = "desk"
				show := []byte(`{"type":"on_screen","client_id":"` + tc.client + `","on_screen":true,"focused":true}`)
				err := s.Handle(ctx, show)
				if tc.client == "desk" {
					requireCode(t, err, ErrorCodePermissionDenied)
				} else {
					requireOK(t, err)
					requireCode(
						t,
						s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"desk","on_screen":true}`)),
						ErrorCodePermissionDenied,
					)
				}
				requireCode(
					t,
					s.Handle(ctx, []byte(`{"type":"passive_action","action":"wheel","deltaY":1}`)),
					ErrorCodePermissionDenied,
				)
				requireCode(
					t,
					c.desktopGesture(DesktopActivity{ClientID: "desk", GestureID: "g"}),
					ErrorCodePermissionDenied,
				)
				if c.effect(effectCopy, nil) != nil || c.Observe().Owner != Unclaimed {
					t.Fatal("A read viewer gained an operator gesture or control.")
				}
			})
		}
	})
	t.Run("Should allow passive input only on the local desktop read stream", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s := testInputStream(t, AttachRead, &mediaPage{})
		s.viewer.actor.IsOperator = true
		s.tab.owner = s.viewer.actor
		c := s.tab.control
		defer c.Close()
		c.bindPage(s.tab)
		c.page.desktopClient = "desk"
		s.window.Pause(true)
		show := []byte(`{"type":"on_screen","client_id":"desk","on_screen":true,"focused":true}`)
		wheel := []byte(`{"type":"passive_action","action":"wheel","deltaY":10}`)
		s.viewer.actor.IsOperator = false
		requireCode(t, s.Handle(ctx, show), ErrorCodePermissionDenied)
		s.viewer.actor.IsOperator = true
		requireOK(t, s.Handle(ctx, show))
		requireOK(t, s.Handle(ctx, wheel))
		requireCode(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)), ErrorCodePermissionDenied)
		requireCode(t, s.Handle(ctx, []byte(`{"type":"wheel","deltaY":10}`)), ErrorCodePermissionDenied)
		requireOK(t, c.desktopGesture(DesktopActivity{ClientID: "desk", GestureID: "click"}))
		if c.effect(effectCopy, nil) == nil || c.Observe().Owner != Unclaimed {
			t.Fatal("A passive action lost the gesture or took control.")
		}
		operator := s.viewer.actor
		operator.ID = operatorGroup
		requireOK(t, c.Take(ctx, operator))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"desk","on_screen":false}`)))
		if c.Observe().Owner != Unclaimed {
			t.Fatal("The hidden desktop kept control.")
		}
		requireCode(t, s.Handle(ctx, wheel), ErrorCodePermissionDenied)
		requireOK(t, s.Handle(ctx, show))
		requireOK(t, c.Take(ctx, operator))
		requireOK(t, s.viewer.Disconnect(ctx))
		if c.Observe().Owner != Unclaimed || c.sleepHeld() {
			t.Fatal("The disconnected desktop kept control or visibility.")
		}
	})
	t.Run("Should allow only the operator in control to scroll and zoom during sign-in", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, agent, operator, _ := loginService(t)
		view, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, operator, view.TabID)
		requireOK(t, err)
		receipt := LoginReceipt{ID: "sign-in", Requester: agent}
		requireOK(t, tab.pinLogin(ctx, receipt))
		before := tab.control.Observe()
		stream := func(a Actor) *Stream {
			w := wire.NewFrameWindow(nil)
			v := &Viewer{hub: tab.hub, mode: AttachOperate, actor: a, window: w}
			return &Stream{tab: tab, viewer: v, window: w}
		}
		owner := stream(operator)
		operator.ID = "other"
		other := stream(operator)
		for _, msg := range []string{
			`{"type":"wheel","deltaY":10}`,
			`{"type":"passive_action","action":"wheel","deltaY":20}`,
			`{"type":"passive_action","action":"zoom","zoom":1.2}`,
		} {
			requireCode(t, other.Handle(ctx, []byte(msg)), ErrorCodePermissionDenied)
			requireOK(t, owner.Handle(ctx, []byte(msg)))
		}
		for _, msg := range []string{
			`{"type":"passive_action","action":"copy"}`,
			`{"type":"passive_action","action":"find","query":"private"}`,
		} {
			requireCode(t, owner.Handle(ctx, []byte(msg)), ErrorCodePermissionDenied)
		}
		if tab.control.Observe() != before || tab.snapshot().Zoom != 1.2 {
			t.Fatal("The passive action changed control or failed to set the zoom.")
		}
		requireOK(t, tab.finishLogin(ctx, "sign-in"))
	})
	t.Run("Should perform passive actions in either runtime without changing the agent epoch", func(t *testing.T) {
		t.Parallel()
		for _, runtime := range []RuntimeKind{RuntimeDesktop, RuntimeHeadless} {
			t.Run(string(runtime), func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				m, agent, operator, _ := loginService(t)
				page := &findTestPage{replies: []FindResult{{Count: 2, ActiveIndex: 1}}}
				m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) {
					return mockPage{
						PageDriver: page,
						call: func(ctx context.Context, sid string, epoch uint64, method string, in, out any) error {
							if method == cdpEvaluate {
								switch in.(map[string]any)[fieldExpression] {
								case focusedChildFrame:
									return json.Unmarshal([]byte(`{"result":{"subtype":"null"}}`), out)
								case selectedText:
									return json.Unmarshal([]byte(`{"result":{"value":"text"}}`), out)
								}
							}
							return page.Call(ctx, sid, epoch, method, in, out)
						},
					}, nil
				}
				tab, err := m.Open(ctx, operator, OpenRequest{})
				requireOK(t, err)
				live, err := m.lookup(ctx, operator, tab.TabID)
				requireOK(t, err)
				live.mu.Lock()
				live.info.Runtime = runtime
				live.mu.Unlock()
				mode := AttachOperate
				if runtime == RuntimeDesktop {
					mode = AttachRead
					live.control.mu.Lock()
					live.control.page.desktopClient = "test"
					live.control.mu.Unlock()
				}
				requireOK(t, live.control.Take(ctx, agent))
				before := live.control.Observe()
				window := wire.NewFrameWindow(nil)
				ticket, err := m.MintAttachTicket(
					ctx,
					operator,
					AttachBinding{operator.ProfileID, operator.WorkspaceID, tab.TabID, mode},
				)
				requireOK(t, err)
				viewer, err := live.hub.Attach(ticket.Token, mode, window)
				requireOK(t, err)
				stream := &Stream{tab: live, viewer: viewer, window: window}
				if runtime == RuntimeDesktop {
					requireOK(t, stream.Handle(ctx, []byte(`{"type":"pause"}`)))
					if !window.Paused() {
						t.Fatal("The desktop read stream did not pause.")
					}
				}
				for _, raw := range []string{
					`{"type":"on_screen","client_id":"test","on_screen":true,"focused":true}`,
					`{"type":"passive_action","action":"find","query":"text"}`,
					`{"type":"passive_action","action":"zoom","zoom":1.2}`,
					`{"type":"passive_action","action":"copy"}`,
					`{"type":"passive_action","action":"wheel","deltaY":10}`,
				} {
					requireOK(t, stream.Handle(ctx, []byte(raw)))
					if live.control.Observe() != before {
						t.Fatalf("Control changed after %s", raw)
					}
				}
				messages, err := window.Flush(time.Now())
				requireOK(t, err)
				var found, copied bool
				for _, msg := range messages {
					var event struct {
						Type, Text string
						Count      int
					}
					requireOK(t, json.Unmarshal(msg.Data, &event))
					found = found || event.Type == "find_result" && event.Count == 2
					copied = copied || event.Type == clipboardEvent && event.Text == "text"
				}
				if !found || !copied || live.snapshot().Zoom != 1.2 {
					t.Fatalf("Find = %t, copy = %t, zoom = %f", found, copied, live.snapshot().Zoom)
				}
				if runtime == RuntimeDesktop {
					hide := []byte(`{"type":"on_screen","client_id":"test","on_screen":false}`)
					requireOK(t, stream.Handle(ctx, hide))
					copyText := []byte(`{"type":"passive_action","action":"copy"}`)
					requireCode(t, stream.Handle(ctx, copyText), ErrorCodePermissionDenied)
				}
			})
		}
	})
	t.Run("Should bound alternating wheel steps during a held agent action", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			delivered := 0
			s := testInputStream(
				t,
				AttachOperate,
				mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
					if method == cdpDispatchMouseEvent {
						delivered++
					}
					return nil
				}},
			)
			s.viewer.stream = s
			c := s.tab.control
			defer c.Close()
			a := agent
			a.ProfileID, a.WorkspaceID = s.viewer.actor.ProfileID, s.viewer.actor.WorkspaceID
			release := make(chan struct{})
			done := make(chan error, 1)
			go func() { done <- c.Mutate(ctx, a, func(context.Context, uint64) error { <-release; return nil }) }()
			synctest.Wait()
			for i := range 300 {
				step := `{"type":"wheel","deltaY":100}`
				if i%2 != 0 {
					step = `{"type":"wheel","deltaY":-40}`
				}
				requireOK(t, s.Handle(ctx, []byte(step)))
				c.mu.Lock()
				waiting := len(c.queue) - 1
				c.mu.Unlock()
				if waiting > MaxWaitingInputs {
					t.Fatalf("Waiting events = %d", waiting)
				}
				if i == MaxWaitingInputs {
					synctest.Wait()
				}
			}
			synctest.Wait()
			if delivered != 0 || c.Observe().Owner != a.OwnerKey() {
				t.Fatal("Overflow interrupted the agent.")
			}
			close(release)
			requireOK(t, <-done)
			synctest.Wait()
			if delivered != 300-MaxWaitingInputs-1 {
				t.Fatalf("Wheel events after overflow = %d", delivered)
			}
		})
	})
	t.Run("Should merge wheel steps between two agent actions", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var order []int
			ctx := t.Context()
			s := testInputStream(
				t,
				AttachOperate,
				mockPage{call: func(_ context.Context, _ string, _ uint64, _ string, params, _ any) error {
					order = append(order, int(params.(map[string]any)["deltaY"].(float64)))
					return nil
				}},
			)
			c := s.tab.control
			defer c.Close()
			a := agent
			a.ProfileID, a.WorkspaceID = s.viewer.actor.ProfileID, s.viewer.actor.WorkspaceID
			start := make(chan struct{})
			done := make(chan error, 2)
			for i := 1; i <= 2; i++ {
				go func() {
					done <- c.Mutate(ctx, a, func(context.Context, uint64) error {
						order = append(order, i)
						if i == 1 {
							<-start
						}
						return nil
					})
				}()
				synctest.Wait()
			}
			before := c.Observe()
			for range 3 {
				requireOK(t, s.Handle(ctx, []byte(`{"type":"passive_action","action":"wheel","deltaY":5}`)))
			}
			missing := []byte(`{"type":"wheel","deltaY":7,"modifiers":1,"generation":2}`)
			requireCode(t, s.Handle(ctx, missing), ErrorCodePermissionDenied)
			for _, step := range []string{
				`{"type":"wheel","deltaY":6,"modifiers":1}`,
				`{"type":"wheel","deltaY":7,"modifiers":1,"revision":0,"generation":0}`,
				`{"type":"wheel","deltaY":8}`,
				`{"type":"wheel","deltaY":9,"buttons":1}`,
				`{"type":"wheel","deltaY":100,"modifiers":2}`,
				`{"type":"wheel","deltaY":-40,"modifiers":2}`,
			} {
				requireOK(t, s.Handle(ctx, []byte(step)))
			}
			close(start)
			requireOK(t, <-done)
			requireOK(t, <-done)
			if !slices.Equal(order, []int{1, 15, 6, 7, 8, 9, 100, -40, 2}) || before != c.Observe() {
				t.Fatalf("Action order = %v, state = %+v", order, c.Observe())
			}
			reader := testInputStream(t, AttachRead, mockPage{})
			for _, action := range []string{"wheel", "copy", "zoom", "find"} {
				requireCode(
					t,
					reader.Handle(ctx, []byte(`{"type":"passive_action","action":"`+action+`"}`)),
					ErrorCodePermissionDenied,
				)
			}
		})
	})
	t.Run("Should interrupt an idle network wait on close without waiting for another poll", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			m := NewService(&ServiceConfig{})
			a, owner := agent, human
			a.ProfileID, a.WorkspaceID = "p", "ws"
			owner.ProfileID, owner.WorkspaceID = a.ProfileID, a.WorkspaceID
			tab := m.newLiveTab(a, "tab", OpenRequest{BrowserProfile: profileIncognito})
			tab.ready, tab.opening = true, false
			tab.control = NewSessionControl(fenceDriver{})
			tab.requests["pending"] = pendingRequest{}
			m.tabs[tab.id] = tab
			req := WaitRequest{NetworkIdle: true, TimeoutMS: 500}
			_, err := m.Wait(ctx, a, tab.id, req)
			requireCode(t, err, ErrorCodeTimeout)
			done := make(chan error, 1)
			wait := func(call context.Context) {
				_, err := m.Wait(call, a, tab.id, req)
				done <- err
			}
			call, cancel := context.WithCancel(ctx)
			defer cancel()
			go wait(call)
			synctest.Wait()
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("Canceled wait = %v", err)
			}
			go wait(ctx)
			synctest.Wait()
			start := time.Now()
			requireOK(t, m.Close(ctx, owner, tab.id))
			err = <-done
			if time.Since(start) != 0 {
				t.Fatal("The wait needed another poll after close.")
			}
			_, next := m.Get(ctx, a, tab.id)
			requireCloseReason(t, err, CloseByUser)
			requireCloseReason(t, next, CloseByUser)
			if err.Error() != next.Error() {
				t.Fatalf("Private wait = %v, next call = %v", err, next)
			}
			m.cleanup.Wait()
		})
	})
	t.Run("Should report the operator close before viewer cleanup can release control", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			m := NewService(&ServiceConfig{})
			a, owner := agent, human
			a.ProfileID, a.WorkspaceID = "p", "ws"
			owner.ProfileID, owner.WorkspaceID = a.ProfileID, a.WorkspaceID
			tab := m.newLiveTab(a, "tab", OpenRequest{BrowserProfile: profileIncognito})
			tab.ready, tab.opening = true, false
			tab.control = NewSessionControl(fenceDriver{})
			tab.control.bindPage(tab)
			tab.hub = tab.newHub()
			m.tabs[tab.id] = tab
			ticket, err := m.MintAttachTicket(
				ctx,
				owner,
				AttachBinding{a.ProfileID, a.WorkspaceID, tab.id, AttachOperate},
			)
			requireOK(t, err)
			_, err = tab.hub.Attach(ticket.Token, AttachOperate, wire.NewFrameWindow(nil))
			requireOK(t, err)
			requireOK(t, tab.control.Take(ctx, owner))
			// Let the waiter run after Disconnect signals a release and before control.Close.
			tab.control.setOnTransfer(func(context.Context, uint64) { synctest.Wait() })
			done := make(chan error, 1)
			go func() {
				_, err := m.Wait(ctx, a, tab.id, WaitRequest{ControlAvailable: true})
				done <- err
			}()
			synctest.Wait()
			requireOK(t, m.Close(ctx, owner, tab.id))
			requireCloseReason(t, <-done, CloseByUser)
			m.cleanup.Wait()
		})
	})
	t.Run("Should notify both waiters on release and return the close reason or timeout", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			c := NewSessionControl(fenceDriver{})
			a := agent
			a.ProfileID, a.WorkspaceID = "p", "ws"
			owner := human
			owner.ProfileID, owner.WorkspaceID = a.ProfileID, a.WorkspaceID
			tab := &liveTab{id: "tab", owner: owner, ready: true, control: c}
			m := &Manager{tabs: map[string]*liveTab{"tab": tab}}
			requireOK(t, c.Take(ctx, owner))
			request := WaitRequest{ControlAvailable: true, TimeoutMS: 500}
			result, err := m.Wait(ctx, a, tab.id, request)
			requireOK(t, err)
			if result.Matched || result.ElapsedMS != 500 || result.Condition != "control_available" {
				t.Fatal(result)
			}
			_, err = m.Wait(ctx, a, tab.id, WaitRequest{ControlAvailable: true, Selector: "body"})
			requireCode(t, err, ErrorCodeInvalidRequest)
			done := make(chan error, 2)
			wait := func() {
				r, err := m.Wait(ctx, a, tab.id, request)
				if err == nil && !r.Matched {
					err = errors.New("wait timed out")
				}
				done <- err
			}
			go wait()
			go wait()
			synctest.Wait()
			requireOK(t, c.Release(ctx, owner))
			requireOK(t, <-done)
			requireOK(t, <-done)
			if c.Observe().Owner != Unclaimed {
				t.Fatal("A waiter took control.")
			}
			requireOK(t, c.Take(ctx, owner))
			go wait()
			synctest.Wait()
			m.mu.Lock()
			m.rememberCloseLocked(owner, tab.id, CloseByUser)
			delete(m.tabs, tab.id)
			m.mu.Unlock()
			c.Close()
			err = <-done
			detail, ok := errors.AsType[*Error](err)
			if !ok || detail.Code != ErrorCodeTabNotFound || detail.Reason != CloseByUser {
				t.Fatalf("Close error = %v", err)
			}
		})
	})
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
		requireCode(t, live.control.takeInput(ctx, operator, nil), ErrorCodePermissionDenied)
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlTake)
		requireOK(t, err)
		second := operator
		second.ID = "other"
		view, err := m.Get(ctx, second, tab.TabID)
		requireOK(t, err)
		if view.Viewer.CanDrive || view.Viewer.Driving {
			t.Fatal("Direct input can displace another operator.")
		}
		requireCode(t, live.control.takeInput(ctx, second, nil), ErrorCodePermissionDenied)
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
			press,
			[]byte(`{"type":"key","action":"keyDown","key":"a"}`), []byte(`{"type":"text","text":"a"}`),
		} {
			requireCode(t, stream.Handle(ctx, input), ErrorCodePermissionDenied)
		}
		if after := control.Observe(); after.Owner != before.Owner || after.Epoch != before.Epoch || calls != 0 {
			t.Fatalf("Operator input changed agent control = %+v, calls = %d", after, calls)
		}
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"wheel","deltaY":1}`)))
		if calls != 1 || control.Observe() != before {
			t.Fatal("A wheel step interrupted automation.")
		}
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(t, stream.Handle(ctx, press))
		if calls != 2 || control.Observe().Owner != stream.viewer.actor.OwnerKey() {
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
	for _, tc := range []struct {
		name  string
		early bool
	}{
		{name: "Should retain a desktop acknowledgment before the transfer records its timeout", early: true},
		{name: "Should resume operator control after a late desktop acknowledgment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				tab := &liveTab{id: "tab", ready: true}
				tab.manager = &Manager{tabs: map[string]*liveTab{tab.id: tab}}
				ack := func(epoch uint64) error {
					return tab.notifyDesktop(ctx, "fence_drained", false, epoch, "")
				}
				var takeover uint64
				c := NewSessionControl(fenceDriver{fence: func(drain context.Context, epoch uint64) error {
					if epoch != takeover {
						return nil
					}
					<-drain.Done()
					if tc.early {
						requireOK(t, ack(epoch))
						if !tab.control.Observe().Draining {
							t.Fatal("The acknowledgment admitted input before the fence returned.")
						}
					}
					return drain.Err()
				}})
				defer c.Close()
				tab.control = c
				tab.hub = NewStreamHub("", "", tab.id, NewAttachTickets(), c)
				c.bindPage(tab)
				requireOK(t, c.Take(ctx, agent))
				takeover = c.Observe().Epoch + 1
				requireCode(t, c.Take(ctx, human), ErrorCodeControlLost)
				if !tc.early {
					requireOK(t, ack(takeover-1))
					time.Sleep(defaultHumanTimeout)
					if !c.Observe().Draining {
						t.Fatal("The gate opened without a matching acknowledgment.")
					}
					requireOK(t, ack(takeover))
				}
				time.Sleep(defaultHumanTimeout - time.Second)
				synctest.Wait()
				if state := c.Observe(); state.Draining || state.Owner != human.OwnerKey() || state.Epoch != takeover {
					t.Fatal(state)
				}
				requireOK(t, ack(takeover))
				time.Sleep(time.Second)
				synctest.Wait()
				if state := c.Observe(); state.Draining || state.Owner != Unclaimed {
					t.Fatal(state)
				}
			})
		})
	}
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
	t.Run("Should release app, extension and system control after the last mutation becomes idle", func(t *testing.T) {
		t.Parallel()
		for _, owner := range []Actor{
			{Kind: ActorApp, ID: "viewer", AppAllowed: true},
			{Kind: ActorExtension, ID: "docs"},
			{Kind: ActorSystem, ID: daemonID},
		} {
			t.Run(string(owner.Kind), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := NewSessionControl(fenceDriver{})
					defer c.Close()
					requireOK(t, c.Mutate(t.Context(), owner, func(context.Context, uint64) error {
						time.Sleep(AgentIdleTimeout)
						return nil
					}))
					time.Sleep(AgentIdleTimeout - time.Second)
					if c.Observe().Owner != owner.OwnerKey() || !c.busyForSleep() {
						t.Fatal(c.Observe())
					}
					time.Sleep(time.Second)
					synctest.Wait()
					if c.Observe().Owner != Unclaimed || c.busyForSleep() {
						t.Fatal(c.Observe())
					}
				})
			})
		}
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
