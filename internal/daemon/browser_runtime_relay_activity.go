package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"slices"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
)

const (
	relayInputActivity   = "input_activity"
	relayAudible         = "audible"
	relayViewerSize      = "viewer_size"
	relayDependentWindow = "dependent_window"
	relayGesture         = "gesture"
	relayPageOpen        = "page_open"
)

type unloadRequest struct {
	id     string
	result chan browser.DesktopActivity
}

func activityCapability(kind string) string {
	if kind == relayAudible {
		return "audio_state"
	}
	return kind
}

func (s *browserRelaySession) notify(e *desktoprelay.Envelope) {
	switch e.Type {
	case "attached":
		if b := s.binding(e.TabID, e.DriverGen); b != nil {
			select {
			case b.attached <- struct{}{}:
			default:
			}
		}
	case relayInputActivity, relayDependentWindow, relayAudible, relayGesture, relayPageOpen:
		if slices.Contains(s.cfg.Capabilities, activityCapability(e.Type)) {
			s.queueNotice(e)
		}
	case desktoprelay.CertificateError:
		if slices.Contains(s.cfg.Capabilities, desktoprelay.CapabilityCertificateTrust) {
			s.queueNotice(e)
		}
	case "human_input", "devtools", "detached", relayViewerSize, "load_failed", "fence_drained":
		s.queueNotice(e)
	}
}

func (s *browserRelaySession) applyActivity(
	ctx context.Context,
	b *browserRelayBinding,
	e *desktoprelay.Envelope,
) error {
	if b.tab.Activity == nil || e.Activity == nil {
		return nil
	}
	event := browser.DesktopActivity{Type: e.Type, Epoch: e.Epoch, Document: e.Document, ClientID: s.cfg.ClientID}
	event.GestureID, event.Cause, event.URL, event.Foreground = e.GestureID, e.Cause, e.URL, e.Foreground
	if e.Type == relayPageOpen {
		gesture := e.GestureID
		event.StartOpen = func(open func(context.Context) error) bool {
			return s.startPageOpen(ctx, b, gesture, open)
		}
	}
	if e.Typed != nil {
		event.Typed = *e.Typed
	}
	if e.Count != nil {
		event.Count = *e.Count
	}
	if e.Audible != nil {
		event.Audible = *e.Audible
	}
	// An unload reply carries a snapshot, not a new input. Its waiter validates
	// the client and document even if sleep has already stopped new activity.
	if e.Type == relayInputActivity && e.RequestID != "" {
		b.unloadMu.Lock()
		defer b.unloadMu.Unlock()
		if req := b.unload; req != nil && req.id == e.RequestID {
			select {
			case req.result <- event:
			default:
			}
		}
		return nil
	}
	return b.tab.Activity(ctx, event)
}

const maxRelayPageOpens = 4

type relayPageRequest struct {
	gesture string
	open    func(context.Context) error
}

// The notice loop claims each cause before it queues the request. One worker
// per opener preserves click order without delaying input to other tabs.
func (s *browserRelaySession) startPageOpen(
	ctx context.Context,
	b *browserRelayBinding,
	gesture string,
	open func(context.Context) error,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || len(b.pageOpens) >= maxRelayPageOpens {
		return false
	}
	for _, request := range b.pageOpens {
		if gesture != "" && gesture == request.gesture {
			return false
		}
	}
	b.pageOpens = append(b.pageOpens, relayPageRequest{gesture: gesture, open: open})
	if len(b.pageOpens) == 1 {
		s.opens.Go(func() { s.runPageOpens(ctx, b) })
	}
	return true
}

func (s *browserRelaySession) runPageOpens(ctx context.Context, b *browserRelayBinding) {
	key := relayPage{b.tab.ID, b.generation}
	s.mu.Lock()
	for len(b.pageOpens) != 0 && ctx.Err() == nil && s.tabs[key] == b {
		open := b.pageOpens[0].open
		s.mu.Unlock()
		if err := open(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(
				ctx,
				"Cannot open a desktop browser page.",
				"tab_id",
				b.tab.ID,
				"cause",
				diagnostics.FailureReason(err),
			)
		}
		s.mu.Lock()
		b.pageOpens = slices.Delete(b.pageOpens, 0, 1)
	}
	b.pageOpens = nil
	s.mu.Unlock()
}

func (p *browserDesktopPage) DesktopClient() string { return p.session.cfg.ClientID }

func (p *browserDesktopPage) Supports(capability string) bool {
	return slices.Contains(p.session.cfg.Capabilities, capability)
}

func (p *browserDesktopPage) WithInputLease(ctx context.Context, epoch uint64, run func(context.Context) error) error {
	if !p.Supports(desktoprelay.CapabilityInputLease) {
		return run(ctx)
	}
	if _, err := p.binding.syncWriter(ctx, p.Driver); err != nil {
		return err
	}
	return p.Driver.WithInputLease(ctx, epoch, run)
}

func (p *browserDesktopPage) SetMuted(ctx context.Context, muted bool) error {
	if !p.Supports("audio_state") {
		return &browser.Error{
			Code:    browser.ErrorCodeUnsupportedPlatform,
			Message: "This desktop app cannot mute a browser tab.",
		}
	}
	return p.Driver.SetMuted(ctx, muted)
}

func (p *browserDesktopPage) LastInput(ctx context.Context) (browser.DesktopActivity, error) {
	if !p.Supports(relayInputActivity) {
		return browser.DesktopActivity{}, errors.ErrUnsupported
	}
	b := p.binding
	req := &unloadRequest{id: rand.Text(), result: make(chan browser.DesktopActivity, 1)}
	b.unloadMu.Lock()
	if b.unload != nil {
		b.unloadMu.Unlock()
		return browser.DesktopActivity{}, errors.New("the desktop guest already has an unload request")
	}
	b.unload = req
	b.unloadMu.Unlock()
	defer func() { b.unloadMu.Lock(); b.unload = nil; b.unloadMu.Unlock() }()
	if err := p.PrepareUnload(ctx, req.id); err != nil {
		return browser.DesktopActivity{}, err
	}
	select {
	case <-ctx.Done():
		return browser.DesktopActivity{}, ctx.Err()
	case <-p.session.socket.done:
		return browser.DesktopActivity{}, relayUnavailable()
	case answer := <-req.result:
		return answer, nil
	}
}
