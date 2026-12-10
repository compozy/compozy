package cmdpalette

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const (
	liveTestRevision     = "vr_3"
	liveTestNextRevision = "vr_4"
	liveTestExtension    = "notes"
	liveTestView         = "issue"
	liveTestWorkspace    = "workspace-a"
	liveTestSession      = "sess_a"
	liveTestBlock        = "cb_1"
	liveTestCloseReason  = "test"
)

type transcriptProgramStub struct {
	*viewProgramProviderStub
}

func (s transcriptProgramStub) OpenProgram(
	ctx context.Context, extension string, request ViewOpenRequest,
) (ViewFrame, uint64, error) {
	frame, generation, err := s.viewProgramProviderStub.OpenProgram(ctx, extension, request)
	if request.Surface == ViewSurfaceTranscript {
		frame.Payload = nil
		frame.Block = &transcriptblock.Block{
			Block: transcriptblock.Version,
			Root: transcriptblock.Node{
				Type:  transcriptblock.NodeText,
				Props: json.RawMessage(`{"content":"current"}`),
			},
		}
	}
	return frame, generation, err
}

func openTranscriptProgram(t *testing.T, s *Service, owner ViewSessionOwner) ViewSessionOpenResult {
	t.Helper()
	result, err := s.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: liveTestWorkspace, Surface: ViewSurfaceTranscript,
		View: liveTestView, Extension: liveTestExtension, Props: json.RawMessage("{}"), Owner: owner,
	})
	if err != nil {
		t.Fatal(err)
	}
	result.Token.Owner = owner
	return result
}

