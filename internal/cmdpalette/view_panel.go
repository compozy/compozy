package cmdpalette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/windowmanager"
)

// BoundPanelView supplies daemon-resolved context and validation to the shared transport.
type BoundPanelView struct {
	HostID    string
	Extension string
	Session   extensionprotocol.PanelSessionContext
	Host      extensionprotocol.PanelHostCapabilities
	Initial   func(context.Context) (*extensionprotocol.Panel, error)
	Accept    func(previous *extensionprotocol.Panel, frame ViewFrame) (*extensionprotocol.Panel, error)
	// Retain keeps a served action revision available while this is the view's current frame.
	Retain func(revision string) (release func())
}

func ApplyPanelPatch(tree *extensionprotocol.Panel, patch ViewPatch) (*extensionprotocol.Panel, error) {
	wire, err := json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	for i, op := range patch.Ops {
		document, err = applyPatchOperation(document, op)
		if err != nil {
			return nil, viewValidationError(fmt.Sprintf("ops[%d]", i), "%v", err)
		}
	}
	wire, err = json.Marshal(document)
	if err != nil {
		return nil, err
	}
	var result *extensionprotocol.Panel
	if err := json.Unmarshal(wire, &result); err != nil {
		return nil, err
	}
	return result, nil
}

const panelFrameInterval = time.Second / 10

func (session *viewSession) panelFrameDelayLocked(frame ViewFrame) time.Duration {
	if session.panel == nil || session.lastPanelFrame.IsZero() || resyncRecoveryFrame(session, frame) {
		return 0
	}
	return max(0, time.Until(session.lastPanelFrame.Add(panelFrameInterval)))
}

func waitForPanelFrame(ctx, sessionCtx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-sessionCtx.Done():
		return ErrViewSessionGone
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) acceptBoundPanelFrameLocked(session *viewSession, frame ViewFrame) error {
	if session.panel == nil {
		return nil
	}
	if frame.Patch != nil && frame.Patch.To != frame.Revision {
		return viewValidationError("patch.to", "must match the frame revision")
	}
	revision := fmt.Sprintf("r_%s_%d", session.id, session.frameNumber+1)
	panelFrame := frame
	panelFrame.Revision = revision
	tree, err := session.panel.Accept(session.panelTree, panelFrame)
	if err != nil {
		return err
	}
	session.panelTree = tree
	session.panelPreviousRevision, session.panelRevision = session.panelRevision, revision
	if session.releasePanelRevision != nil {
		session.releasePanelRevision()
	}
	if session.panel.Retain != nil {
		session.releasePanelRevision = session.panel.Retain(revision)
	}
	session.lastPanelFrame = time.Now()
	return nil
}

// resyncRecoveryFrame reports the full tree that answers a pending resync. The client asked for
// it, so the frame rate limit does not apply: a rejected recovery frame leaves the client on a
// stale tree, and the session then refuses every later patch until a full tree arrives.
// acceptViewFrameLocked clears the pending resync, so one resync admits one such frame.
func resyncRecoveryFrame(session *viewSession, frame ViewFrame) bool {
	return session.resyncGeneration != 0 && frame.Payload != nil &&
		frame.Generation >= session.resyncGeneration
}

func panelViewPayload(frame ViewFrame) error {
	wire, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if len(wire) > MaxViewWireBytes {
		return viewValidationError("frame", "panel exceeds %d bytes", MaxViewWireBytes)
	}
	if frame.Payload != nil && frame.Payload.Panel == nil {
		return viewValidationError("payload.panel", "is required")
	}
	return nil
}

// The provider's revisions fence its patches. Client revisions identify the exact
// rendering served by this daemon across providers, clients and reopened views.
func panelClientFrame(session *viewSession, frame ViewFrame) ViewFrame {
	if session.panel == nil {
		return frame
	}
	frame.Revision = session.panelRevision
	if frame.Patch != nil {
		patch := *frame.Patch
		patch.From, patch.To = session.panelPreviousRevision, session.panelRevision
		frame.Patch = &patch
	}
	if frame.Collection != nil {
		collection := *frame.Collection
		collection.From = session.panelPreviousRevision
		frame.Collection = &collection
	}
	return frame
}

func (session *viewSession) staticPanel() bool {
	return session.panel != nil && session.panel.Initial != nil
}

