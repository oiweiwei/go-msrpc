package reflect

import (
	"fmt"
	"math"
	stdreflect "reflect"

	"github.com/oiweiwei/go-msrpc/ndr"
)

// Coerce function converts a plain value to the value of the type t that the engine takes. A plain
// value is what a program or a JSON document has at hand: any Go integer or float for a primitive
// (range-checked), a map[string]any for a struct, a slice of any element type for an array,
// map[string]any{"switch": sw, "value": arm} for a union, nil for a null pointer. The values that are
// the canonical ones (*Struct, *Union) are accepted as they are.
func Coerce(t *TypeDesc, v any) (any, error) {

	switch {

	case t.Kind.IsPrimitive():
		return coercePrimitive(t.Kind, v)

	case t.Kind == KindString:
		if v == nil {
			return "", nil
		}
		if s, ok := v.(string); ok {
			return s, nil
		}
		return nil, fmt.Errorf("ndr: %T where a string is needed", v)

	case t.Kind == KindStruct:
		switch x := v.(type) {
		case nil:
			return NewStruct(t), nil
		case *Struct:
			if x != nil && x.desc == t {
				return x, nil
			}
		case map[string]any:
			return fromMap(t, x)
		}
		return nil, fmt.Errorf("ndr: %T where a struct %s is needed", v, t.name())

	case t.Kind == KindArray:
		if v == nil {
			return t.New(), nil
		}
		rv := stdreflect.ValueOf(v)
		if rv.Kind() != stdreflect.Slice && rv.Kind() != stdreflect.Array {
			return nil, fmt.Errorf("ndr: %T where an array is needed", v)
		}
		if t.Size == nil && rv.Len() != t.Len {
			return nil, fmt.Errorf("ndr: array of %d elements where %d are needed (%s)", rv.Len(), t.Len, t.name())
		}
		a := make([]any, rv.Len())
		for i := range a {
			e, err := Coerce(t.Elem, rv.Index(i).Interface())
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			a[i] = e
		}
		return a, nil

	case t.Kind == KindPointer:
		if v == nil {
			return nil, nil
		}
		return Coerce(t.Elem, v)

	case t.Kind == KindUnion:
		switch x := v.(type) {
		case nil:
			return NewUnion(t), nil
		case *Union:
			if x != nil && x.desc == t {
				return x, nil
			}
		case map[string]any:
			return fromUnionMap(t, x)
		}
		return nil, fmt.Errorf("ndr: %T where a union %s is needed", v, t.name())
	}

	return nil, fmt.Errorf("ndr: unsupported kind %s", t.Kind)
}

func fromMap(t *TypeDesc, m map[string]any) (*Struct, error) {
	s := NewStruct(t)
	for name, v := range m {
		i := t.FieldIndex(name)
		if i < 0 {
			return nil, fmt.Errorf("ndr: %s has no member %q", t.name(), name)
		}
		if t.Fields[i].Ignore {
			return nil, fmt.Errorf("ndr: member %s.%s is not on the wire", t.name(), name)
		}
		c, err := Coerce(t.Fields[i].Type, v)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.name(), name, err)
		}
		s.vals[i] = c
	}
	return s, nil
}

func fromUnionMap(t *TypeDesc, m map[string]any) (*Union, error) {
	u := NewUnion(t)
	sw, ok := m["switch"]
	if !ok {
		return nil, fmt.Errorf("ndr: the union %s needs a \"switch\"", t.name())
	}
	for k := range m {
		if k != "switch" && k != "value" {
			return nil, fmt.Errorf("ndr: the union %s has no %q, only \"switch\" and \"value\"", t.name(), k)
		}
	}
	sw, err := coercePrimitive(t.Switch.Kind, sw)
	if err != nil {
		return nil, fmt.Errorf("%s.switch: %w", t.name(), err)
	}
	n, _ := Int64Of(sw)

	var arm any
	if c := t.CaseFor(n); c != nil && c.Type != nil {
		if arm, err = Coerce(c.Type, m["value"]); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.name(), c.Name, err)
		}
	}
	return u, u.Select(sw, arm)
}

