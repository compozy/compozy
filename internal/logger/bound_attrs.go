package logger

import (
	"bytes"
	"encoding"
	"log/slog"
	"math/big"
	"reflect"
	"slices"
)

// WithAttrs transfers ownership of its slice to the sink. Keep independent
// group slices and values for later changes to the redaction policy.
func snapshotLogAttrs(attrs []slog.Attr) []slog.Attr {
	snapshot := slices.Clone(attrs)
	for i := range snapshot {
		v := &snapshot[i].Value
		switch v.Kind() {
		case slog.KindGroup:
			*v = slog.GroupValue(snapshotLogAttrs(v.Group())...)
		case slog.KindAny:
			if x := v.Any(); x != nil {
				*v = slog.AnyValue(copyLogValue(reflect.ValueOf(x), make(map[logReference]reflect.Value)).Interface())
			}
		}
	}
	return snapshot
}

// Reflection is confined to binding arbitrary slog.Any values. Serializing
// them here would change what a downstream ReplaceAttr or text sink sees.
// Remember visited containers so shared or cyclic data is copied just once.
type logReference struct {
	typ    reflect.Type
	ptr    uintptr
	length int
}

func copyLogValue(v reflect.Value, seen map[logReference]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return v
		}
		ref := logReference{typ: v.Type(), ptr: v.Pointer()}
		if v.Kind() == reflect.Slice {
			ref.length = v.Len()
		}
		if existing, ok := seen[ref]; ok {
			return existing
		}
		return copyLogReference(v, ref, seen)
	case reflect.Interface:
		if !v.IsNil() {
			return copyLogValue(v.Elem(), seen)
		}
	case reflect.Struct, reflect.Array:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		if v.Kind() == reflect.Array {
			copyLogElements(out, v, seen)
			return out
		}
		// Copy private backing storage through its owner without changing the type seen by ReplaceAttr.
		switch value := out.Addr().Interface().(type) {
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
				out.Field(i).Set(copyLogValue(v.Field(i), seen))
			}
		}
		return out
	}
	return v
}

func copyLogReference(v reflect.Value, ref logReference, seen map[logReference]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map:
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		seen[ref] = out
		// Freeze mutable JSON key text without changing ordinary pointer-key identity.
		copyKeys := v.Type().Key().Implements(reflect.TypeFor[encoding.TextMarshaler]())
		for it := v.MapRange(); it.Next(); {
			key := it.Key()
			if copyKeys {
				key = copyLogValue(key, seen)
			}
			out.SetMapIndex(key, copyLogValue(it.Value(), seen))
		}
		return out
	case reflect.Slice:
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		seen[ref] = out
		copyLogElements(out, v, seen)
		return out
	default:
		out := reflect.New(v.Type().Elem()).Convert(v.Type())
		seen[ref] = out
		out.Elem().Set(copyLogValue(v.Elem(), seen))
		return out
	}
}

func copyLogElements(out, v reflect.Value, seen map[logReference]reflect.Value) {
	if v.Type().Elem().Kind() == reflect.Uint8 {
		reflect.Copy(out, v)
		return
	}
	for i := range v.Len() {
		out.Index(i).Set(copyLogValue(v.Index(i), seen))
	}
}