func (s *Service) requestInitialViewFrame(
	ctx context.Context, session *viewSession, request ViewOpenRequest,
) (ViewFrame, uint64, error) {
	if !session.staticPanel() {
		return s.viewPrograms.OpenProgram(ctx, session.extension, request)
	}
	tree, err := session.panel.Initial(ctx)
	if err != nil {
		return ViewFrame{}, 0, err
	}
	return ViewFrame{ViewSession: session.id, Revision: "initial",
		Payload: &ViewPayload{View: ViewContractVersion, Panel: tree}}, 0, nil
}

type panelOpenKey struct {
	portuguese bool
	hostID     string
	profile    ProfileLensID
	workspace  WorkspaceID
	client     ClientID
	owner      ViewSessionOwner
	session    string
	panel      string
}

func (s *Service) reservePanelOpen(
	ctx context.Context, request ViewSessionOpenRequest,
) (ViewSessionOpenResult, func(), error) {
	key := panelOpenKey{
		slices.Contains(request.Panel.Host.Capabilities, ViewCapabilityPortuguese),
		request.Panel.HostID,
		request.ProfileLens.ID,
		request.Workspace,
		request.Client,
		request.Owner,
		request.Panel.Session.ID,
		request.View,
	}
	for {
		s.viewSessionMu.Lock()
		if session := s.panelForClientLocked(key); session != nil {
			s.setViewVisibilityLocked(session, true)
			if session.idleTimer != nil {
				session.idleTimer.Stop()
				session.idleTimer = nil
			}
			s.armViewIdleLocked(session)
			result := viewSessionOpenResult(session, panelReplayFrame(session))
			s.viewSessionMu.Unlock()
			return result, nil, nil
		}
		flight := s.panelOpenFlights[key]
		if flight == nil {
			flight = make(chan struct{})
			if s.panelOpenFlights == nil {
				s.panelOpenFlights = make(map[panelOpenKey]chan struct{})
			}
			s.panelOpenFlights[key] = flight
			s.viewSessionMu.Unlock()
			return ViewSessionOpenResult{}, func() {
				s.viewSessionMu.Lock()
				delete(s.panelOpenFlights, key)
				close(flight)
				s.viewSessionMu.Unlock()
			}, nil
		}
		s.viewSessionMu.Unlock()
		select {
		case <-ctx.Done():
			return ViewSessionOpenResult{}, nil, ctx.Err()
		case <-flight:
		}
	}
}

func (s *Service) panelForClientLocked(key panelOpenKey) *viewSession {
	for _, session := range s.viewSessions {
		if session.panel != nil && session.client == key.client && session.owner == key.owner &&
			session.workspace == key.workspace &&
			session.profileLens.ID == key.profile && session.panel.Session.ID == key.session &&
			session.view == key.panel && session.panel.HostID == key.hostID &&
			slices.Contains(session.panel.Host.Capabilities, ViewCapabilityPortuguese) == key.portuguese {
			return session
		}
	}
	return nil
}

func panelReplayFrame(session *viewSession) ViewFrame {
	frame := session.lastFrame
	if session.panelTree != nil && frame.Payload == nil {
		frame.Patch, frame.Collection = nil, nil
		frame.Payload = &ViewPayload{View: ViewContractVersion, Panel: session.panelTree}
	}
	return frame
}

func viewSessionOpenResult(session *viewSession, frame ViewFrame) ViewSessionOpenResult {
	result := ViewSessionOpenResult{
		ProfileLens:  session.profileLens,
		Token:        SessionToken{ViewSession: session.id, StreamToken: session.streamToken},
		FirstFrame:   panelClientFrame(session, cloneViewFrame(frame)),
		LastEventSeq: session.lastSeq,
	}
	if session.panel != nil {
		result.PanelHost = &session.panel.Host
	}
	return result
}

func cloneViewPanelTree(tree *extensionprotocol.Panel) *extensionprotocol.Panel {
	if tree == nil {
		return nil
	}
	// The transport validates the JSON representation before accepting a panel.
	wire, err := json.Marshal(tree)
	if err != nil {
		return nil
	}
	var clone extensionprotocol.Panel
	if err := json.Unmarshal(wire, &clone); err != nil {
		return nil
	}
	return &clone
}

func (session *viewSession) clientRevision() string {
	if session.panel != nil {
		return session.panelRevision
	}
	return session.currentRevision
}

func (session *viewSession) providerWorkspace() WorkspaceID {
	if session.panel != nil {
		return WorkspaceID(session.panel.Session.Workspace)
	}
	if !session.isTranscript() &&
		windowmanager.IsReservedDesktopPartition(windowmanager.WorkspaceID(session.workspace)) {
		return ""
	}
	return session.workspace
}