// coercePrimitive converts any Go number (or bool) to the primitive of the kind, if the value fits.
func coercePrimitive(k Kind, v any) (any, error) {

	if v == nil {
		return k.Zero(), nil
	}
	if IsPrimitiveValue(k, v) {
		return v, nil
	}

	if b, ok := v.(bool); ok {
		return nil, fmt.Errorf("ndr: %v where %s is needed", b, k)
	}

	var (
		i   int64
		u   uint64
		f   float64
		neg bool
		flt bool
	)
	rv := stdreflect.ValueOf(v)
	switch rv.Kind() {
	case stdreflect.Int, stdreflect.Int8, stdreflect.Int16, stdreflect.Int32, stdreflect.Int64:
		i = rv.Int()
		neg, u = i < 0, uint64(i)
		f = float64(i)
	case stdreflect.Uint, stdreflect.Uint8, stdreflect.Uint16, stdreflect.Uint32, stdreflect.Uint64:
		u = rv.Uint()
		i, f = int64(u), float64(u)
		if u > math.MaxInt64 {
			i = math.MaxInt64 // out of range of every signed kind
		}
	case stdreflect.Float32, stdreflect.Float64:
		f, flt = rv.Float(), true
	default:
		return nil, fmt.Errorf("ndr: %T where %s is needed", v, k)
	}

	switch k {
	case KindFloat32:
		return float32(f), nil
	case KindFloat64:
		return f, nil
	}

	if flt {
		if f != math.Trunc(f) {
			return nil, fmt.Errorf("ndr: %v is not an integer (%s)", f, k)
		}
		if f < 0 {
			neg, i = true, int64(f)
		} else {
			u, i = uint64(f), int64(f)
		}
	}

	unsigned := func(max uint64) (uint64, error) {
		if neg || u > max {
			return 0, fmt.Errorf("ndr: %v does not fit %s", v, k)
		}
		return u, nil
	}
	signed := func(min, max int64) (int64, error) {
		if (!neg && u > uint64(max)) || (neg && i < min) {
			return 0, fmt.Errorf("ndr: %v does not fit %s", v, k)
		}
		return i, nil
	}

	var err error
	switch k {
	case KindInt8:
		var n int64
		n, err = signed(math.MinInt8, math.MaxInt8)
		return int8(n), err
	case KindUint8:
		var n uint64
		n, err = unsigned(math.MaxUint8)
		return uint8(n), err
	case KindInt16:
		var n int64
		n, err = signed(math.MinInt16, math.MaxInt16)
		return int16(n), err
	case KindUint16:
		var n uint64
		n, err = unsigned(math.MaxUint16)
		return uint16(n), err
	case KindInt32:
		var n int64
		n, err = signed(math.MinInt32, math.MaxInt32)
		return int32(n), err
	case KindUint32, KindUint3264:
		var n uint64
		n, err = unsigned(math.MaxUint32)
		if k == KindUint3264 {
			return ndr.Uint3264(n), err
		}
		return uint32(n), err
	case KindInt64:
		var n int64
		n, err = signed(math.MinInt64, math.MaxInt64)
		return n, err
	case KindUint64:
		var n uint64
		n, err = unsigned(math.MaxUint64)
		return n, err
	case KindInt3264:
		var n int64
		n, err = signed(math.MinInt32, math.MaxInt32)
		return ndr.Int3264(n), err
	}
	return nil, fmt.Errorf("ndr: %T where %s is needed", v, k)
}

// FromMap function builds the struct of the type t from a map of plain values, see Coerce.
func FromMap(t *TypeDesc, m map[string]any) (*Struct, error) {
	if t.Kind != KindStruct {
		return nil, fmt.Errorf("ndr: %s is not a struct", t.name())
	}
	return fromMap(t, m)
}

// ToMap function returns the members of the struct by name as plain values, see Plain.
func (s *Struct) ToMap() map[string]any {
	m := make(map[string]any, len(s.vals))
	for i, f := range s.desc.Fields {
		if !f.Ignore {
			m[f.Name] = Plain(s.vals[i])
		}
	}
	return m
}

// Plain function converts a value of the engine to a plain one: a *Struct to a map[string]any,
// a *Union to map[string]any{"switch": sw, "value": arm}; the arrays and what is in them are
// converted, the rest is as it is.
func Plain(v any) any {
	switch x := v.(type) {
	case *Struct:
		if x == nil {
			return nil
		}
		return x.ToMap()
	case *Union:
		if x == nil {
			return nil
		}
		return map[string]any{"switch": x.sw, "value": Plain(x.val)}
	case []any:
		if x == nil {
			return x
		}
		a := make([]any, len(x))
		for i := range x {
			a[i] = Plain(x[i])
		}
		return a
	}
	return v
}
