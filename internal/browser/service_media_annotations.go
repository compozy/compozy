package browser

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

// Only targets that the daemon picked in this document may receive preview writes.
type mediaAnnotation struct {
	mu          sync.Mutex
	doc         uint64
	refsSeq     uint64
	engine      *AnnotationEngine
	actor       Actor
	id          string
	epoch       uint64
	picked      map[string]MediaElement
	removed     map[string]bool
	lastRemoval time.Time
}

type AnnotationIdentity struct {
	Session  string `json:"annotation_session_id,omitempty"`
	Document uint64 `json:"document_seq,omitempty"`
}
type MediaPick struct {
	AnnotationIdentity
	X      *float64        `json:"x,omitempty"`
	Y      *float64        `json:"y,omitempty"`
	Region *AnnotationRect `json:"region,omitempty"`
}
type MediaPreview struct {
	AnnotationIdentity
	TargetID string `json:"target_id"`
	Property string `json:"property"`
	Value    string `json:"value"`
}
type MediaCommit struct {
	AnnotationIdentity
	TargetSession string          `json:"session_id"`
	Comment       string          `json:"comment"`
	TargetIDs     []string        `json:"target_ids,omitempty"`
	Elements      []MediaElement  `json:"elements,omitempty"`
	Region        *AnnotationRect `json:"region,omitempty"`
	Marks         AnnotationMarks `json:"marks"`
	Confirm       bool            `json:"confirm_incognito,omitempty"`
}

func (m *Manager) executeMedia(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if a.Kind != ActorHuman {
		return nil, denied()
	}
	switch op {
	case "annotation-start":
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		return m.StartAnnotation(ctx, a, id)
	case "annotation-cancel":
		var r AnnotationIdentity
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		err := m.CancelAnnotation(ctx, a, id, r.Session)
		return map[string]bool{"ok": err == nil}, err
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	state := &t.media.annotation
	state.mu.Lock()
	defer state.mu.Unlock()
	switch op {
	case "pick":
		var r MediaPick
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if r.Session == "" {
			r.Session = state.id
		}
		if err := state.verify(a, r.AnnotationIdentity); err != nil {
			return nil, err
		}
		return t.pickMedia(ctx, r)
	case "style-preview":
		var r MediaPreview
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if err := state.verify(a, r.AnnotationIdentity); err != nil {
			return nil, err
		}
		picked, ok := state.picked[r.TargetID]
		if !ok {
			return nil, staleRef()
		}
		err := state.engine.Preview(
			ctx,
			a,
			r.Session,
			state.doc,
			StylePreviewRequest{Target: picked.target, Property: r.Property, Value: r.Value},
		)
		return map[string]bool{"ok": err == nil}, err
	case opAnnotationCommit:
		var r MediaCommit
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if err := state.verify(a, r.AnnotationIdentity); err != nil {
			return nil, err
		}
		result, err := m.commitMedia(ctx, t, a, r)
		return result, err
	default:
		return nil, invalidAction()
	}
}

func (r *RefRegistry) annotationSequence() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.docSeq
}

func (s *mediaAnnotation) verify(a Actor, r AnnotationIdentity) error {
	if s.engine == nil || s.id != r.Session || !s.actor.sameIdentity(a) {
		return denied()
	}
	current := s.engine.control.Refs().annotationSequence()
	if current != s.refsSeq || r.Document != 0 && r.Document != s.doc {
		return staleRef()
	}
	return s.engine.Touch(a, r.Session, s.doc)
}

func (t *liveTab) invalidateAnnotation() error {
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.invalidate()
}

func (s *mediaAnnotation) invalidate() error {
	s.doc++
	if s.engine == nil {
		return nil
	}
	err := s.engine.Navigated(s.doc)
	s.engine = nil
	s.picked = nil
	clear(s.removed)
	return err
}

func (t *liveTab) disconnectMedia(v *Viewer) error {
	if v.mode != AttachOperate {
		return nil
	}
	if t.hub != nil {
		for _, viewer := range t.hub.Viewers() {
			if viewer != v && viewer.mode == AttachOperate && viewer.actor.sameIdentity(v.actor) {
				return nil
			}
		}
	}
	return t.releaseMedia(v.actor)
}

func (t *liveTab) releaseMedia(a Actor) error {
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.actor.sameIdentity(a) || s.engine == nil {
		return nil
	}
	return s.cancel(a, s.id)
}

func (s *mediaAnnotation) cancel(a Actor, id string) error {
	if s.engine == nil {
		return nil
	}
	if !s.actor.sameIdentity(a) || s.id != id {
		return denied()
	}
	err := s.engine.Cancel(a, id)
	s.engine = nil
	s.picked = nil
	clear(s.removed)
	return err
}

