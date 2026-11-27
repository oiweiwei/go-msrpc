package reflect

import (
	"context"
	"fmt"
	"github.com/oiweiwei/go-msrpc/ndr"
	"strings"
	"unicode/utf16"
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

	case t.Kind == KindUnion:
		u, ok := v.(*Union)
		if !ok || u == nil || u.desc != t {
			return fmt.Errorf("ndr: %T where a union %s is needed", v, t.name())
		}
		return nil

	case t.Kind == KindString:
		if _, ok := v.(string); !ok {
			return fmt.Errorf("ndr: %T where a string is needed (%s)", v, t.name())
		}
		return nil

	case t.Kind == KindArray:
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("ndr: %T where an array %s is needed", v, t.name())
		}
		if t.Size == nil && t.Length == nil && len(a) != t.Len {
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

// WriteEnum function writes an enumeration value of the kind (Uint16 or Uint32); nil is zero.
func WriteEnum(w ndr.Writer, k Kind, v any) error {
	if v == nil {
		v = k.Zero()
	}
	if !IsPrimitiveValue(k, v) {
		return fmt.Errorf("ndr: %T where %s is needed", v, k)
	}
	return w.WriteEnum(v)
}

// ReadPrimitive function reads a primitive value of the kind.
func ReadPrimitive(r ndr.Reader, k Kind) (any, error) { return readPrimitive(r, k, r.ReadData) }

// ReadEnum function reads an enumeration of the kind (Uint16 or Uint32).
func ReadEnum(r ndr.Reader, k Kind) (any, error) { return readPrimitive(r, k, r.ReadEnum) }

// ReadSwitch function reads a discriminant of the kind.
func ReadSwitch(r ndr.Reader, k Kind) (any, error) { return readPrimitive(r, k, r.ReadSwitch) }

func readPrimitive(r ndr.Reader, k Kind, read func(any) error) (any, error) {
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
	if err := read(ptr); err != nil {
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
// the type, except for a pointer, where it is the null pointer. The scope is the struct the value
// is a member of (nil if none): the sizes of conformant arrays are its members.
func WriteValue(ctx context.Context, w ndr.Writer, t *TypeDesc, v any, scope *Struct) error {

	switch {
	case t.Kind.IsPrimitive():
		if t.Enum {
			return WriteEnum(w, t.Kind, v)
		}
		return WritePrimitive(w, t.Kind, v)

	case t.Kind == KindUnion:
		u, _ := v.(*Union)
		if v == nil {
			u = NewUnion(t)
		} else if u == nil || u.desc != t {
			return fmt.Errorf("ndr: %T where a union %s is needed", v, t.name())
		}
		if t.Encapsulated {
			return u.MarshalNDR(ctx, w)
		}
		sw, ok := scope.Field(t.SwitchIs)
		if !ok {
			return fmt.Errorf("ndr: the discriminant %q of %s is not a member of the struct", t.SwitchIs, t.name())
		}
		return u.MarshalUnion(ctx, w, sw)

	case t.Kind == KindString:
		s, ok := v.(string)
		if v != nil && !ok {
			return fmt.Errorf("ndr: %T where a string is needed (%s)", v, t.name())
		}
		return WriteString(ctx, w, t, s)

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
		if t.Size == nil && t.Length != nil {
			// a fixed array that is varying: the length is not more than the size.
			length, err := t.Length.Eval(scope)
			if err != nil {
				return err
			}
			if length > uint64(t.Len) {
				length = uint64(t.Len)
			}
			if err := WriteVarying(w, length); err != nil {
				return err
			}
			return WriteElems(ctx, w, t, a, length, scope)
		}
		if t.Size == nil {
			if len(a) != t.Len {
				return fmt.Errorf("ndr: array of %d elements where %d are needed (%s)", len(a), t.Len, t.name())
			}
			return WriteElems(ctx, w, t, a, uint64(t.Len), scope)
		}
		size, err := t.Size.Eval(scope)
		if err != nil {
			return err
		}
		if err := w.WriteSize(size); err != nil {
			return err
		}
		if t.Length != nil {
			length, err := t.Length.Eval(scope)
			if err != nil {
				return err
			}
			if length > size {
				length = size
			}
			if err := WriteVarying(w, length); err != nil {
				return err
			}
			size = length
		}
		return WriteElems(ctx, w, t, a, size, scope)

	case t.Kind == KindPointer:
		if v == nil && t.Elem.Kind == KindArray && t.Elem.Size != nil {
			// a nil array of a size that is not zero is memory that was allocated and
			// is zero: the pointer is there.
			size, err := t.Elem.Size.Eval(scope)
			if err != nil {
				return err
			}
			if size > 0 {
				v = []any(nil)
			}
		}
		if v == nil {
			return w.WritePointer(nil)
		}
		// the referent is written after the struct it is a member of, with the deferred data.
		return w.WritePointer(v, ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error {
			return WriteValue(ctx, w, t.Elem, v, scope)
		}))
	}

	return fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}

// WriteElems function writes the elements of the array t: the first size of a, then zero
// elements if a is shorter, nothing of what is longer.
func WriteElems(ctx context.Context, w ndr.Writer, t *TypeDesc, a []any, size uint64, scope *Struct) error {
	for i := range a {
		if uint64(i) >= size {
			return nil
		}
		if err := WriteValue(ctx, w, t.Elem, a[i], scope); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	for i := uint64(len(a)); i < size; i++ {
		if err := WriteValue(ctx, w, t.Elem, t.Elem.New(), scope); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	return nil
}

// WriteString function writes a string (the size words and the characters) with the helpers of
// the runtime.
func WriteString(ctx context.Context, w ndr.Writer, t *TypeDesc, s string) error {
	if t.StrLen > 0 {
		return writeFixedString(w, t, s)
	}
	switch {
	case t.CharSize == 2 && t.Terminated:
		return ndr.WriteUTF16NString(ctx, w, s)
	case t.CharSize == 2:
		return ndr.WriteUTF16String(ctx, w, s)
	case t.Terminated:
		return ndr.WriteCharNString(ctx, w, s)
	}
	return ndr.WriteCharString(ctx, w, s)
}

// ReadString function reads a string, see WriteString.
func ReadString(ctx context.Context, r ndr.Reader, t *TypeDesc) (string, error) {
	if t.StrLen > 0 {
		return readFixedString(r, t)
	}
	var (
		s   string
		err error
	)
	switch {
	case t.CharSize == 2 && t.Terminated:
		err = ndr.ReadUTF16NString(ctx, r, &s)
	case t.CharSize == 2:
		err = ndr.ReadUTF16String(ctx, r, &s)
	case t.Terminated:
		err = ndr.ReadCharNString(ctx, r, &s)
	default:
		err = ndr.ReadCharString(ctx, r, &s)
	}
	return s, err
}

// ReadValue function reads a value of the type t into dst. The referent of a pointer is read
// later, with the deferred data: dst must stay valid until the whole message is read. The scope
// is the struct the value is a member of, see WriteValue.
func ReadValue(ctx context.Context, r ndr.Reader, t *TypeDesc, dst *any, scope *Struct) error {

	switch {
	case t.Kind.IsPrimitive():
		var (
			v   any
			err error
		)
		if t.Enum {
			v, err = ReadEnum(r, t.Kind)
		} else {
			v, err = ReadPrimitive(r, t.Kind)
		}
		if err != nil {
			return err
		}
		*dst = v
		return nil

	case t.Kind == KindUnion:
		u := NewUnion(t)
		if t.Encapsulated {
			if err := u.UnmarshalNDR(ctx, r); err != nil {
				return err
			}
		} else {
			if scope == nil {
				return fmt.Errorf("ndr: the discriminant %q of %s is not a member of the struct", t.SwitchIs, t.name())
			}
			sw, _ := scope.Field(t.SwitchIs)
			if err := u.UnmarshalUnion(ctx, r, sw); err != nil {
				return err
			}
		}
		*dst = u
		return nil

	case t.Kind == KindString:
		s, err := ReadString(ctx, r, t)
		if err != nil {
			return err
		}
		*dst = s
		return nil

	case t.Kind == KindStruct:
		s := NewStruct(t)
		if err := s.UnmarshalNDR(ctx, r); err != nil {
			return err
		}
		*dst = s
		return nil

	case t.Kind == KindArray:
		if t.Size == nil && t.Length != nil {
			length, err := ReadVarying(r)
			if err != nil {
				return err
			}
			return ReadElems(ctx, r, t, length, dst, scope)
		}
		if t.Size == nil {
			return ReadElems(ctx, r, t, uint64(t.Len), dst, scope)
		}
		var size uint64
		if err := r.ReadSize(&size); err != nil {
			return err
		}
		if t.Length != nil {
			// what follows is the number of the elements that were sent.
			length, err := ReadVarying(r)
			if err != nil {
				return err
			}
			return ReadElems(ctx, r, t, length, dst, scope)
		}
		return ReadElems(ctx, r, t, FixSize(t, size, scope), dst, scope)

	case t.Kind == KindPointer:
		hook := ndr.PointerHook{OnNull: func() { *dst = nil }}
		if t.Pointer == PointerFull {
			// a repeated referent id gives the value that was read for the first.
			hook.Full = true
			hook.OnSet = func(first any) {
				if p, ok := first.(*any); ok && p != nil {
					*dst = *p
				}
			}
		}
		return r.ReadPointerWithHook(dst, hook,
			ndr.UnmarshalNDRFunc(func(ctx context.Context, r ndr.Reader) error {
				return ReadValue(ctx, r, t.Elem, dst, scope)
			}))
	}

	return fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}

// WriteVarying function writes the offset (zero) and the length of the transmitted elements of
// a varying array.
func WriteVarying(w ndr.Writer, length uint64) error {
	if err := w.WriteSize(0); err != nil {
		return err
	}
	return w.WriteSize(length)
}

// ReadVarying function reads the offset and the length of a varying array and returns the
// length; the offset is not used: the elements are read from the beginning.
func ReadVarying(r ndr.Reader) (uint64, error) {
	var offset, length uint64
	if err := r.ReadSize(&offset); err != nil {
		return 0, err
	}
	return length, r.ReadSize(&length)
}

// FixSize function returns the size of a conformant array that was read: in the opaque mode the
// size words are not on the wire and read as zero, the size is then the one of the members.
func FixSize(t *TypeDesc, size uint64, scope *Struct) uint64 {
	if size == 0 {
		if n, err := t.Size.Eval(scope); err == nil && int64(n) > 0 {
			return n
		}
	}
	return size
}

// ReadElems function reads size elements of the array t into dst; the size is checked
// against what is left to read.
func ReadElems(ctx context.Context, r ndr.Reader, t *TypeDesc, size uint64, dst *any, scope *Struct) error {
	if size > uint64(r.Len()) {
		return fmt.Errorf("ndr: buffer overflow for size %d of an array (%s)", size, t.name())
	}
	a := make([]any, size)
	for i := range a {
		if err := ReadValue(ctx, r, t.Elem, &a[i], scope); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	*dst = a
	return nil
}

// writeFixedString writes the string of a fixed array of characters: a varying string, the offset
// (zero), the number of characters that follow with the terminator, then the characters. The
// string ends at its first zero character and is cut to what the array holds, the terminator
// included.
func writeFixedString(w ndr.Writer, t *TypeDesc, s string) error {

	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}

	var wide []uint16
	var narrow []byte
	n := 0
	if t.CharSize == 2 {
		wide = utf16.Encode([]rune(s))
		if len(wide) > t.StrLen-1 {
			wide = wide[:t.StrLen-1]
		}
		wide = append(wide, 0)
		n = len(wide)
	} else {
		narrow = []byte(s)
		if len(narrow) > t.StrLen-1 {
			narrow = narrow[:t.StrLen-1]
		}
		narrow = append(narrow, 0)
		n = len(narrow)
	}

	if err := WriteVarying(w, uint64(n)); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		var err error
		if t.CharSize == 2 {
			err = w.WriteData(wide[i])
		} else {
			err = w.WriteData(narrow[i])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// readFixedString reads the string of a fixed array of characters, see writeFixedString: as many
// characters as the length says, without the terminators.
func readFixedString(r ndr.Reader, t *TypeDesc) (string, error) {

	n, err := ReadVarying(r)
	if err != nil {
		return "", err
	}
	if n > uint64(r.Len()) {
		return "", fmt.Errorf("ndr: buffer overflow for size %d of a string (%s)", n, t.name())
	}

	if t.CharSize == 2 {
		buf := make([]uint16, n)
		for i := range buf {
			if err := r.ReadData(&buf[i]); err != nil {
				return "", err
			}
		}
		return strings.TrimRight(string(utf16.Decode(buf)), ndr.ZeroString), nil
	}

	buf := make([]byte, n)
	for i := range buf {
		if err := r.ReadData(&buf[i]); err != nil {
			return "", err
		}
	}
	return strings.TrimRight(string(buf), ndr.ZeroString), nil
}
