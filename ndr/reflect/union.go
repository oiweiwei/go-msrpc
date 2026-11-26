package reflect

import (
	"context"
	"fmt"

	"github.com/oiweiwei/go-msrpc/ndr"
)

// Union is a union value described by a TypeDesc: the discriminant and the value of the arm
// that it selects. The value of an arm is a value of the type of the arm (nil if it has none).
type Union struct {
	desc *TypeDesc
	sw   any
	val  any
}

// NewUnion function returns a union of the type t (of kind KindUnion), the discriminant is zero.
func NewUnion(t *TypeDesc) *Union {
	u := &Union{desc: t}
	if t.Switch != nil {
		u.sw = t.Switch.New()
	}
	return u
}

// Desc function returns the type of the union.
func (u *Union) Desc() *TypeDesc { return u.desc }

// Switch function returns the discriminant: for a union that is not encapsulated the one that
// was read last.
func (u *Union) Switch() any { return u.sw }

// Value function returns the value of the arm.
func (u *Union) Value() any { return u.val }

// Select function sets the discriminant and the value of the arm it selects; the value must be
// one of the type of the arm, nil if the arm has none.
func (u *Union) Select(sw, v any) error {
	n, err := Int64Of(sw)
	if err != nil {
		return err
	}
	if !IsPrimitiveValue(u.desc.Switch.Kind, sw) {
		return fmt.Errorf("ndr: %T where %s is needed as the discriminant of %s", sw, u.desc.Switch.Kind, u.desc.name())
	}
	c := u.desc.CaseFor(n)
	switch {
	case c == nil || c.Type == nil:
		if v != nil {
			return fmt.Errorf("ndr: %s has no arm for the discriminant %d", u.desc.name(), n)
		}
	default:
		if err := CheckValue(c.Type, v); err != nil {
			return fmt.Errorf("%s.%s: %w", u.desc.name(), c.Name, err)
		}
	}
	u.sw, u.val = sw, v
	return nil
}

// MarshalNDR function implements the Marshaler interface for an encapsulated union.
func (u *Union) MarshalNDR(ctx context.Context, w ndr.Writer) error {
	if !u.desc.Encapsulated {
		return fmt.Errorf("ndr: the discriminant of %s is not in the union: use MarshalUnion", u.desc.name())
	}
	return u.MarshalUnion(ctx, w, u.sw)
}

// UnmarshalNDR function implements the Unmarshaler interface for an encapsulated union.
func (u *Union) UnmarshalNDR(ctx context.Context, r ndr.Reader) error {
	if !u.desc.Encapsulated {
		return fmt.Errorf("ndr: the discriminant of %s is not in the union: use UnmarshalUnion", u.desc.name())
	}
	return u.UnmarshalUnion(ctx, r, nil)
}

// MarshalUnion function writes the union for the discriminant sw: for a union that is not
// encapsulated it is the value of the member of the struct.
func (u *Union) MarshalUnion(ctx context.Context, w ndr.Writer, sw any) error {

	t := u.desc

	n, err := Int64Of(sw)
	if err != nil {
		return err
	}
	if sw, err = FromUint64(t.Switch, uint64(n)); err != nil {
		return err
	}

	if t.Align > 1 {
		if err := w.WriteUnionAlign(t.Align); err != nil {
			return err
		}
	}
	switch {
	case t.Encapsulated:
		err = w.WriteData(sw)
	case t.Switch.Enum:
		err = w.WriteSwitch(ndr.Enum(sw))
	default:
		err = w.WriteSwitch(sw)
	}
	if err != nil {
		return err
	}
	if t.Align > 1 {
		if err := w.WriteUnionAlign(t.Align); err != nil {
			return err
		}
	}

	c := t.CaseFor(n)
	if c == nil || c.Type == nil {
		return nil
	}
	if err := WriteValue(ctx, w, c.Type, u.val, nil); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	return nil
}

// UnmarshalUnion function reads the union; the discriminant that was read is the one that
// selects the arm, sw (the value of the member of the struct) is not used.
func (u *Union) UnmarshalUnion(ctx context.Context, r ndr.Reader, sw any) error {

	t := u.desc

	if t.Align > 1 {
		if err := r.ReadUnionAlign(t.Align); err != nil {
			return err
		}
	}

	var err error
	switch {
	case t.Encapsulated:
		sw, err = ReadPrimitive(r, t.Switch.Kind)
	case t.Switch.Enum:
		sw, err = ReadEnum(r, t.Switch.Kind)
	default:
		sw, err = ReadSwitch(r, t.Switch.Kind)
	}
	if err != nil {
		return err
	}
	if t.Align > 1 {
		if err := r.ReadUnionAlign(t.Align); err != nil {
			return err
		}
	}

	n, err := Int64Of(sw)
	if err != nil {
		return err
	}

	u.sw, u.val = sw, nil

	c := t.CaseFor(n)
	if c == nil {
		return fmt.Errorf("ndr: unsupported switch case value %d of %s", n, t.name())
	}
	if c.Type == nil {
		return nil
	}
	if err := ReadValue(ctx, r, c.Type, &u.val, nil); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	return nil
}