func (m *Manager) StartAnnotation(ctx context.Context, a Actor, id string) (AnnotationSession, error) {
	if a.Kind != ActorHuman {
		return AnnotationSession{}, denied()
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return AnnotationSession{}, err
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	state := t.control.Observe()
	if state.Annotating {
		return AnnotationSession{}, failure(ErrorCodeAnnotating, "Finish the active annotation first.")
	}
	if state.Owner == Unclaimed {
		if err := t.control.Take(ctx, a); err != nil {
			return AnnotationSession{}, err
		}
		state = t.control.Observe()
	}
	if state.Owner != a.OwnerKey() || state.DevTools {
		return AnnotationSession{}, controlLost()
	}
	engine := NewAnnotationEngine(t.control, CDPAnnotationStyles{Driver: t.driver, Epoch: state.Epoch})
	engine.ended = func(session AnnotationSession) {
		t.broadcastMedia(
			map[string]any{
				fieldType:               "annotation_ended",
				"annotation_session_id": session.ID,
				"document_seq":          session.DocumentGen,
			},
		)
	}
	session, err := engine.Start(ctx, t.media.life, a, id, s, state.Epoch)
	if err != nil {
		return AnnotationSession{}, err
	}
	s.engine, s.id, s.actor, s.epoch = engine, session.ID, a, state.Epoch
	s.refsSeq = t.control.Refs().annotationSequence()
	s.picked = make(map[string]MediaElement)
	if err := t.hub.BroadcastControl(); err != nil {
		return AnnotationSession{}, errors.Join(err, s.cancel(a, s.id))
	}
	return session, nil
}

func (m *Manager) CancelAnnotation(ctx context.Context, a Actor, id, sid string) error {
	if a.Kind != ActorHuman || sid == "" {
		return denied()
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return err
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.cancel(a, sid), t.hub.BroadcastControl())
}

func (m *Manager) Pick(ctx context.Context, a Actor, id string, r PickRequest) (PickedTarget, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return PickedTarget{}, err
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.verify(a, AnnotationIdentity{Session: s.id}); err != nil {
		return PickedTarget{}, err
	}
	result, err := t.pickMedia(ctx, MediaPick{X: &r.X, Y: &r.Y})
	if err != nil {
		return PickedTarget{}, err
	}
	return result.Element.target, nil
}

func (m *Manager) PreviewAnnotationStyle(ctx context.Context, a Actor, id, sid string, r StylePreviewRequest) error {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return err
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.verify(a, AnnotationIdentity{Session: sid}); err != nil {
		return err
	}
	if s.targetID(r.Target) == "" {
		return staleRef()
	}
	return s.engine.Preview(ctx, a, sid, s.doc, r)
}

func (s *mediaAnnotation) targetID(target PickedTarget) string {
	for id, elem := range s.picked {
		if elem.target == target {
			return id
		}
	}
	return ""
}

func (m *Manager) CommitAnnotation(
	ctx context.Context,
	a Actor,
	id, sid string,
	r CommitAnnotationRequest,
) (AnnotationRecord, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return AnnotationRecord{}, err
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.verify(a, AnnotationIdentity{Session: sid}); err != nil {
		return AnnotationRecord{}, err
	}
	request := MediaCommit{
		Session:       sid,
		TargetSession: r.SessionID,
		Comment:       r.Comment,
	}
	for _, target := range r.Elements {
		request.TargetIDs = append(request.TargetIDs, s.targetID(target))
	}
	result, err := m.commitMedia(ctx, t, a, request)
	return result.record, err
}

// CDP invalidates the reference registry for every frame. Only a selected frame
// or the top document can invalidate the annotation itself.
func (t *liveTab) annotationEvent(ctx context.Context, e CDPEvent, p pageEvent, main bool) error {
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if main {
		return s.invalidate()
	}
	if s.engine == nil {
		return nil
	}
	for id, element := range s.picked {
		target := element.target
		switch e.Method {
		case cdpPageFrameNavigated, cdpFrameDetached:
			frame := p.Frame.ID
			if frame == "" {
				frame = p.FrameID
			}
			if frame != "" && frame == target.Binding.FrameID {
				return s.invalidate()
			}
		case cdpTargetDetachedFromTarget:
			if p.SessionID != "" && p.SessionID == target.SessionID {
				return s.invalidate()
			}
		case cdpDocumentUpdated:
			if e.SessionID == target.SessionID {
				return s.invalidate()
			}
		case cdpChildRemoved:
			if e.SessionID == target.SessionID {
				if s.removed == nil {
					s.removed = make(map[string]bool)
					t.workers.Go(func() { s.checkRemovals(ctx) })
				}
				s.removed[id] = true
				s.lastRemoval = time.Now()
			}
		}
	}
	s.refsSeq = t.control.Refs().annotationSequence()
	return nil
}

// Check each affected pick once after a quiet interval. Continuous DOM churn
// cannot postpone a check indefinitely. Never hold the event lock during CDP I/O.
func (s *mediaAnnotation) checkRemovals(ctx context.Context) {
	const quiet = 100 * time.Millisecond
	start := time.Now()
	timer := time.NewTimer(quiet)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.removed = nil
			s.mu.Unlock()
			return
		case <-timer.C:
		}
		s.mu.Lock()
		if delay := quiet - time.Since(s.lastRemoval); delay > 0 && time.Since(start) < 5*quiet {
			s.mu.Unlock()
			timer.Reset(delay)
			continue
		}
		engine, doc := s.engine, s.doc
		targets := make([]PickedTarget, 0, len(s.removed))
		for id := range s.removed {
			if element, ok := s.picked[id]; ok {
				targets = append(targets, element.target)
			}
		}
		clear(s.removed)
		s.mu.Unlock()

		detached := engine != nil && hasDetachedTarget(ctx, engine, doc, targets)
		s.mu.Lock()
		if detached && s.engine == engine && s.doc == doc {
			if err := s.invalidate(); err != nil {
				slog.WarnContext(
					ctx,
					"Cannot restore styles after an annotation target detached",
					"cause",
					diagnostics.FailureReason(err),
				)
			}
		}
		if len(s.removed) == 0 {
			s.removed = nil
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		start = time.Now()
		timer.Reset(quiet)
	}
}

func hasDetachedTarget(ctx context.Context, engine *AnnotationEngine, doc uint64, targets []PickedTarget) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	for _, target := range targets {
		if _, err := engine.styles.Read(ctx, doc, target, "color"); err != nil {
			return ctx.Err() == nil
		}
	}
	return false
}