func TestTranscriptViewSession(t *testing.T) {
	t.Parallel()
	t.Run("Should resync redacted patches and resume incremental delivery from a clean base", func(t *testing.T) {
		t.Parallel()
		const secret = "Q8/C~z!9"
		t.Cleanup(redact.RegisterDynamicSecret(secret))
		service := testProgramViewService(t, nil, transcriptProgramStub{newViewProgramProviderStub()})
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		opened := openTranscriptProgram(t, service, owner)
		t.Cleanup(func() {
			if err := service.CloseSession(
				context.WithoutCancel(t.Context()),
				opened.Token,
				liveTestCloseReason,
			); err != nil {
				t.Error(err)
			}
		})
		_, stream, unsubscribe, _, err := service.SubscribeTranscriptFrames(t.Context(), opened.Token)
		if err != nil {
			t.Fatal(err)
		}
		defer unsubscribe()

		publisher := SessionToken{ViewSession: opened.Token.ViewSession, Extension: liveTestExtension}
		const path = "/root/props/content"
		secretText, err := json.Marshal(secret)
		if err != nil {
			t.Fatal(err)
		}
		setSecret := PatchOp{Op: viewPatchOpReplace, Path: path, Value: secretText}
		checkSecret := PatchOp{Op: viewPatchOpTest, Path: path, Value: secretText}
		setClean := PatchOp{Op: viewPatchOpReplace, Path: path, Value: json.RawMessage(`"clean"`)}
		from := opened.FirstFrame.Revision
		publish := func(to string, ops ...PatchOp) ViewFrame {
			t.Helper()
			if err := service.PublishFrame(t.Context(), publisher, ViewFrame{
				ViewSession: publisher.ViewSession, Revision: to,
				Patch: &ViewPatch{ViewID: liveTestView, From: from, To: to, Ops: ops},
			}); err != nil {
				t.Fatal(err)
			}
			from = to
			select {
			case frame := <-stream:
				if frame.Revision != to {
					t.Fatalf("broadcast revision = %s, want %s", frame.Revision, to)
				}
				return frame
			default:
				t.Fatalf("no frame broadcast for %s", to)
				return ViewFrame{}
			}
		}
		assertFull := func(frame ViewFrame, want string) {
			t.Helper()
			if frame.Patch != nil || frame.Block == nil ||
				string(frame.Block.Root.Props) != `{"content":"`+want+`"}` {
				t.Fatalf("revision %s did not broadcast the expected full block", frame.Revision)
			}
		}
		assertFull(publish("vr_redacted", setSecret), redact.Marker)
		assertFull(publish("vr_clean", checkSecret, setClean), "clean")
		assertFull(publish("vr_transient", setSecret, checkSecret, setClean), "clean")
		frame := publish(
			"vr_incremental",
			PatchOp{Op: viewPatchOpReplace, Path: path, Value: json.RawMessage(`"next"`)},
		)
		if frame.Block != nil || frame.Patch == nil || frame.Patch.From != "vr_transient" ||
			len(frame.Patch.Ops) != 1 || string(frame.Patch.Ops[0].Value) != `"next"` {
			t.Fatal("clean revision did not resume incremental delivery")
		}
		const columns = `"columns":[{"key":"password","kind":"number","label":"Password"},` +
			`{"key":"password_history","kind":"sparkline","label":"History"}]`
		const table = `{"type":"table","props":{` + columns +
			`,"rows":[{"cells":{"password":12345678,"password_history":[12345678]}}]}}`
		frame = publish("vr_numeric", PatchOp{
			Op: viewPatchOpReplace, Path: "/root", Value: json.RawMessage(table),
		})
		const wantTable = `{` + columns + `,"rows":[{"cells":{"password":"[REDACTED]","password_history":[]}}]}`
		if frame.Patch != nil || frame.Block == nil || frame.Block.Root.Type != transcriptblock.NodeTable ||
			string(frame.Block.Root.Props) != wantTable {
			t.Fatal("numeric password did not produce a full frame with the redacted table")
		}
	})

	t.Run("Should fence owners and preserve explicit and idle close tombstones [IT-031]", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		program := transcriptProgramStub{newViewProgramProviderStub()}
		clients := testProgramViewClients("client-a")
		service := testProgramViewService(t, clients, program, WithClock(clock.Now))
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		opened := openTranscriptProgram(t, service, owner)
		id := opened.Token.ViewSession
		service.viewSessionMu.Lock()
		actual := service.viewSessions[id].liveTokenHash
		service.viewSessionMu.Unlock()
		if actual != sha256.Sum256([]byte(opened.Token.LiveToken)) {
			t.Fatal("live control token hash does not match")
		}
		if err := service.CloseClientSessions(t.Context(), testProfileLens, liveTestWorkspace, "client-a"); err != nil {
			t.Fatal(err)
		}
		assertLiveOwnerBoundary(t, service, &opened)
		explicit := openTranscriptProgram(t, service, owner)
		if err := service.CloseSession(t.Context(), explicit.Token, "closed"); err != nil {
			t.Fatal(err)
		}
		assertLiveClosed(t, service, explicit.Token)
		clock.Advance(liveViewIdle)
		assertLiveClosed(t, service, opened.Token)
		program.mu.Lock()
		idleReason := program.closes[len(program.closes)-1].Reason
		program.mu.Unlock()
		if idleReason != liveIdleReason {
			t.Fatalf("close reason = %q, want %q", idleReason, liveIdleReason)
		}
		clock.Advance(liveTombstoneTTL)
		assertLiveRequestError(t, service, opened.Token, ErrLiveViewNotFound)
	})

	t.Run("Should cap concurrent live sessions per agent session [IT-031]", func(t *testing.T) {
		t.Parallel()
		service := testProgramViewService(t, nil, transcriptProgramStub{newViewProgramProviderStub()})
		t.Cleanup(func() {
			if err := service.CloseTranscriptViews(context.WithoutCancel(t.Context()), ""); err != nil {
				t.Error(err)
			}
		})
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		for range liveViewsPerSession {
			openTranscriptProgram(t, service, owner)
		}
		_, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
			ProfileLens: testProfileLens, Workspace: liveTestWorkspace, Surface: ViewSurfaceTranscript,
			View: liveTestView, Extension: liveTestExtension, Owner: owner,
		})
		if !errors.Is(err, ErrLiveViewLimit) {
			t.Fatalf("live session above cap returned %v", err)
		}
		owner.SessionID = "sess_b"
		openTranscriptProgram(t, service, owner)
	})

	t.Run("Should report busy and close the stream after consecutive missed handler budgets", func(t *testing.T) {
		t.Parallel()
		program := transcriptProgramStub{newViewProgramProviderStub()}
		service := testProgramViewService(t, nil, program)
		service.viewAckBudget = time.Minute
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		opened := openTranscriptProgram(t, service, owner)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		_, stream, unsubscribe, closeReason, err := service.SubscribeTranscriptFrames(ctx, opened.Token)
		if err != nil {
			t.Fatal(err)
		}
		defer unsubscribe()
		service.viewSessionMu.Lock()
		v := service.viewSessions[opened.Token.ViewSession]
		service.viewSessionMu.Unlock()

		for seq := int64(1); seq <= viewSessionCircuitMisses; seq++ {
			event := ViewEvent{Handler: "h_action", Seq: seq, Revision: opened.FirstFrame.Revision}
			if err := service.AdmitEvent(ctx, opened.Token, event); err != nil {
				t.Fatal(err)
			}
			event.Seq++
			if err := service.AdmitEvent(ctx, opened.Token, event); !errors.Is(err, ErrViewBusy) {
				t.Fatalf("second pending transcript event = %v", err)
			}
			select {
			case pending := <-program.events:
				service.missViewEvent(v, pending.event.Generation)
			case <-ctx.Done():
				t.Fatal("handler was not dispatched")
			}
		}
		select {
		case _, open := <-stream:
			if open || closeReason() != liveCircuitReason {
				t.Fatalf("live circuit stream still open or wrong closure reason: %q", closeReason())
			}
		case <-ctx.Done():
			t.Fatal("live circuit did not close the stream")
		}
	})

	t.Run("Should preserve the accepted block when new frames fail validation [IT-028]", func(t *testing.T) {
		t.Parallel()
		service := testProgramViewService(t, nil, transcriptProgramStub{newViewProgramProviderStub()})
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		opened := openTranscriptProgram(t, service, owner)
		t.Cleanup(func() {
			if err := service.CloseSession(
				context.WithoutCancel(t.Context()),
				opened.Token,
				liveTestCloseReason,
			); err != nil {
				t.Error(err)
			}
		})
		id := opened.Token.ViewSession
		token := SessionToken{ViewSession: id, Extension: liveTestExtension}
		for _, build := range []func() ViewFrame{
			func() ViewFrame { return viewProgramFrame(id, liveTestRevision, 0, 0) },
			func() ViewFrame {
				return ViewFrame{
					ViewSession: id, Revision: liveTestRevision, Block: opened.FirstFrame.Block,
					Effects: []Effect{{ID: "effect", OpenApp: new(OpenAppEffect)}},
				}
			},
			func() ViewFrame {
				return ViewFrame{
					ViewSession: id, Revision: liveTestRevision, Block: opened.FirstFrame.Block,
					Effects: []Effect{{ID: "effect", PickFiles: new(PickFilesEffect)}},
				}
			},
			func() ViewFrame {
				return ViewFrame{
					ViewSession: id, Revision: liveTestRevision,
					Patch: &ViewPatch{
						ViewID: liveTestView, From: opened.FirstFrame.Revision, To: liveTestRevision,
						Ops: []PatchOp{{Op: viewPatchOpReplace, Path: "/root/type", Value: json.RawMessage(`"unknown"`)}},
					},
				}
			},
		} {
			frame := build()
			if err := service.PublishFrame(t.Context(), token, frame); err == nil {
				t.Errorf("invalid transcript frame accepted: %+v", frame)
			}
		}
		block, err := service.TranscriptFrameBlock(owner, id, opened.FirstFrame.Revision)
		if err != nil || string(block.Root.Props) != string(opened.FirstFrame.Block.Root.Props) {
			t.Fatalf("authority after rejected frames = %+v, %v", block, err)
		}
	})

	t.Run("Should treat an omitted surface as palette and reject blocks there [IT-014]", func(t *testing.T) {
		t.Parallel()
		service := testProgramViewService(t, testProgramViewClients("client-a"), newViewProgramProviderStub())
		opened, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
			ProfileLens: testProfileLens, Workspace: liveTestWorkspace, Client: "client-a", AttachmentToken: "token-a",
			View: "ext.notes.browser",
		})
		if err != nil || opened.FirstFrame.Payload == nil {
			t.Fatalf("palette open = %+v, %v", opened, err)
		}
		token := SessionToken{ViewSession: opened.Token.ViewSession, Extension: liveTestExtension}
		if err := service.PublishFrame(t.Context(), token, ViewFrame{
			ViewSession: token.ViewSession, Revision: liveTestNextRevision, Block: new(transcriptblock.Block),
		}); err == nil {
			t.Fatal("palette view accepted a transcript block")
		}
		token = opened.Token
		token.Owner = ViewSessionOwner{
			Kind:      ViewOwnerTranscriptBlock,
			SessionID: liveTestSession,
			BlockID:   liveTestBlock,
		}
		assertLiveRequestError(t, service, token, ErrLiveViewNotFound)
	})

	t.Run("Should publish the same normalized table to subscribers and replays [IT-028]", func(t *testing.T) {
		t.Parallel()
		service := testProgramViewService(t, nil, transcriptProgramStub{newViewProgramProviderStub()})
		owner := ViewSessionOwner{Kind: ViewOwnerTranscriptBlock, SessionID: liveTestSession, BlockID: liveTestBlock}
		opened := openTranscriptProgram(t, service, owner)
		t.Cleanup(func() {
			if err := service.CloseSession(
				context.WithoutCancel(t.Context()),
				opened.Token,
				liveTestCloseReason,
			); err != nil {
				t.Error(err)
			}
		})
		_, stream, unsubscribe, _, err := service.SubscribeTranscriptFrames(t.Context(), opened.Token)
		if err != nil {
			t.Fatal(err)
		}
		defer unsubscribe()

		id := opened.Token.ViewSession
		publisher := SessionToken{ViewSession: id, Extension: liveTestExtension}
		const row = `{"cells":{"status":"Open"}}`
		rows := strings.TrimSuffix(strings.Repeat(row+",", 100), ",")
		block := transcriptblock.Block{Block: transcriptblock.Version, Root: transcriptblock.Node{
			Type:  transcriptblock.NodeTable,
			Props: json.RawMessage(`{"columns":[{"key":"status","label":"Status"}],"rows":[` + rows + `]}`),
		}}
		if err := service.PublishFrame(t.Context(), publisher, ViewFrame{
			ViewSession: id, Revision: liveTestRevision, Block: &block,
		}); err != nil {
			t.Fatal(err)
		}
		if err := service.PublishFrame(t.Context(), publisher, ViewFrame{
			ViewSession: id, Revision: liveTestNextRevision,
			Patch: &ViewPatch{
				ViewID: liveTestView, From: liveTestRevision, To: liveTestNextRevision,
				Ops: []PatchOp{{Op: viewPatchOpAdd, Path: "/root/props/rows/-", Value: json.RawMessage(row)}},
			},
		}); err != nil {
			t.Fatal(err)
		}
		// Both publishes fan out synchronously to the buffered subscriber.
		if len(stream) != 2 {
			t.Fatalf("stream has %d frames, want 2", len(stream))
		}
		<-stream
		broadcast := <-stream
		replay, _, stopReplay, _, err := service.SubscribeTranscriptFrames(t.Context(), opened.Token)
		if err != nil {
			t.Fatal(err)
		}
		defer stopReplay()
		stored, err := service.TranscriptFrameBlock(owner, id, liveTestNextRevision)
		if err != nil {
			t.Fatal(err)
		}
		if broadcast.Revision != liveTestNextRevision || replay.Revision != broadcast.Revision ||
			broadcast.Patch != nil || broadcast.Block == nil || replay.Block == nil ||
			!bytes.Equal(broadcast.Block.Root.Props, stored.Root.Props) ||
			!bytes.Equal(broadcast.Block.Root.Props, replay.Block.Root.Props) {
			t.Fatalf("broadcast, replay, and authority differ at %s", liveTestNextRevision)
		}
		var props struct {
			Rows     []json.RawMessage `json:"rows"`
			Overflow int               `json:"overflow"`
		}
		if err := json.Unmarshal(broadcast.Block.Root.Props, &props); err != nil {
			t.Fatal(err)
		}
		if len(props.Rows) != 100 || props.Overflow != 1 {
			t.Fatalf("normalized table has %d rows and overflow %d", len(props.Rows), props.Overflow)
		}
	})
}

