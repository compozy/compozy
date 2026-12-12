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

type redactingHandler struct {
	next     slog.Handler
	engine   *redact.Engine
	parent   *redactingHandler
	attrs    []slog.Attr
	original slog.Handler
	group    string
	bound    atomic.Pointer[boundLogHandler]
}

// A bound handler may preformat attributes permanently. Keep the registration
// fingerprint separately so a later registration also protects those values.
type boundLogHandler struct {
	fingerprint [sha256.Size]byte
	handler     slog.Handler
}

func newRedactingHandler(next slog.Handler) slog.Handler {
	return &redactingHandler{next: next, engine: redact.New(redact.Options{Disabled: !redact.Enabled()})}
}

func (h *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handler().Enabled(ctx, level)
}

func (h *redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	redacted := slog.NewRecord(record.Time, record.Level, h.engine.RedactString(record.Message), record.PC)
	// Keep common events on the stack and let AddAttrs grow wide records once.
	var inline [8]slog.Attr
	attrs := inline[:0]
	if n := record.NumAttrs(); n > len(inline) {
		attrs = make([]slog.Attr, 0, n)
	}
	record.Attrs(func(attr slog.Attr) bool {
		attrs = append(attrs, h.engine.RedactLogAttr(attr))
		return true
	})
	redacted.AddAttrs(attrs...)
	return h.handler().Handle(ctx, redacted)
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	fingerprint := redact.SecretFingerprint()
	bound := attrs
	var snapshot []slog.Attr
	var encoded bool
	if h.parent == nil && redact.OnlyProtectedLogStrings(attrs) {
		// Transfer the owned slice to the sink, retaining one copy to replay ReplaceAttr on policy changes.
		snapshot = slices.Clone(attrs)
	} else {
		bound = h.engine.RedactLogAttrs(attrs)
		snapshot, encoded = snapshotLogAttrs(bound, h.next)
	}
	child := &redactingHandler{next: h.next, parent: h, engine: h.engine, attrs: snapshot}
	handler := h.handler().WithAttrs(bound)
	// A parent may already be masking a value at this point. Reusing that
	// rendering after deregistration would keep the parent's value hidden.
	if encoded && h.bindingUnchanged() {
		child.original = handler
	}
	child.bound.Store(&boundLogHandler{fingerprint: fingerprint, handler: handler})
	return child
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &redactingHandler{next: h.next, parent: h, engine: h.engine, group: name}
}

func (h *redactingHandler) handler() slog.Handler {
	if h.parent == nil {
		return h.next
	}
	fingerprint := redact.SecretFingerprint()
	if cached := h.bound.Load(); cached != nil && cached.fingerprint == fingerprint {
		return cached.handler
	}
	next := h.original
	if next == nil || !h.bindingUnchanged() {
		next = h.parent.handler()
		if h.group != "" {
			next = next.WithGroup(h.group)
		} else {
			next = next.WithAttrs(h.engine.RedactLogAttrs(h.attrs))
		}
	}
	h.bound.Store(&boundLogHandler{fingerprint: fingerprint, handler: next})
	return next
}

// Reuse an opaque value's original ReplaceAttr output whenever the new policy
// leaves this binding and every enclosing group and attribute unchanged.
func (h *redactingHandler) bindingUnchanged() bool {
	for level := h; level.parent != nil; level = level.parent {
		for _, attr := range level.attrs {
			if !sameLogAttr(attr, h.engine.RedactLogAttr(attr)) {
				return false
			}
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
