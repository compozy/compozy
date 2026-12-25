package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"html"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	AnnotationTTL         = 15 * time.Minute
	MaxAnnotationElements = 50
	MaxMarqueeLeaves      = 20
	MaxStyleChanges       = 200
)

var internalToken = regexp.MustCompile(`(?i)\b(?:r?tkt-|att_|cmpz_|compozy[_-](?:client[_-])?token[=: ]+)[a-z0-9._-]+`)

func SanitizePickedElement(fields map[string]any, values *RedactedValues) (map[string]string, error) {
	result := make(map[string]string)
	for k, v := range fields {
		text, ok := v.(string)
		if !ok {
			return nil, failure(ErrorCodeInvalidRequest, "Each picked field must contain text.")
		}
		switch k {
		case fieldSelector,
			fieldTagName,
			"html_preview",
			"styles",
			fieldRole,
			fieldName,
			fieldComponentName,
			fieldSource,
			"source_file",
			"summary":
			text = internalToken.ReplaceAllString(values.Scrub(text), redacted)
			result[k] = capChars(html.EscapeString(capChars(text, 4000)), 4000)
		}
	}
	return result, nil
}

type AnnotationLeaf struct {
	Target PickedTarget
	Bounds AnnotationRect
	Leaf   bool
}

func MarqueeSelect(region AnnotationRect, nodes []AnnotationLeaf, selected []PickedTarget) []PickedTarget {
	out := slices.Clone(selected[:min(len(selected), MaxAnnotationElements)])
	added := 0
	for _, item := range nodes {
		if added == MaxMarqueeLeaves || len(out) == MaxAnnotationElements {
			break
		}
		b := item.Bounds
		if !item.Leaf || b.Width <= 0 || b.Height <= 0 || b.X >= region.X+region.Width ||
			b.Y >= region.Y+region.Height ||
			b.X+b.Width <= region.X ||
			b.Y+b.Height <= region.Y ||
			slices.Contains(out, item.Target) {
			continue
		}
		out = append(out, item.Target)
		added++
	}
	return out
}

// InlineStyle preserves the distinction between an absent property and an
// explicit value, including an existing important priority.
type InlineStyle struct {
	Value, Priority string
	Present         bool
}

// AnnotationStyles addresses a node in the bound document. Set must verify
// the document sequence in the same operation that writes the property.
type AnnotationStyles interface {
	Read(ctx context.Context, document uint64, target PickedTarget, property string) (InlineStyle, error)
	Set(ctx context.Context, document uint64, target PickedTarget, property string, value InlineStyle) error
}

type StyleChange struct {
	StylePreviewRequest
	Previous InlineStyle
}

type annotationRun struct {
	AnnotationSession
	actor   Actor
	epoch   uint64
	changes []StyleChange
	idle    *time.Timer
	stop    func() bool
}

// AnnotationEngine belongs to a single tab. Cancel handles Escape and explicit disconnect.
type AnnotationEngine struct {
	mu      sync.Mutex
	control *SessionControl
	styles  AnnotationStyles
	active  *annotationRun
	ended   func(AnnotationSession)
}

func NewAnnotationEngine(control *SessionControl, styles AnnotationStyles) *AnnotationEngine {
	return &AnnotationEngine{control: control, styles: styles}
}

