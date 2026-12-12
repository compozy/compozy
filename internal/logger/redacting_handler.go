package logger

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"reflect"
	"slices"
	"sync/atomic"

	"github.com/compozy/compozy/internal/redact"
)

// redactingHandler resolves the process engine per record instead of capturing it at
// construction. The daemon builds its logger before it can read the active profile's
// config layer, and the profile can change redact.enabled, so the handler must follow the
// snapshot taken from the effective boot config.
type redactingHandler struct {
	next     slog.Handler
	parent   *redactingHandler
	attrs    []slog.Attr
	original *boundLogPrefix
	group    string
	bound    atomic.Pointer[boundLogHandler]
}

// A bound handler may preformat attributes permanently. Keep the registration
// fingerprint separately so a later registration also protects those values.
type boundLogHandler struct {
	fingerprint [sha256.Size]byte
	handler     slog.Handler
}

// Keep ReplaceAttr output when copying opaque values or map keys can change it.
type boundLogPrefix struct {
	handler  slog.Handler
	end      int
	previous *boundLogPrefix
}

func newRedactingHandler(next slog.Handler) slog.Handler {
	return &redactingHandler{next: next}
}

func (h *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handler().Enabled(ctx, level)
}

func (h *redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	engine := redact.ProcessEngine()
	redacted := slog.NewRecord(record.Time, record.Level, engine.RedactString(record.Message), record.PC)
	// Keep common events on the stack and let AddAttrs grow wide records once.
	var inline [8]slog.Attr
	attrs := inline[:0]
	if n := record.NumAttrs(); n > len(inline) {
		attrs = make([]slog.Attr, 0, n)
	}
	record.Attrs(func(attr slog.Attr) bool {
		attrs = append(attrs, engine.RedactLogAttr(attr))
		return true
	})
	redacted.AddAttrs(attrs...)
	return h.handler().Handle(ctx, redacted)
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	fingerprint := redact.SecretFingerprint()
	bound := attrs
	var snapshot []slog.Attr
	var ends []int
	if h.parent == nil && redact.OnlyProtectedLogStrings(attrs) {
		// Transfer the owned slice to the sink, retaining one copy to replay ReplaceAttr on policy changes.
		snapshot = slices.Clone(attrs)
	} else {
		bound = redact.ProcessEngine().RedactLogAttrs(attrs)
		snapshot, ends = snapshotLogAttrs(bound, h.next)
	}
	child := &redactingHandler{next: h.next, parent: h, attrs: snapshot}
	handler := h.handler()
	// A parent may already be masking a value at this point. Reusing that
	// rendering after deregistration would keep the parent's value hidden.
	if len(ends) > 0 && h.bindingUnchanged() {
		start := 0
		for _, end := range ends {
			handler = handler.WithAttrs(bound[start:end:end])
			child.original = &boundLogPrefix{handler: handler, end: end, previous: child.original}
			start = end
		}
	} else {
		handler = handler.WithAttrs(bound)
	}
	child.bound.Store(&boundLogHandler{fingerprint: fingerprint, handler: handler})
	return child
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &redactingHandler{next: h.next, parent: h, group: name}
}

func (h *redactingHandler) handler() slog.Handler {
	if h.parent == nil {
		return h.next
	}
	fingerprint := redact.SecretFingerprint()
	if cached := h.bound.Load(); cached != nil && cached.fingerprint == fingerprint {
		return cached.handler
	}
	var next slog.Handler
	if h.group != "" {
		next = h.parent.handler().WithGroup(h.group)
	} else {
		next = h.rebindAttrs()
	}
	h.bound.Store(&boundLogHandler{fingerprint: fingerprint, handler: next})
	return next
}

// slog cannot splice a preformatted suffix into another handler. Replay
// detached values from the last retained boundary before the first change,
// even when that means losing a type-specific ReplaceAttr presentation.
func (h *redactingHandler) rebindAttrs() slog.Handler {
	attrs := redact.ProcessEngine().RedactLogAttrs(h.attrs)
	if h.original == nil || len(attrs) != len(h.attrs) || !h.parent.bindingUnchanged() {
		return h.parent.handler().WithAttrs(attrs)
	}
	for i, attr := range attrs {
		if sameLogAttr(h.attrs[i], attr) {
			continue
		}
		for prefix := h.original.previous; prefix != nil; prefix = prefix.previous {
			if prefix.end <= i {
				return prefix.handler.WithAttrs(attrs[prefix.end:])
			}
		}
		return h.parent.handler().WithAttrs(attrs)
	}
	return h.original.handler
}

func (h *redactingHandler) bindingUnchanged() bool {
	for level := h; level.parent != nil; level = level.parent {
		if !slices.EqualFunc(level.attrs, redact.ProcessEngine().RedactLogAttrs(level.attrs), sameLogAttr) {
			return false
		}
	}
	return true
}

func sameLogAttr(a, b slog.Attr) bool {
	if a.Key != b.Key || a.Value.Kind() != b.Value.Kind() {
		return false
	}
	if a.Value.Kind() == slog.KindGroup {
		return slices.EqualFunc(a.Value.Group(), b.Value.Group(), sameLogAttr)
	}
	return reflect.DeepEqual(a.Value.Any(), b.Value.Any())
}

var _ slog.Handler = (*redactingHandler)(nil)
