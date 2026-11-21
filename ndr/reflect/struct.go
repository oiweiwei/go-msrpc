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

// MarshalNDR function implements the Marshaler interface.
func (s *Struct) MarshalNDR(ctx context.Context, w ndr.Writer) error {

	t := s.desc

	if t.Align > 1 {
		if err := w.WriteAlign(t.Align); err != nil {
			return err
		}
	}

	for i, f := range t.Fields {
		if f.Ignore {
			continue
		}
		if err := WriteValue(ctx, w, f.Type, s.vals[i]); err != nil {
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

	if t.Align > 1 {
		if err := r.ReadAlign(t.Align); err != nil {
			return err
		}
	}

	for i, f := range t.Fields {
		if f.Ignore {
			continue
		}
		if err := ReadValue(ctx, r, f.Type, &s.vals[i]); err != nil {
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
