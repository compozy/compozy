package logger

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"reflect"
	"slices"
	"time"
)

// WithAttrs transfers ownership of its slice to the sink. Keep independent
// group slices and values, and the ends of prefixes needing a sink capture.
func snapshotLogAttrs(attrs []slog.Attr, sink slog.Handler) ([]slog.Attr, []int) {
	snapshot := slices.Clone(attrs)
	var ends []int
	for i := range snapshot {
		v := &snapshot[i].Value
		switch v.Kind() {
		case slog.KindGroup:
			group, nested := snapshotLogAttrs(v.Group(), sink)
			*v = slog.GroupValue(group...)
			if len(nested) != 0 {
				ends = appendLogPrefix(ends, i+1)
			}
		case slog.KindAny:
			x := v.Any()
			if x == nil {
				continue
			}
			_, text := sink.(*slog.TextHandler)
			copier := logValueCopier{seen: make(map[logReference]reflect.Value), text: text}
			value := copier.copyValue(reflect.ValueOf(x))
			if copier.opaque {
				if frozen, ok := freezeLogValue(sink, x); ok {
					*v = frozen
					ends = appendLogPrefix(ends, i+1)
					continue
				}
			}
			*v = slog.AnyValue(value.Interface())
			if _, jsonSink := sink.(*slog.JSONHandler); jsonSink && copier.rekeyed {
				ends = appendLogPrefix(ends, i+1)
			}
		}
	}
	if len(ends) > 0 && ends[len(ends)-1] < len(snapshot) {
		ends = appendLogPrefix(ends, len(snapshot))
	}
	return snapshot, ends
}

// Each standard handler copies its entire rendered prefix on append. Keep
// the first two and last two boundaries (including the complete binding)
// so a wide WithAttrs call retains only a linear amount of formatted text.
func appendLogPrefix(ends []int, end int) []int {
	const maxPrefixes = 4
	if len(ends) < maxPrefixes {
		return append(ends, end)
	}
	ends[maxPrefixes-2], ends[maxPrefixes-1] = ends[maxPrefixes-1], end
	return ends
}

// Preserve both the structured value for redaction and the sink's presentation.
// A private slice or pointer cannot be detached through reflection. Retaining
// the shallow copy would let a later secret registration observe caller writes.
type frozenLogValue struct {
	raw  []byte
	text []byte
}

func (v frozenLogValue) MarshalJSON() ([]byte, error) { return v.raw, nil }
func (v frozenLogValue) MarshalText() ([]byte, error) { return v.text, nil }

func freezeLogValue(sink slog.Handler, x any) (value slog.Value, encoded bool) {
	var frozen frozenLogValue
	// Match slog's panic boundary for caller-supplied marshalers. A JSON
	// failure must not discard an already captured text representation.
	defer func() {
		if failure := recover(); failure != nil {
			value = slog.StringValue(fmt.Sprintf("!PANIC: %v", failure))
			if frozen.text != nil {
				value = slog.StringValue(string(frozen.text))
			}
			encoded = true
		}
	}()
	switch sink.(type) {
	case *slog.JSONHandler:
		if err, ok := x.(error); ok {
			if _, marshals := x.(json.Marshaler); !marshals {
				return slog.StringValue(fmt.Sprint(err)), true
			}
		}
	case *slog.TextHandler:
		text, err := snapshotLogText(x)
		if err != nil {
			return slog.StringValue(fmt.Sprintf("!ERROR:%v", err)), true
		}
		frozen.text = text
	default:
		// An injected handler may attach its own semantics to concrete types.
		return slog.Value{}, false
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(x); err != nil {
		if _, ok := sink.(*slog.TextHandler); ok {
			return slog.StringValue(string(frozen.text)), true
		}
		return slog.StringValue("!ERROR:" + err.Error()), true
	}
	frozen.raw = bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	return slog.AnyValue(frozen), true
}

func snapshotLogText(x any) ([]byte, error) {
	var text []byte
	var err error
	switch m := x.(type) {
	case encoding.TextAppender:
		text, err = m.AppendText(nil)
	case encoding.TextMarshaler:
		text, err = m.MarshalText()
	default:
		return fmt.Appendf([]byte{}, "%+v", x), nil
	}
	// Keep an empty successful capture distinct from a missing panic fallback.
	return append([]byte{}, text...), err
}

// Keep concrete types for ReplaceAttr wherever the backing storage can be
// copied. Remember shared or cyclic containers throughout the entire value.
type logValueCopier struct {
	seen    map[logReference]reflect.Value
	text    bool
	opaque  bool
	rekeyed bool
}

type logReference struct {
	typ    reflect.Type
	ptr    uintptr
	length int
}

func (c *logValueCopier) copyValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return v
		}
		ref := logReference{typ: v.Type(), ptr: v.Pointer()}
		if v.Kind() == reflect.Slice {
			ref.length = v.Len()
		}
		if existing, ok := c.seen[ref]; ok {
			return existing
		}
		return c.copyReference(v, ref)
	case reflect.Interface:
		if !v.IsNil() {
			return c.copyValue(v.Elem())
		}
	case reflect.Struct, reflect.Array:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		if v.Kind() == reflect.Array {
			c.copyElements(out, v)
			return out
		}
		// Copy private backing storage through its owner without changing the type seen by ReplaceAttr.
		switch value := out.Addr().Interface().(type) {
		case *time.Time:
			return out
		case *big.Int:
			return reflect.ValueOf(new(big.Int).Set(value)).Elem()
		case *big.Rat:
			return reflect.ValueOf(new(big.Rat).Set(value)).Elem()
		case *big.Float:
			return reflect.ValueOf(new(big.Float).Copy(value)).Elem()
		case *bytes.Buffer:
			return reflect.ValueOf(bytes.NewBuffer(bytes.Clone(value.Bytes()))).Elem()
		}
		for i := range v.NumField() {
			if out.Field(i).CanSet() {
				out.Field(i).Set(c.copyValue(v.Field(i)))
			} else if mutableLogField(v.Field(i).Type()) {
				c.opaque = true
			}
		}
		return out
	}
	return v
}

