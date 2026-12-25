package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func (h *deriveHarness) switchSide(t *testing.T, side *Session, agent string) *Session {
	t.Helper()
	opts := h.continueOpts(side, "replace-"+side.ID)
	opts.ReplaceSource, opts.AgentName = true, agent
	result, err := h.manager.ContinueSession(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	tip, ok := h.manager.Get(result.ChildSessionID)
	if !ok {
		t.Fatal("missing successor")
	}
	sendDeriveChildPrompt(t, h, tip.ID, "Continue the investigation", "msg-"+tip.ID, "admit-"+tip.ID)
	waitForDeriveConsumption(t, h, tip.ID)
	return tip
}

func (h *deriveHarness) sideDelegate(t *testing.T, parent *Session) *Session {
	t.Helper()
	line := parent.Info().Lineage
	child, err := h.manager.Create(t.Context(), &CreateOpts{
		AgentName: "coder", Workspace: h.workspaceID, Name: "Child", Type: SessionTypeSpawned,
		Lineage: &store.SessionLineage{
			Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
			ParentSessionID: parent.ID, RootSessionID: line.RootSessionID, SpawnDepth: line.SpawnDepth + 1,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return child
}

func (h *deriveHarness) promote(t *testing.T, side *Session) PromoteSideResult {
	t.Helper()
	result, err := h.manager.PromoteSide(t.Context(), h.workspaceID, store.DefaultProfileID, side.ID)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (h *deriveHarness) checkPromotedMember(t *testing.T, member *Session, root, parent string, depth int) {
	t.Helper()
	info, err := h.manager.Status(t.Context(), member.ID)
	if err != nil {
		t.Fatal(err)
	}
	meta := readMeta(t, member.MetaPath())
	for _, line := range []*store.SessionLineage{info.Lineage, meta.Lineage} {
		if line == nil || line.RootSessionID != root || line.ParentSessionID != parent || line.SpawnDepth != depth {
			t.Fatalf("%s lineage = %+v, want root %q parent %q depth %d", member.ID, line, root, parent, depth)
		}
		if depth == 0 &&
			(line.Kind != store.LineageKindRoot || line.AutoStopOnParent || line.OriginAgentName != "" || line.OriginMessageID != "") {
			t.Fatalf("promoted root = %+v", line)
		}
	}
}

func (h *deriveHarness) checkPromotionEvent(t *testing.T, tip *Session) {
	t.Helper()
	events, err := h.manager.Events(t.Context(), tip.ID, store.EventQuery{Type: "session.side.promoted", Limit: 2})
	if err != nil || len(events) != 1 || events[0].ID != "side-promoted:"+tip.ID {
		t.Fatalf("promotion events = %+v, %v", events, err)
	}
}

// UT-010 and IT-005 exercise both durable boundaries independently.
func TestSidePromotionRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an adoption committed after promotion discovery", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main, parent := h.newDeriveSource(t), h.newDeriveSource(t)
		side := h.openSide(t, main, "adopt")
		h.promote(t, side)
		records, err := h.db.SessionSidePromotions(ctx, side.ID)
		if err != nil || len(records) != 1 {
			t.Fatalf("promotion = %+v, %v", records, err)
		}
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, side.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.repairPromotionMetadata(ctx, h.db, &records[0]); err != nil {
			t.Fatal(err)
		}
		h.checkPromotedMember(t, side, parent.ID, parent.ID, 1)
	})
	t.Run("Should defer a broken promotion and recover the other sessions", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		broken, healthy := h.openSide(t, main, "missing"), h.openSide(t, main, "healthy")
		if err := h.manager.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, side := range []*Session{broken, healthy} {
			chain, err := h.db.OwnedSideChain(t.Context(), h.workspaceID, side.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.db.PromoteSessionSideTx(
				t.Context(),
				chain,
				readMeta(t, side.MetaPath()).RuntimeGeneration,
			); err != nil {
				t.Fatal(err)
			}
		}
		path := broken.MetaPath()
		if err := os.Rename(path, path+".missing"); err != nil {
			t.Fatal(err)
		}
		h.restartManager(t)
		h.checkPromotionEvent(t, healthy)
		if err := os.Rename(path+".missing", path); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(t.Context(), broken.ID)
		if err != nil || isSideLineage(info.Lineage) {
			t.Fatalf("repaired = %+v, %v", info, err)
		}
		h.checkPromotionEvent(t, broken)
	})
	for _, switched := range []bool{false, true} {
		for _, metadata := range []bool{false, true} {
			t.Run(fmt.Sprintf("Should recover switched=%t metadata=%t", switched, metadata), func(t *testing.T) {
				ctx := t.Context()
				h := newDeriveHarness(t)
				outer, source := h.newDeriveSource(t), h.newDeriveSource(t)
				if _, err := h.manager.AdoptSession(ctx, h.workspaceID, source.ID, outer.ID); err != nil {
					t.Fatal(err)
				}
				first := h.openSide(t, source, "first")
				tip := first
				var previous []*Session
				if switched {
					middle := h.switchSide(t, first, "b")
					tip = h.switchSide(t, middle, "coder")
					previous = []*Session{first, middle}
				}
				child := h.sideDelegate(t, tip)
				grandchild := h.sideDelegate(t, child)
				if tip.Info().Lineage.SpawnDepth != 2 || grandchild.Info().Lineage.SpawnDepth != 4 {
					t.Fatal("invalid nested fixture")
				}
				if err := h.manager.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
				chain, err := h.db.OwnedSideChain(ctx, h.workspaceID, tip.ID)
				if err != nil {
					t.Fatal(err)
				}
				generation := readMeta(t, tip.MetaPath()).RuntimeGeneration
				if _, err := h.db.PromoteSessionSideTx(ctx, chain, generation); err != nil {
					t.Fatal(err)
				}
				records, err := h.db.SessionSidePromotions(ctx, "")
				if err != nil || len(records) != 1 || records[0].Members[0].ID != tip.ID {
					t.Fatalf("promoted receipts = %+v, %v", records, err)
				}
				if metadata {
					owner := readMeta(t, tip.MetaPath())
					owner.SidePromotion = records[0].Promotion.Clone()
					owner.Lineage = store.NormalizeSessionLineage(tip.ID, records[0].Members[0].Lineage)
					if err := store.WriteSessionMeta(tip.MetaPath(), &owner); err != nil {
						t.Fatal(err)
					}
				}
				h.restartManager(t)
				h.checkPromotionEvent(t, tip)
				if result := h.promote(t, tip); result.FormerParentSessionID != source.ID {
					t.Fatalf("retry = %+v", result)
				}
				h.checkPromotionEvent(t, tip)
				h.checkPromotedMember(t, tip, tip.ID, "", 0)
				h.checkPromotedMember(t, child, tip.ID, tip.ID, 1)
				h.checkPromotedMember(t, grandchild, tip.ID, child.ID, 2)
				for _, p := range previous {
					h.checkPromotedMember(t, p, tip.ID, tip.ID, 1)
				}
				p := readMeta(t, tip.MetaPath()).SidePromotion
				if p == nil || p.FormerParentSessionID != source.ID || p.GenerationAtPromotion != generation {
					t.Fatalf("promotion = %+v", p)
				}
			})
		}
	}
}

type sideActorCatalog struct {
	*globaldb.GlobalDB
	actor string
}

func (c *sideActorCatalog) SessionInstanceID(ctx context.Context, id string) (string, error) {
	if id == c.actor {
		return "inst-always", nil
	}
	return c.GlobalDB.SessionInstanceID(ctx, id)
}

// UT-011 and UT-012.
func TestSidePromotion(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse invalid targets and an always-on actor before mutation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "refuse")
		promote := func(ctx context.Context, id, profile string) error {
			_, err := h.manager.PromoteSide(ctx, h.workspaceID, profile, id)
			return err
		}
		if err := promote(ctx, main.ID, store.DefaultProfileID); !errors.Is(err, ErrNotSide) {
			t.Fatalf("root = %v", err)
		}
		if err := promote(ctx, side.ID, "another"); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("profile = %v", err)
		}
		actor := h.newDeriveSource(t)
		h.manager.sessionCatalog = &sideActorCatalog{GlobalDB: h.db, actor: actor.ID}
		err := promote(WithActingSession(ctx, actor.ID), side.ID, store.DefaultProfileID)
		if refusal, ok := errors.AsType[*ReparentError](err); !ok || refusal.Reason != ReparentRefusalOperatorRequired {
			t.Fatalf("actor = %v", err)
		}
		h.manager.sessionCatalog = h.db
		tip := h.switchSide(t, side, "b")
		if _, ok := errors.AsType[*store.SessionReplacedError](promote(ctx, side.ID, store.DefaultProfileID)); !ok {
			t.Fatal("replaced side was not refused")
		}
		if err := h.manager.Stop(ctx, tip.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(ctx, h.workspaceID, tip.ID); err != nil {
			t.Fatal(err)
		}
		if err := promote(ctx, tip.ID, store.DefaultProfileID); !errors.Is(err, ErrSessionArchived) {
			t.Fatalf("archive = %v", err)
		}
		if rows, err := h.db.SessionSidePromotions(ctx, ""); err != nil || len(rows) != 0 {
			t.Fatalf("unexpected receipts = %+v, %v", rows, err)
		}
	})
	t.Run("Should consume the notice on the first accepted turn only", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		denied := errors.New("refused by hook")
		hooks := &spyHookDispatcher{}
		hooks.dispatchInputPreSubmitFn = func(_ context.Context, payload hookspkg.InputPreSubmitPayload) (hookspkg.InputPreSubmitPayload, error) {
			if payload.Message == "deny" {
				return payload, denied
			}
			return payload, nil
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "notice")
		child := h.sideDelegate(t, side)
		events, cancel, err := h.manager.SubscribeSessionCatalogEvents(ctx, CatalogScope{
			ReadScope: store.ReadScope{ProfileID: side.ProfileID}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		result := h.promote(t, side)
		var former, root, delegate bool
		for range len(events) {
			event := <-events
			if event.Kind != CatalogEventUpserted {
				continue
			}
			former = former ||
				event.Name == CatalogEventNameSide && event.SessionID == main.ID && event.SideSessionID == side.ID
			root = root || event.Name == CatalogEventNameChanged && event.SessionID == side.ID
			delegate = delegate || event.Name == CatalogEventNameChanged && event.SessionID == child.ID
		}
		if !former || !root || !delegate {
			t.Fatalf("promotion events: former parent=%t, root=%t, delegate=%t", former, root, delegate)
		}
		if result.FormerParentSessionID != main.ID || result.Session.ID != side.ID {
			t.Fatalf("result = %+v", result)
		}
		h.checkPromotedMember(t, side, side.ID, "", 0)
		h.checkPromotedMember(t, child, side.ID, side.ID, 1)
		h.checkPromotionEvent(t, side)
		if _, err := h.manager.Prompt(ctx, side.ID, "deny"); !errors.Is(err, denied) {
			t.Fatalf("hook refusal = %v", err)
		}
		if notice := readMeta(
			t,
			side.MetaPath(),
		).SidePromotion; notice == nil ||
			notice.NoticeDeliveredGeneration != 0 {
			t.Fatalf("premature notice = %+v", notice)
		}
		h.promptSource(t, side.ID, "accept", "next")
		messages := h.promptMessages()
		first, second := messages[len(messages)-2], messages[len(messages)-1]
		if strings.Count(first, "<compozy_side_promoted>") != 1 || strings.Contains(second, "<compozy_side_promoted>") {
			t.Fatalf("messages = %q, %q", first, second)
		}
		notice := readMeta(t, side.MetaPath()).SidePromotion
		if notice.NoticeDeliveredGeneration == 0 || notice.NoticeDeliveredGeneration != notice.GenerationAtPromotion {
			t.Fatalf("notice = %+v", notice)
		}
		if err := h.manager.RequireGoalSupported(ctx, side.ID); err != nil {
			t.Fatal(err)
		}
		if availability := h.manager.WorktreeBindingAvailability(ctx, side.ID); !availability.Available {
			t.Fatalf("worktree binding = %+v", availability)
		}
		if _, err := h.manager.Pin(ctx, h.workspaceID, side.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.ForkSession(ctx, h.forkOpts(side, "fork-promoted")); err != nil {
			t.Fatal(err)
		}
		h.openSide(t, side, "new-side")
	})
}

type sideDiscoveryBarrier struct {
	*globaldb.GlobalDB
	entered, release chan struct{}
	armed            atomic.Bool
	promotion        bool
}

func (b *sideDiscoveryBarrier) pause(ctx context.Context) error {
	if !b.armed.CompareAndSwap(true, false) {
		return nil
	}
	close(b.entered)
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *sideDiscoveryBarrier) ListSessionSidesForLifecycle(
	ctx context.Context,
	ws, id string,
) ([]store.SessionInfo, error) {
	rows, err := b.GlobalDB.ListSessionSidesForLifecycle(ctx, ws, id)
	if err == nil && !b.promotion {
		err = b.pause(ctx)
	}
	return rows, err
}

func (b *sideDiscoveryBarrier) OwnedSideChain(ctx context.Context, ws, id string) (store.OwnedSideChain, error) {
	chain, err := b.GlobalDB.OwnedSideChain(ctx, ws, id)
	if err == nil && b.promotion {
		err = b.pause(ctx)
	}
	return chain, err
}

func (b *sideDiscoveryBarrier) run(t *testing.T, cancel context.CancelFunc, op func() error) (<-chan error, func()) {
	t.Helper()
	release := sync.OnceFunc(func() { close(b.release) })
	done := make(chan error, 1)
	t.Cleanup(func() { cancel(); release(); <-done })
	go func() { defer close(done); done <- op() }()
	return done, release
}

// IT-006 forces a stale discovery in either key order, without timing sleeps.
func TestSidePromotionRaces(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a promoted session detached during the archive pre-stop hook", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		barrier := &sideDiscoveryBarrier{entered: make(chan struct{}), release: make(chan struct{})}
		var tipID string
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(
				_ context.Context, payload hookspkg.SessionPreStopPayload,
			) (hookspkg.SessionPreStopPayload, error) {
				if barrier.armed.Load() && payload.SessionID == tipID {
					payload.SessionName = "Stale archive hook"
					return payload, barrier.pause(ctx)
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		parent := h.newDeriveSource(t)
		if err := h.manager.Stop(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		side := h.openSide(t, h.newDeriveSource(t), "detach-during-archive")
		tip := h.switchSide(t, h.switchSide(t, side, "b"), "coder")
		h.promote(t, tip)
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, tip.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		name := tip.Info().Name
		tipID = tip.ID
		barrier.armed.Store(true)
		done, release := barrier.run(t, cancel, func() error {
			tree, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, parent.ID, ArchiveTreeOptions{Stop: true})
			if err == nil && (tree.Root.ArchivedAt == nil || len(tree.Descendants) != 0) {
				err = fmt.Errorf("archive result = %+v, want only the parent", tree)
			}
			return err
		})
		awaitSideTestSignal(t, "archive pre-stop", barrier.entered)
		_, detachErr := h.manager.DetachSession(ctx, h.workspaceID, tip.ID)
		release()
		select {
		case err := <-done:
			if detachErr != nil {
				t.Fatal(detachErr)
			}
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		h.checkPromotedMember(t, tip, tip.ID, "", 0)
		info, err := h.manager.Status(ctx, tip.ID)
		if err != nil || info.State != StateActive || info.ArchivedAt != nil || info.Name != name {
			t.Fatalf("detached session = %+v, %v, want active with its original name", info, err)
		}
	})
	t.Run("Should exclude promotion through the side pre-stop hook during parent archive", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		if err := h.manager.Stop(t.Context(), main.ID); err != nil {
			t.Fatal(err)
		}
		side := h.openSide(t, main, "archive-stop")
		var called atomic.Bool
		h.manager.hooks = fullHookSet(&spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == side.ID {
					called.Store(true)
					for _, id := range []string{main.ID, side.ID} {
						_, release, err := h.manager.tryLockConversationOperation(t.Context(), id)
						if release != nil {
							release()
						}
						if !errors.Is(err, ErrPromptInProgress) {
							t.Errorf("promotion lock for %s during stop = %v", id, err)
						}
					}
				}
				return payload, nil
			},
		})
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, main.ID); err != nil {
			t.Fatal(err)
		}
		if !called.Load() {
			t.Fatal("archive skipped the side pre-stop hook")
		}
	})
	for _, reverse := range []bool{false, true} {
		for _, op := range []string{
			"delete", "tree", "stop", "request-stop", "delete-first", "tree-first", "archive", "archive-with-stop",
		} {
			t.Run(fmt.Sprintf("Should serialize %s reverse=%t", op, reverse), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				b := &sideDiscoveryBarrier{
					entered:   make(chan struct{}),
					release:   make(chan struct{}),
					promotion: strings.HasSuffix(op, "-first"),
				}
				var seq atomic.Int32
				h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
					b.GlobalDB = db
					return WithSessionCatalog(b)
				}, func(*globaldb.GlobalDB) Option {
					return WithSessionIDGenerator(func() (string, error) {
						n := seq.Add(1)
						if reverse {
							n = 100 - n
						}
						return fmt.Sprintf("sess-%03d", n), nil
					})
				})
				main := h.newDeriveSource(t)
				if op == "archive" {
					if err := h.manager.Stop(ctx, main.ID); err != nil {
						t.Fatal(err)
					}
				}
				side := h.openSide(t, main, "race")
				child := h.sideDelegate(t, side)
				if (main.ID > side.ID) != reverse {
					t.Fatalf("unexpected order %s, %s", main.ID, side.ID)
				}
				parent := func() error {
					switch op {
					case "archive":
						_, err := h.manager.Archive(ctx, h.workspaceID, main.ID)
						return err
					case "archive-with-stop":
						_, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, main.ID)
						return err
					case "stop":
						return h.manager.Stop(ctx, main.ID)
					case "request-stop":
						return h.manager.RequestStopWithCause(ctx, main.ID, CauseUserRequested, "")
					case "tree", "tree-first":
						_, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, main.ID)
						return err
					default:
						return h.manager.Delete(ctx, main.ID)
					}
				}
				promote := func() error {
					_, err := h.manager.PromoteSide(ctx, h.workspaceID, store.DefaultProfileID, side.ID)
					return err
				}
				paused, winner := parent, promote
				if b.promotion {
					paused, winner = winner, paused
				}
				b.armed.Store(true)
				done, release := b.run(t, cancel, paused)
				awaitSideTestSignal(t, "discovery", b.entered)
				err := winner()
				release()
				if err != nil {
					t.Fatal(err)
				}
				select {
				case err = <-done:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if b.promotion {
					if !errors.Is(err, ErrSessionNotFound) {
						t.Fatalf("promotion after deletion = %v", err)
					}
					for _, id := range []string{side.ID, child.ID} {
						if _, err := h.manager.Status(ctx, id); !errors.Is(err, ErrSessionNotFound) {
							t.Fatalf("orphan %s = %v", id, err)
						}
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{side.ID, child.ID} {
					if _, ok := h.manager.Get(id); !ok {
						t.Fatalf("lost promoted runtime %s", id)
					}
				}
			})
		}
	}
}