// Start releases the caller's media lock while accepted inputs drain. A
// navigation, disconnect or takeover can still invalidate the request.
func (a *AnnotationEngine) Start(
	ctx, viewer context.Context, actor Actor, tab string, s *mediaAnnotation, epoch uint64,
) (AnnotationSession, error) {
	if actor.Kind != ActorHuman || tab == "" {
		return AnnotationSession{}, denied()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != nil {
		return AnnotationSession{}, failure(ErrorCodeAnnotating, "An annotation session is active.")
	}
	wait, cancel := context.WithTimeout(ctx, DrainTimeout)
	defer cancel()
	doc := s.doc
	c := a.control
	for {
		if err := ctx.Err(); err != nil {
			return AnnotationSession{}, err
		}
		if err := viewer.Err(); err != nil {
			return AnnotationSession{}, err
		}
		if doc != s.doc {
			return AnnotationSession{}, staleRef()
		}
		c.mu.Lock()
		if c.state.Epoch != epoch || !c.owns(actor) || c.state.Draining || c.state.DevTools {
			c.mu.Unlock()
			return AnnotationSession{}, controlLost()
		}
		if c.state.Annotating {
			c.mu.Unlock()
			return AnnotationSession{}, failure(ErrorCodeAnnotating, "An annotation session is active.")
		}
		if wait.Err() != nil {
			c.mu.Unlock()
			return AnnotationSession{}, driverError(wait.Err())
		}
		if len(c.queue) == 0 && len(c.pressed) == 0 && !c.releaseDue {
			started, err := a.startLocked(viewer, actor, tab, doc)
			c.mu.Unlock()
			return started, err
		}
		changed := c.changedLocked()
		c.mu.Unlock()
		s.mu.Unlock()
		select {
		case <-changed:
		case <-wait.Done():
		case <-viewer.Done():
		}
		s.mu.Lock()
	}
}

// The control lock keeps the empty queue and the annotation claim atomic.
// Only the viewer lifetime can cancel the session after the request returns.
func (a *AnnotationEngine) startLocked(
	viewer context.Context, actor Actor, tab string, doc uint64,
) (AnnotationSession, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return AnnotationSession{}, err
	}
	c := a.control
	c.state.Annotating = true
	run := &annotationRun{
		ID: "ban_" + hex.EncodeToString(token[:]), TabID: tab, DocumentGen: doc,
		actor: actor,
		epoch: c.state.Epoch,
	}
	a.active = run
	run.stop = context.AfterFunc(viewer, func() { a.expire(run, false) })
	a.touch(run)
	return run.AnnotationSession, nil
}

func (a *AnnotationEngine) touch(run *annotationRun) {
	run.ExpiresAt = time.Now().Add(AnnotationTTL)
	if run.idle == nil {
		run.idle = time.AfterFunc(AnnotationTTL, func() { a.expire(run, true) })
	} else {
		run.idle.Reset(AnnotationTTL)
	}
}

func (a *AnnotationEngine) expire(run *annotationRun, idle bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != run || idle && time.Now().Before(run.ExpiresAt) {
		return
	}
	if err := a.rollback(run); err != nil {
		slog.Warn("Browser annotation rollback failed", fieldTabID, run.TabID, "cause", diagnostics.FailureReason(err))
	}
}

func (a *AnnotationEngine) check(actor Actor, id string, doc uint64) (*annotationRun, error) {
	run := a.active
	if run == nil || run.ID != id || !run.actor.sameIdentity(actor) {
		return nil, denied()
	}
	if doc != run.DocumentGen || a.control.Observe().Epoch != run.epoch || !time.Now().Before(run.ExpiresAt) {
		return nil, errors.Join(staleRef(), a.rollback(run))
	}
	return run, nil
}

func (a *AnnotationEngine) Touch(actor Actor, id string, doc uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	run, err := a.check(actor, id, doc)
	if err == nil {
		a.touch(run)
	}
	return err
}

var styleProperty = regexp.MustCompile(
	`^(?:(?:min-|max-)?(?:height|width)|font(?:-family|-size|-style|-weight)?|` +
		`line-height|letter-spacing|text-align|background-color|color|opacity|` +
		`border-radius|(?:margin|padding)(?:-left|-right|-top|-bottom)?|gap)$`,
)

func (a *AnnotationEngine) Preview(
	ctx context.Context,
	actor Actor,
	id string,
	doc uint64,
	req StylePreviewRequest,
) error {
	if !styleProperty.MatchString(req.Property) || utf8.RuneCountInString(req.Value) > 4000 ||
		strings.ContainsAny(req.Value, ";{}") ||
		req.Target.Binding.BackendNodeID <= 0 {
		return invalidAction()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	run, err := a.check(actor, id, doc)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(run.changes, func(c StyleChange) bool {
		return c.Property == req.Property && c.Target.Binding == req.Target.Binding &&
			c.Target.SessionID == req.Target.SessionID
	})
	if index < 0 {
		if len(run.changes) >= MaxStyleChanges {
			return invalidAction()
		}
		old, err := a.styles.Read(ctx, doc, req.Target, req.Property)
		if err != nil {
			return err
		}
		run.changes = append(run.changes, StyleChange{req, old})
	} else {
		run.changes[index].Value = req.Value
	}
	// Record the baseline before dispatch. A failed reply can still mean that
	// the page applied the style.
	if err = a.styles.Set(
		ctx,
		doc,
		req.Target,
		req.Property,
		InlineStyle{Value: req.Value, Present: true},
	); err != nil {
		return errors.Join(err, a.rollback(run))
	}
	a.touch(run)
	return nil
}

func (a *AnnotationEngine) Commit(
	actor Actor,
	id string,
	doc uint64,
	req CommitAnnotationRequest,
) ([]StyleChange, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	run, err := a.check(actor, id, doc)
	if err != nil {
		return nil, err
	}
	if len(req.Elements) > MaxAnnotationElements || utf8.RuneCountInString(req.Comment) > 8000 ||
		len(req.StyleChanges) > MaxStyleChanges {
		return nil, errors.Join(invalidAction(), a.rollback(run))
	}
	changes := slices.Clone(run.changes)
	if err := a.rollback(run); err != nil {
		return nil, err
	}
	return changes, nil
}

func (a *AnnotationEngine) Cancel(actor Actor, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil
	}
	if a.active.ID != id || !a.active.actor.sameIdentity(actor) {
		return denied()
	}
	return a.rollback(a.active)
}
func (a *AnnotationEngine) Navigated(doc uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != nil && a.active.DocumentGen != doc {
		return a.rollback(a.active)
	}
	return nil
}