func mutableLogField(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Array:
		return mutableLogField(t.Elem())
	case reflect.Struct:
		for field := range t.Fields() {
			if mutableLogField(field.Type) {
				return true
			}
		}
	case reflect.Map,
		reflect.Pointer,
		reflect.Slice,
		reflect.Interface,
		reflect.Func,
		reflect.Chan,
		reflect.UnsafePointer:
		return true
	}
	return false
}

// Preserve both the key text used for structured redaction and the %+v output.
// Copying a pointer key can change its printed address and the map's order.
func mutableTextKey(key reflect.Value) bool {
	if key.Kind() == reflect.Interface {
		key = key.Elem()
	}
	if !key.IsValid() || !key.CanInterface() || !mutableLogField(key.Type()) {
		return false
	}
	if key.Kind() == reflect.Pointer && key.IsNil() {
		return false
	}
	switch key.Interface().(type) {
	case fmt.Formatter, fmt.Stringer, error, encoding.TextAppender, encoding.TextMarshaler:
		return true
	}
	switch key.Kind() {
	case reflect.Struct:
		for _, field := range key.Fields() {
			if mutableTextKey(field) {
				return true
			}
		}
	case reflect.Array:
		for i := range key.Len() {
			if mutableTextKey(key.Index(i)) {
				return true
			}
		}
	}
	return false
}

func encodesLogKey(t reflect.Type) bool {
	return t.Implements(reflect.TypeFor[encoding.TextAppender]()) ||
		t.Implements(reflect.TypeFor[encoding.TextMarshaler]())
}

func (c *logValueCopier) copyReference(v reflect.Value, ref logReference) reflect.Value {
	switch v.Kind() {
	case reflect.Map:
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		c.seen[ref] = out
		// JSON can also pick a text encoder from the dynamic type of an interface key.
		copyKeys := encodesLogKey(v.Type().Key())
		for it := v.MapRange(); it.Next(); {
			key := it.Key()
			if c.text {
				c.opaque = c.opaque || mutableTextKey(key)
			} else if copyKeys || (key.Kind() == reflect.Interface && !key.IsNil() && encodesLogKey(key.Elem().Type())) {
				// Equal encodings can still miss a ReplaceAttr lookup by the original key.
				copied := c.copyValue(key)
				c.rekeyed = c.rekeyed || !key.Equal(copied)
				key = copied
			}
			out.SetMapIndex(key, c.copyValue(it.Value()))
		}
		return out
	case reflect.Slice:
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		c.seen[ref] = out
		c.copyElements(out, v)
		return out
	default:
		out := reflect.New(v.Type().Elem()).Convert(v.Type())
		c.seen[ref] = out
		out.Elem().Set(c.copyValue(v.Elem()))
		return out
	}
}

func (c *logValueCopier) copyElements(out, v reflect.Value) {
	if v.Type().Elem().Kind() == reflect.Uint8 {
		reflect.Copy(out, v)
		return
	}
	for i := range v.Len() {
		out.Index(i).Set(c.copyValue(v.Index(i)))
	}
}
