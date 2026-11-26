package reflect

import (
	"context"
	"fmt"
	"github.com/oiweiwei/go-msrpc/ndr"
)

// Struct is a structure value described by a TypeDesc: the values of its members are held in
// the order of the wire. A Struct is created by NewStruct, with every member zero, and
// is a Marshaler and an Unmarshaler, so it can be a member of a generated structure and
// the other way round.
type Struct struct {
	desc *TypeDesc
	vals []any
}

// NewStruct function returns a struct of the type t (which must be of kind KindStruct)
// with every member zero.
func NewStruct(t *TypeDesc) *Struct {
	s := &Struct{desc: t, vals: make([]any, len(t.Fields))}
	for i, f := range t.Fields {
		if !f.Ignore {
			s.vals[i] = f.Type.New()
		}
	}
	return s
}

// Desc function returns the type of the struct.
func (s *Struct) Desc() *TypeDesc { return s.desc }

// Len function returns the number of members (those that are not on the wire included).
func (s *Struct) Len() int { return len(s.vals) }

// Get function returns the value of the i-th member.
func (s *Struct) Get(i int) any { return s.vals[i] }

// Set function sets the value of the i-th member; the value must be one of the type of
// the member (see CheckValue).
func (s *Struct) Set(i int, v any) error {
	if i < 0 || i >= len(s.vals) {
		return fmt.Errorf("ndr: %s has no member %d", s.desc.name(), i)
	}
	f := s.desc.Fields[i]
	if f.Ignore {
		return fmt.Errorf("ndr: member %s.%s is not on the wire", s.desc.name(), f.Name)
	}
	if err := CheckValue(f.Type, v); err != nil {
		return fmt.Errorf("%s.%s: %w", s.desc.name(), f.Name, err)
	}
	s.vals[i] = v
	return nil
}

// Field function returns the value of the member with the name.
func (s *Struct) Field(name string) (any, bool) {
	if s == nil {
		return nil, false
	}
	i := s.desc.FieldIndex(name)
	if i < 0 {
		return nil, false
	}
	return s.vals[i], true
}

// SetField function sets the value of the member with the name, see Set.
func (s *Struct) SetField(name string, v any) error {
	i := s.desc.FieldIndex(name)
	if i < 0 {
		return fmt.Errorf("ndr: %s has no member %q", s.desc.name(), name)
	}
	return s.Set(i, v)
}

// Range function calls f for every member in order, until f returns false.
func (s *Struct) Range(f func(FieldDesc, any) bool) {
	for i, fd := range s.desc.Fields {
		if !f(fd, s.vals[i]) {
			return
		}
	}
}

// SizeInfo function returns the size words of a conformant struct: the number of elements of
// the array that ends it, or what the conformant struct that ends it has. It is nil for a struct
// that is not conformant.
func (s *Struct) SizeInfo() ([]uint64, error) {

	i := s.desc.TailIndex()
	if s.desc.Dims() == 0 {
		return nil, nil
	}

	f := s.desc.Fields[i]
	if f.Type.Kind == KindStruct {
		return s.vals[i].(*Struct).SizeInfo()
	}

	n, err := f.Type.Size.Eval(s)
	if err != nil {
		return nil, err
	}
	return []uint64{n}, nil
}

// PreparePayload function sets the members that hold the number of elements of arrays to the
// length of the array if the array is there and the member is zero, as the generated code does
// before it writes a struct.
func (s *Struct) PreparePayload() error {

	for i, f := range s.desc.Fields {

		if f.Ignore {
			continue
		}

		t, v := f.Type, s.vals[i]
		if t.Kind == KindPointer {
			t = t.Elem
		}
		if t.Kind == KindStruct {
			if inner, ok := v.(*Struct); ok && inner != nil {
				if err := inner.PreparePayload(); err != nil {
					return err
				}
			}
			continue
		}
		a, ok := v.([]any)
		if t.Kind != KindArray || t.Size == nil || t.Size.Func != nil || !ok || a == nil {
			continue
		}

		for _, b := range []*Bound{t.Size, t.Length} {
			if b == nil || b.Func != nil {
				continue
			}
			j := s.desc.FieldIndex(b.Field)
			if n, err := Uint64Of(s.vals[j]); err != nil || n != 0 {
				continue
			}
			size, err := FromUint64(s.desc.Fields[j].Type, uint64(len(a)))
			if err != nil {
				return err
			}
			s.vals[j] = size
		}
	}
	return nil
}

