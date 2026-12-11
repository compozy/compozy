package logger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/compozy/compozy/internal/redact"
)

type redactingHandler struct {
	next   slog.Handler
	engine *redact.Engine
	parent *redactingHandler
	attrs  []slog.Attr
	group  string
	bound  atomic.Pointer[boundLogHandler]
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
	// Resolve LogValuers once. Rebinding must never read caller-owned maps
	// or slices after With returns, even when a new secret is registered.
	bound := h.engine.RedactLogAttrs(attrs)
	if _, ok := h.next.(*slog.JSONHandler); ok {
		freezeJSONAttrs(bound)
	}
	return &redactingHandler{next: h.next, parent: h, engine: h.engine, attrs: bound}
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &redactingHandler{next: h.next, parent: h, engine: h.engine, group: name}
}

// A snapshot implements only json.Marshaler. json.RawMessage can also be a
// fmt.Stringer, which would turn structured content into a string on rebind.
type boundJSON []byte

func (b boundJSON) MarshalJSON() ([]byte, error) { return b, nil }

// Groups here were freshly allocated by RedactLogAttrs. Keep JSON values
// encoded so large integers, custom marshalers and the original key order
// survive a rebuild of the JSON handler's preformatted attributes.
func freezeJSONAttrs(attrs []slog.Attr) {
	for i := range attrs {
		value := &attrs[i].Value
		switch value.Kind() {
		case slog.KindGroup:
			group := slices.Clone(value.Group())
			freezeJSONAttrs(group)
			*value = slog.GroupValue(group...)
		case slog.KindAny:
			v := value.Any()
			if err, ok := v.(error); ok {
				if _, marshals := v.(json.Marshaler); !marshals {
					*value = slog.StringValue(fmt.Sprint(err))
					continue
				}
			}
			raw, err := json.Marshal(v)
			if err != nil {
				*value = slog.StringValue("!ERROR:" + err.Error())
				continue
			}
			*value = slog.AnyValue(boundJSON(raw))
		}
	}
}

func (h *redactingHandler) handler() slog.Handler {
	if h.parent == nil {
		return h.next
	}
	fingerprint := redact.SecretFingerprint()
	if cached := h.bound.Load(); cached != nil && cached.fingerprint == fingerprint {
		return cached.handler
	}
	next := h.parent.handler()
	if h.group != "" {
		next = next.WithGroup(h.group)
	} else {
		next = next.WithAttrs(h.engine.RedactLogAttrs(h.attrs))
	}
	h.bound.Store(&boundLogHandler{fingerprint: fingerprint, handler: next})
	return next
}

var _ slog.Handler = (*redactingHandler)(nil)