func (a *AnnotationEngine) rollback(run *annotationRun) error {
	run.stop()
	run.idle.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var failures []error
	for _, change := range slices.Backward(run.changes) {
		if err := a.styles.Set(ctx, run.DocumentGen, change.Target, change.Property, change.Previous); err != nil {
			failures = append(failures, err)
		}
	}
	a.active = nil
	a.control.mu.Lock()
	a.control.state.Annotating = false
	a.control.mu.Unlock()
	if a.ended != nil {
		a.ended(run.AnnotationSession)
	}
	return errors.Join(failures...)
}

// CDPAnnotationStyles resolves the exact node in its flattened session.
// DocumentGen is the sequence captured by the picker. Epoch belongs to the
// human writer who started the annotation.
type CDPAnnotationStyles struct {
	Driver CDPCaller
	Epoch  uint64
}

var _ AnnotationStyles = CDPAnnotationStyles{}

func (s CDPAnnotationStyles) Read(
	ctx context.Context,
	doc uint64,
	target PickedTarget,
	property string,
) (InlineStyle, error) {
	return s.style(ctx, doc, target, property, nil)
}

func (s CDPAnnotationStyles) Set(
	ctx context.Context,
	doc uint64,
	target PickedTarget,
	property string,
	value InlineStyle,
) error {
	_, err := s.style(ctx, doc, target, property, &value)
	return err
}

const inlineStyleFunction = `function(property, replacement) {
 if (!this.isConnected || !this.style) return null;
 const style = this.style;
 const value = style.getPropertyValue(property);
 const priority = style.getPropertyPriority(property);
 if (replacement) {
   if (replacement.Present) style.setProperty(property, replacement.Value, replacement.Priority);
   else style.removeProperty(property);
 }
 return {Value:value, Priority:priority, Present:value !== ""};
}`

func (s CDPAnnotationStyles) style(
	ctx context.Context,
	doc uint64,
	target PickedTarget,
	property string,
	replacement *InlineStyle,
) (old InlineStyle, err error) {
	if s.Epoch == 0 || target.Binding.DocumentGen != doc || target.Binding.BackendNodeID <= 0 ||
		!styleProperty.MatchString(property) {
		return old, staleRef()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var resolved struct{ Object struct{ ObjectID string } }
	params := map[string]any{fieldBackendNodeID: target.Binding.BackendNodeID}
	if err := s.Driver.Call(ctx, target.SessionID, s.Epoch, cdpResolveNode, params, &resolved); err != nil {
		return old, err
	}
	id := resolved.Object.ObjectID
	if id == "" {
		return old, staleRef()
	}
	defer func() {
		release, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer stop()
		err = errors.Join(
			err,
			s.Driver.Call(
				release,
				target.SessionID,
				0,
				cdpReleaseObject,
				map[string]string{fieldObjectID: id},
				nil,
			),
		)
	}()
	var reply struct {
		Result           struct{ Value *InlineStyle }
		ExceptionDetails *struct{}
	}
	params = map[string]any{fieldObjectID: id, fieldFunctionDeclaration: inlineStyleFunction,
		fieldArguments: []map[string]any{{fieldValue: property}, {fieldValue: replacement}}, fieldReturnByValue: true}
	if err := s.Driver.Call(ctx, target.SessionID, s.Epoch, cdpCallFunctionOn, params, &reply); err != nil {
		return old, err
	}
	if reply.ExceptionDetails != nil || reply.Result.Value == nil {
		return old, staleRef()
	}
	return *reply.Result.Value, nil
}