// FromUint64 function returns n as a value of the type t, which is a primitive of an
// integer kind (or a pointer to one).
func FromUint64(t *TypeDesc, n uint64) (any, error) {
	if t.Kind == KindPointer {
		t = t.Elem
	}
	switch t.Kind {
	case KindInt8:
		return int8(n), nil
	case KindUint8:
		return uint8(n), nil
	case KindInt16:
		return int16(n), nil
	case KindUint16:
		return uint16(n), nil
	case KindInt32:
		return int32(n), nil
	case KindUint32:
		return uint32(n), nil
	case KindInt64:
		return int64(n), nil
	case KindUint64:
		return n, nil
	case KindInt3264:
		return ndr.Int3264(n), nil
	case KindUint3264:
		return ndr.Uint3264(n), nil
	}
	return nil, fmt.Errorf("ndr: %s is not an integer", t.Kind)
}

// MarshalNDR function implements the Marshaler interface.
func (s *Struct) MarshalNDR(ctx context.Context, w ndr.Writer) error {

	t := s.desc

	if err := s.PreparePayload(); err != nil {
		return err
	}

	// the size words of a conformant struct precede it, once, for the outermost one.
	sizeInfo, ok := ctx.Value(ndr.SizeInfo).([]uint64)
	if t.Dims() > 0 && !ok {
		var err error
		if sizeInfo, err = s.SizeInfo(); err != nil {
			return err
		}
		for _, sz := range sizeInfo {
			if err := w.WriteSize(sz); err != nil {
				return err
			}
		}
		ctx = context.WithValue(ctx, ndr.SizeInfo, sizeInfo)
	}

	if t.Align > 1 && !t.Params {
		if err := w.WriteAlign(t.Align); err != nil {
			return err
		}
	}

	tail := -1
	if t.Dims() > 0 {
		tail = t.TailIndex()
	}

	for i, f := range t.Fields {
		if f.Ignore {
			continue
		}
		var err error
		if i == tail && f.Type.Kind == KindArray {
			// the size of the array that ends the struct was written in front of it.
			a, _ := s.vals[i].([]any)
			if f.Type.Length != nil {
				// the length that is sent is not more than the size, and it becomes the
				// size of the elements.
				var length uint64
				if length, err = f.Type.Length.Eval(s); err == nil {
					if length > sizeInfo[0] {
						length = sizeInfo[0]
					} else {
						sizeInfo[0] = length
					}
					err = WriteVarying(w, length)
				}
			}
			if err == nil {
				err = WriteElems(ctx, w, f.Type, a, sizeInfo[0], s)
			}
		} else {
			err = WriteValue(ctx, w, f.Type, s.vals[i], s)
		}
		if err == nil && t.Params {
			// the referents of the pointers of a parameter follow the parameter.
			err = w.WriteDeferred()
		}
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}

	if t.Gap > 1 {
		if err := w.WriteTrailingGap(t.Gap); err != nil {
			return err
		}
	}
	if t.Pad > 1 {
		return w.WriteAlign(t.Pad)
	}
	return nil
}

// UnmarshalNDR function implements the Unmarshaler interface.
func (s *Struct) UnmarshalNDR(ctx context.Context, r ndr.Reader) error {

	t := s.desc

	sizeInfo, ok := ctx.Value(ndr.SizeInfo).([]uint64)
	if dims := t.Dims(); dims > 0 && !ok {
		sizeInfo = make([]uint64, dims)
		for i := range sizeInfo {
			if err := r.ReadSize(&sizeInfo[i]); err != nil {
				return err
			}
		}
		ctx = context.WithValue(ctx, ndr.SizeInfo, sizeInfo)
	}

	if t.Align > 1 && !t.Params {
		if err := r.ReadAlign(t.Align); err != nil {
			return err
		}
	}

	tail := -1
	if t.Dims() > 0 {
		tail = t.TailIndex()
	}

	for i, f := range t.Fields {
		if f.Ignore {
			continue
		}
		var err error
		if i == tail && f.Type.Kind == KindArray {
			size := FixSize(f.Type, sizeInfo[0], s)
			if f.Type.Length != nil {
				size, err = ReadVarying(r)
			}
			if err == nil {
				err = ReadElems(ctx, r, f.Type, size, &s.vals[i], s)
			}
		} else {
			err = ReadValue(ctx, r, f.Type, &s.vals[i], s)
		}
		if err == nil && t.Params {
			err = r.ReadDeferred()
		}
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}

	if t.Gap > 1 {
		if err := r.ReadTrailingGap(t.Gap); err != nil {
			return err
		}
	}
	if t.Pad > 1 {
		return r.ReadAlign(t.Pad)
	}
	return nil
}

// Get function returns the value of the member with the name as a T.
func Get[T any](s *Struct, name string) (T, error) {
	var zero T
	v, ok := s.Field(name)
	if !ok {
		return zero, fmt.Errorf("ndr: %s has no member %q", s.desc.name(), name)
	}
	if v == nil {
		return zero, nil
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("ndr: member %s.%s is a %T, not a %T", s.desc.name(), name, v, zero)
	}
	return t, nil
}

// Set function sets the value of the member with the name.
func Set[T any](s *Struct, name string, v T) error { return s.SetField(name, any(v)) }