func assertLiveOwnerBoundary(t *testing.T, s *Service, opened *ViewSessionOpenResult) {
	t.Helper()
	token := opened.Token
	foreign := token
	foreign.Owner.SessionID = "sess_b"
	assertLiveRequestError(t, s, foreign, ErrLiveViewNotFound)
	foreign = token
	foreign.Owner.BlockID = "cb_2"
	assertLiveRequestError(t, s, foreign, ErrLiveViewNotFound)
	rejected := token
	rejected.LiveToken = "wrong"
	rejected.StreamToken = "wrong"
	assertLiveRequestError(t, s, rejected, ErrViewSessionForbidden)

	palette := token
	palette.Owner = ViewSessionOwner{}
	if _, _, _, err := s.SubscribeSessionFrames(t.Context(), palette); !errors.Is(err, ErrViewSessionForbidden) {
		t.Errorf("palette stream with transcript owner = %v", err)
	}
	if err := s.AdmitEvent(t.Context(), palette, ViewEvent{}); !errors.Is(err, ErrViewSessionForbidden) {
		t.Errorf("palette event with transcript owner = %v", err)
	}
	if err := s.CloseSession(t.Context(), palette, "palette_dismissed"); !errors.Is(err, ErrViewSessionForbidden) {
		t.Errorf("palette close with transcript owner = %v", err)
	}
}

