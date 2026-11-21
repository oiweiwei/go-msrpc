package reflect

import (
	"context"
	"fmt"
	"github.com/oiweiwei/go-msrpc/ndr"
)

// CheckValue function checks that v is a value of the type: a Go primitive of the exact type
// of the kind, a *Struct of the type, a []any of the right length of values of the element
// type, nil or a value of the referent type for a pointer.
func CheckValue(t *TypeDesc, v any) error {

	switch {
	case t.Kind.IsPrimitive():
		if IsPrimitiveValue(t.Kind, v) {
			return nil
		}
		return fmt.Errorf("ndr: %T where %s is needed (%s)", v, t.Kind, t.name())

	case t.Kind == KindStruct:
		s, ok := v.(*Struct)
		if !ok || s == nil || s.desc != t {
			return fmt.Errorf("ndr: %T where a struct %s is needed", v, t.name())
		}
		return nil

	case t.Kind == KindArray:
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("ndr: %T where an array %s is needed", v, t.name())
		}
		if len(a) != t.Len {
			return fmt.Errorf("ndr: array of %d elements where %d are needed (%s)", len(a), t.Len, t.name())
		}
		for i := range a {
			if err := CheckValue(t.Elem, a[i]); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil

	case t.Kind == KindPointer:
		if v == nil {
			return nil
		}
		return CheckValue(t.Elem, v)
	}

	return fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}

// IsPrimitiveValue function returns true if v is the Go value of the primitive kind.
func IsPrimitiveValue(k Kind, v any) bool {
	switch v.(type) {
	case bool:
		return k == KindBool
	case int8:
		return k == KindInt8
	case uint8:
		return k == KindUint8
	case int16:
		return k == KindInt16
	case uint16:
		return k == KindUint16
	case int32:
		return k == KindInt32
	case uint32:
		return k == KindUint32
	case int64:
		return k == KindInt64
	case uint64:
		return k == KindUint64
	case float32:
		return k == KindFloat32
	case float64:
		return k == KindFloat64
	case ndr.Int3264:
		return k == KindInt3264
	case ndr.Uint3264:
		return k == KindUint3264
	}
	return false
}

// WritePrimitive function writes the primitive value of the kind; nil is the zero value.
func WritePrimitive(w ndr.Writer, k Kind, v any) error {
	if v == nil {
		v = k.Zero()
	}
	if !IsPrimitiveValue(k, v) {
		return fmt.Errorf("ndr: %T where %s is needed", v, k)
	}
	return w.WriteData(v)
}

// ReadPrimitive function reads a primitive value of the kind.
func ReadPrimitive(r ndr.Reader, k Kind) (any, error) {
	var (
		v   any
		ptr any
	)
	switch k {
	case KindBool:
		ptr = new(bool)
	case KindInt8:
		ptr = new(int8)
	case KindUint8:
		ptr = new(uint8)
	case KindInt16:
		ptr = new(int16)
	case KindUint16:
		ptr = new(uint16)
	case KindInt32:
		ptr = new(int32)
	case KindUint32:
		ptr = new(uint32)
	case KindInt64:
		ptr = new(int64)
	case KindUint64:
		ptr = new(uint64)
	case KindFloat32:
		ptr = new(float32)
	case KindFloat64:
		ptr = new(float64)
	case KindInt3264:
		ptr = new(ndr.Int3264)
	case KindUint3264:
		ptr = new(ndr.Uint3264)
	default:
		return nil, fmt.Errorf("ndr: %s is not a primitive", k)
	}
	if err := r.ReadData(ptr); err != nil {
		return nil, err
	}
	switch p := ptr.(type) {
	case *bool:
		v = *p
	case *int8:
		v = *p
	case *uint8:
		v = *p
	case *int16:
		v = *p
	case *uint16:
		v = *p
	case *int32:
		v = *p
	case *uint32:
		v = *p
	case *int64:
		v = *p
	case *uint64:
		v = *p
	case *float32:
		v = *p
	case *float64:
		v = *p
	case *ndr.Int3264:
		v = *p
	case *ndr.Uint3264:
		v = *p
	}
	return v, nil
}

// WriteValue function writes the value v of the type t. A nil value is the zero value of
// the type, except for a pointer, where it is the null pointer.
func WriteValue(ctx context.Context, w ndr.Writer, t *TypeDesc, v any) error {

	switch {
	case t.Kind.IsPrimitive():
		return WritePrimitive(w, t.Kind, v)

	case t.Kind == KindStruct:
		s, _ := v.(*Struct)
		if v == nil {
			s = NewStruct(t)
		} else if s == nil || s.desc != t {
			return fmt.Errorf("ndr: %T where a struct %s is needed", v, t.name())
		}
		return s.MarshalNDR(ctx, w)

	case t.Kind == KindArray:
		a, ok := v.([]any)
		if v != nil && !ok {
			return fmt.Errorf("ndr: %T where an array %s is needed", v, t.name())
		}
		if len(a) != t.Len {
			return fmt.Errorf("ndr: array of %d elements where %d are needed (%s)", len(a), t.Len, t.name())
		}
		for i := range a {
			if err := WriteValue(ctx, w, t.Elem, a[i]); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil

	case t.Kind == KindPointer:
		if v == nil {
			return w.WritePointer(nil)
		}
		// the referent is written after the struct it is a member of, with the deferred data.
		return w.WritePointer(v, ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error {
			return WriteValue(ctx, w, t.Elem, v)
		}))
	}

	return fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}

// ReadValue function reads a value of the type t into dst. The referent of a pointer is read
// later, with the deferred data: dst must stay valid until the whole message is read.
func ReadValue(ctx context.Context, r ndr.Reader, t *TypeDesc, dst *any) error {

	switch {
	case t.Kind.IsPrimitive():
		v, err := ReadPrimitive(r, t.Kind)
		if err != nil {
			return err
		}
		*dst = v
		return nil

	case t.Kind == KindStruct:
		s := NewStruct(t)
		if err := s.UnmarshalNDR(ctx, r); err != nil {
			return err
		}
		*dst = s
		return nil

	case t.Kind == KindArray:
		a := make([]any, t.Len)
		for i := range a {
			if err := ReadValue(ctx, r, t.Elem, &a[i]); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		*dst = a
		return nil

	case t.Kind == KindPointer:
		return r.ReadPointerWithHook(dst, ndr.PointerHook{OnNull: func() { *dst = nil }},
			ndr.UnmarshalNDRFunc(func(ctx context.Context, r ndr.Reader) error {
				return ReadValue(ctx, r, t.Elem, dst)
			}))
	}

	return fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}