func assertLiveClosed(t *testing.T, s *Service, token SessionToken) {
	t.Helper()
	if err := s.CloseSession(t.Context(), token, "repeated"); err != nil {
		t.Fatalf("repeat live close: %v", err)
	}
	if _, _, _, _, err := s.SubscribeTranscriptFrames(t.Context(), token); !errors.Is(err, ErrViewSessionGone) {
		t.Errorf("closed transcript stream = %v", err)
	}
	if err := s.AdmitEvent(t.Context(), token, ViewEvent{}); !errors.Is(err, ErrViewSessionGone) {
		t.Errorf("closed transcript event = %v", err)
	}
	wrongOwner := token
	wrongOwner.Owner.BlockID = "cb_2"
	assertLiveRequestError(t, s, wrongOwner, ErrLiveViewNotFound)
	wrongOwner.Owner.BlockID, wrongOwner.Owner.SessionID = token.Owner.BlockID, "sess_b"
	assertLiveRequestError(t, s, wrongOwner, ErrLiveViewNotFound)
	token.LiveToken, token.StreamToken = "wrong", "wrong"
	assertLiveRequestError(t, s, token, ErrViewSessionForbidden)
}

func assertLiveRequestError(t *testing.T, s *Service, token SessionToken, want error) {
	t.Helper()
	if _, _, _, _, err := s.SubscribeTranscriptFrames(t.Context(), token); !errors.Is(err, want) {
		t.Errorf("transcript stream = %v, want %v", err, want)
	}
	if err := s.AdmitEvent(t.Context(), token, ViewEvent{}); !errors.Is(err, want) {
		t.Errorf("transcript event = %v, want %v", err, want)
	}
	if err := s.CloseSession(t.Context(), token, liveTestCloseReason); !errors.Is(err, want) {
		t.Errorf("transcript close = %v, want %v", err, want)
	}
}

// Previews, saved cards, and live frames leave the daemon, so they share one block redaction.
func TestRedactTranscriptBlock(t *testing.T) {
	t.Parallel()

	const secret = "sk-preview-4f9c2a7e1b3d5f60"
	t.Cleanup(redact.RegisterRequiredSecret(secret))
	secrets := redact.RegisteredSecretSnapshot()
	node := func(kind transcriptblock.NodeType, props string, children ...transcriptblock.Node) transcriptblock.Node {
		return transcriptblock.Node{Type: kind, Props: json.RawMessage(props), Children: children}
	}
	card := func(root transcriptblock.Node) transcriptblock.Block {
		return transcriptblock.Block{Block: transcriptblock.Version, Root: root}
	}

	t.Run("Should remove a bound secret and keep the block protocol", func(t *testing.T) {
		t.Parallel()
		input := card(node(
			transcriptblock.NodeCard,
			`{"title":"Deploy `+secret+`"}`,
			node(transcriptblock.NodeBadge, `{"label":"Ready","tone":"success"}`),
			node(transcriptblock.NodeText, `{"content":"token `+secret+`"}`),
		))
		safe, changed, err := RedactTranscriptBlock(input, secrets)
		if err != nil {
			t.Fatalf("RedactTranscriptBlock() error = %v", err)
		}
		wire, err := json.Marshal(safe)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if !changed || strings.Contains(string(wire), secret) {
			t.Fatalf("RedactTranscriptBlock() = %s, changed %v, want the secret removed", wire, changed)
		}
		badge := safe.Root.Children[0]
		if safe.Block != transcriptblock.Version || safe.Root.Type != transcriptblock.NodeCard ||
			badge.Type != transcriptblock.NodeBadge || !strings.Contains(string(badge.Props), `"tone":"success"`) {
			t.Fatalf("RedactTranscriptBlock() = %s, want version, node types, and tone kept", wire)
		}
	})

	t.Run("Should redact a bound secret that matches the children key without losing child nodes", func(t *testing.T) {
		t.Parallel()
		const keySecret = "children"
		t.Cleanup(redact.RegisterDynamicSecret(keySecret))
		const prefix = "Initial protected value: "
		input := card(node(transcriptblock.NodeCard, `{"title":"Live issue"}`,
			node(transcriptblock.NodeBadge, `{"label":"Ready","tone":"success"}`),
			node(transcriptblock.NodeText, `{"content":"`+prefix+keySecret+`"}`),
		))
		safe, changed, err := RedactTranscriptBlock(input, redact.RegisteredSecretSnapshot())
		if err != nil || !changed {
			t.Fatalf("RedactTranscriptBlock() changed = %v, error = %v, want a redacted block", changed, err)
		}
		children := safe.Root.Children
		if safe.Root.Type != transcriptblock.NodeCard || len(children) != 2 ||
			children[0].Type != transcriptblock.NodeBadge || children[1].Type != transcriptblock.NodeText {
			t.Fatalf("redacted block lost its card or child nodes: %+v", safe.Root)
		}
		want := `{"content":"` + prefix + redact.Marker + `"}`
		if got := string(children[1].Props); got != want {
			t.Fatalf("redacted text props = %s, want %s", got, want)
		}
	})

	t.Run("Should return a block without secrets unchanged", func(t *testing.T) {
		t.Parallel()
		input := card(node(transcriptblock.NodeCard, `{"title":"Issue"}`,
			node(transcriptblock.NodeText, `{"content":"ENG-42"}`)))
		safe, changed, err := RedactTranscriptBlock(input, secrets)
		if err != nil || changed || !reflect.DeepEqual(safe, input) {
			t.Fatalf(
				"RedactTranscriptBlock() = %#v, changed %v, error %v, want the input unchanged",
				safe,
				changed,
				err,
			)
		}
	})
}
