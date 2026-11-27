// Package reflect provides descriptor-backed dynamic values for the NDR encoding: a TypeDesc
// describes a type on the wire, and values of it (Struct, Go primitives, []any, a referent for
// a pointer) are written and read by WriteValue and ReadValue without generated code.
package reflect

import (
	"fmt"
	"github.com/oiweiwei/go-msrpc/ndr"
)

// Kind is the kind of an NDR type described by a TypeDesc.
type Kind uint8

const (
	KindInvalid Kind = iota
	KindBool
	KindInt8
	KindUint8
	KindInt16
	KindUint16
	KindInt32
	KindUint32
	KindInt64
	KindUint64
	KindFloat32
	KindFloat64
	KindInt3264
	KindUint3264
	// KindStruct is a structure: the values are *Struct.
	KindStruct
	// KindArray is an array: the values are []any.
	KindArray
	// KindPointer is a pointer: the value is the referent, nil is the null pointer.
	KindPointer
	// KindUnion is a union: the values are *Union.
	KindUnion
	// KindString is a string of characters written with the size words by the runtime:
	// the values are Go strings.
	KindString
)

var kindNames = [...]string{
	KindInvalid: "invalid", KindBool: "bool",
	KindInt8: "int8", KindUint8: "uint8", KindInt16: "int16", KindUint16: "uint16",
	KindInt32: "int32", KindUint32: "uint32", KindInt64: "int64", KindUint64: "uint64",
	KindFloat32: "float32", KindFloat64: "float64", KindInt3264: "ndr.Int3264", KindUint3264: "ndr.Uint3264",
	KindStruct: "struct", KindArray: "array", KindPointer: "pointer", KindString: "string", KindUnion: "union",
}

// String function returns the name of the kind; for a primitive, the name of the Go type
// that holds its values.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

// IsPrimitive function returns true if the values of the kind are Go primitives.
func (k Kind) IsPrimitive() bool { return k >= KindBool && k <= KindUint3264 }

// Zero function returns the zero value of a primitive kind, nil for any other kind.
func (k Kind) Zero() any {
	switch k {
	case KindBool:
		return false
	case KindInt8:
		return int8(0)
	case KindUint8:
		return uint8(0)
	case KindInt16:
		return int16(0)
	case KindUint16:
		return uint16(0)
	case KindInt32:
		return int32(0)
	case KindUint32:
		return uint32(0)
	case KindInt64:
		return int64(0)
	case KindUint64:
		return uint64(0)
	case KindFloat32:
		return float32(0)
	case KindFloat64:
		return float64(0)
	case KindInt3264:
		return ndr.Int3264(0)
	case KindUint3264:
		return ndr.Uint3264(0)
	}
	return nil
}

// TypeDesc describes an NDR type. It is plain data, filled by whoever knows the type (a
// parser of IDL, a hand-written table) and shared by the values of the type: a TypeDesc must
// not be changed once a value was created from it.
//
// The descriptor says how a value is laid out on the wire, nothing about where it came from:
// expressions of the IDL (size_is, length_is) are not here; the arrays that need them are added
// together with the data they need.
type TypeDesc struct {
	// Kind is the kind of the type.
	Kind Kind
	// Name is the name of the type, for the messages.
	Name string

	// Align is the alignment of a struct, as WriteAlign takes it: a size in bytes, or the symbolic
	// alignment of a pointer (see Writer.WriteAlign). Zero or one is none.
	Align int
	// Gap is the alignment of the trailing gap after the last member of a struct (NDR64 only,
	// see Writer.WriteTrailingGap); zero if the struct has none.
	Gap int
	// Pad is the alignment a struct is padded to after its last member; zero if none.
	Pad int
	// Fields are the members of a struct, in the order of the wire.
	Fields []FieldDesc
	// Params is true for the struct that is the message of an operation: its members are the
	// parameters, each of them is written on its own (a conformant array is written in
	// place, the referents of its pointers follow it), the struct itself has no alignment.
	Params bool

	// Elem is the type of the elements of an array, or of the referent of a pointer.
	Elem *TypeDesc
	// Len is the number of elements of a fixed array.
	Len int
	// Pointer is the kind of a pointer.
	Pointer PointerKind
	// Enum is true for a Uint16 or Uint32 that is an enumeration: it is written with WriteEnum.
	Enum bool

	// Cases are the cases of a union, in the order of the declaration.
	Cases []CaseDesc
	// Switch is the type of the discriminant of a union.
	Switch *TypeDesc
	// Encapsulated is true for a union that carries its discriminant (the union of the IDL that
	// has a switch member of its own); false for a union that is a member of a struct, with
	// the discriminant in another member of it, which SwitchIs names.
	Encapsulated bool
	// SwitchIs is the name of the member of the struct that holds the discriminant of
	// a union that is not encapsulated.
	SwitchIs string
	// Size is the number of elements of a conformant array: nil for a fixed array. A conformant
	// array is either the referent of a pointer, or the last member of a struct.
	Size *Bound
	// Length is the number of the elements of an array that are transmitted (length_is): a varying
	// array, conformant (Size) or fixed (Len), nil if all of its elements are; the offset and the length
	// are written in front of the elements, the length is cut at the size.
	Length *Bound

	// CharSize is the size of a character of a string in bytes: 1 or 2.
	CharSize int
	// StrLen is the size in characters of the fixed array of characters that a string is the value
	// of ([string] char name[8]): the terminator included. The string is a varying string, written
	// with an offset and the number of characters that follow. Zero if the string is not in an
	// array of its own, and the runtime writes it with the size words it needs.
	StrLen int
	// Terminated is true for a string that ends with a zero character ([string] of the IDL).
	Terminated bool
}

// PointerKind is the kind of a pointer.
type PointerKind uint8

const (
	// PointerUnique is a unique pointer, the default.
	PointerUnique PointerKind = iota
	// PointerRef is a reference pointer.
	PointerRef
	// PointerFull is a full pointer: the pointers with the same referent id read alias the
	// referent of the first.
	PointerFull
)

// CaseDesc describes a case of a union.
type CaseDesc struct {
	// Name is the name of the arm.
	Name string
	// Labels are the values of the discriminant that select the case.
	Labels []int64
	// Default is true for the case that is selected by any other value.
	Default bool
	// Type is the type of the arm; nil if the case has no arm.
	Type *TypeDesc
}

// CaseFor function returns the case of a union that the discriminant value selects, nil if none.
func (t *TypeDesc) CaseFor(sw int64) *CaseDesc {
	var def *CaseDesc
	for i := range t.Cases {
		c := &t.Cases[i]
		for _, l := range c.Labels {
			if l == sw {
				return c
			}
		}
		if c.Default {
			def = c
		}
	}
	return def
}

// Bound tells the number of elements of a conformant array, from the members of the struct the
// array belongs to.
type Bound struct {
	// Field is the name of the member of the struct that holds the number of elements.
	Field string
	// Func computes the number of elements when it is not the plain member (an expression);
	// it takes precedence over Field.
	Func func(*Struct) (uint64, error)
}

// Eval function returns the number of elements for the values of the members of s. A negative
// member is the large number it becomes when converted to an unsigned one, as in generated code.
func (b *Bound) Eval(s *Struct) (uint64, error) {
	if b.Func != nil {
		return b.Func(s)
	}
	if s == nil {
		return 0, fmt.Errorf("ndr: the size %q of an array is a member of a struct, but there is none", b.Field)
	}
	v, ok := s.Field(b.Field)
	if !ok {
		return 0, fmt.Errorf("ndr: %s has no member %q, the size of an array", s.desc.name(), b.Field)
	}
	return Uint64Of(v)
}

// Uint64Of function converts a value of an integer kind to uint64 (a negative is
// sign-extended, as the conversion of Go does); nil is zero.
func Uint64Of(v any) (uint64, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int8:
		return uint64(x), nil
	case uint8:
		return uint64(x), nil
	case int16:
		return uint64(x), nil
	case uint16:
		return uint64(x), nil
	case int32:
		return uint64(x), nil
	case uint32:
		return uint64(x), nil
	case int64:
		return uint64(x), nil
	case uint64:
		return x, nil
	case ndr.Int3264:
		return uint64(x), nil
	case ndr.Uint3264:
		return uint64(x), nil
	}
	return 0, fmt.Errorf("ndr: %T is not an integer", v)
}

// Int64Of function converts a value of an integer kind to int64; nil is zero.
func Int64Of(v any) (int64, error) {
	if u, ok := v.(uint64); ok {
		return int64(u), nil
	}
	n, err := Uint64Of(v)
	return int64(n), err
}

// Dims function returns the number of the size words a conformant struct (one that ends with a
// conformant array, or with a conformant struct) is preceded by; zero if it is not conformant.
func (t *TypeDesc) Dims() int {
	if t.Kind != KindStruct || t.Params {
		return 0
	}
	i := t.TailIndex()
	if i < 0 {
		return 0
	}
	switch m := t.Fields[i].Type; {
	case m == nil:
		return 0
	case m.Kind == KindArray && m.Size != nil:
		return 1
	case m.Kind == KindStruct:
		return m.Dims()
	}
	return 0
}

// TailIndex function returns the index of the last member of a struct that is on the wire,
// or -1.
func (t *TypeDesc) TailIndex() int {
	for i := len(t.Fields) - 1; i >= 0; i-- {
		if !t.Fields[i].Ignore {
			return i
		}
	}
	return -1
}

// FieldDesc describes a member of a struct.
type FieldDesc struct {
	// Name is the name of the member.
	Name string
	// Type is the type of the member.
	Type *TypeDesc
	// Ignore is true for a member that is not on the wire, which has no value.
	Ignore bool
}

// FieldIndex function returns the index of the member with the name, or -1.
func (t *TypeDesc) FieldIndex(name string) int {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return i
		}
	}
	return -1
}

// New function returns the zero value of the type: the zero of a primitive, a *Struct with
// every member zero, an array of zero elements, nil for a pointer.
func (t *TypeDesc) New() any {
	switch {
	case t.Kind.IsPrimitive():
		return t.Kind.Zero()
	case t.Kind == KindStruct:
		return NewStruct(t)
	case t.Kind == KindArray && (t.Size != nil || t.Length != nil):
		return []any(nil)
	case t.Kind == KindString:
		return ""
	case t.Kind == KindUnion:
		return NewUnion(t)
	case t.Kind == KindArray:
		a := make([]any, t.Len)
		for i := range a {
			a[i] = t.Elem.New()
		}
		return a
	}
	return nil
}

// Validate function checks that the descriptor is consistent: every type is complete, the
// members have unique names, the sizes of conformant arrays are members of their struct, a
// conformant array is where the wire format allows it. Types that refer to each other (a struct
// that points to itself) are valid.
func (t *TypeDesc) Validate() error {
	return t.validate(map[*TypeDesc]bool{}, t.name(), nil, false)
}

func (t *TypeDesc) name() string {
	if t == nil {
		return "<nil>"
	}
	if t.Name != "" {
		return t.Name
	}
	return t.Kind.String()
}

// validate checks the type; scope is the struct the type is a member of (directly, or through
// pointers and arrays), tail says that the type is its last member.
func (t *TypeDesc) validate(seen map[*TypeDesc]bool, at string, scope *TypeDesc, tail bool) error {

	if t == nil {
		return fmt.Errorf("ndr: %s: no type", at)
	}

	// a type is checked once as a struct; what depends on the place is checked every time.
	switch {
	case t.Kind == KindArray && t.Size != nil && !tail:
		return fmt.Errorf("ndr: %s: a conformant array must be the last member of a struct or be pointed to", at)
	case t.Kind == KindStruct && t.Dims() > 0 && scope != nil && !tail:
		return fmt.Errorf("ndr: %s: a conformant struct must be the last member of a struct or be pointed to", at)
	}

	if seen[t] {
		return nil
	}
	seen[t] = true

	switch {
	case t.Kind.IsPrimitive():
		if t.Enum && t.Kind != KindUint16 && t.Kind != KindUint32 {
			return fmt.Errorf("ndr: %s: an enumeration is a uint16 or a uint32", at)
		}
		return nil

	case t.Kind == KindString:
		if t.CharSize != 1 && t.CharSize != 2 {
			return fmt.Errorf("ndr: %s: a character of %d bytes", at, t.CharSize)
		}
		if t.StrLen < 0 || (t.StrLen > 0 && !t.Terminated) {
			return fmt.Errorf("ndr: %s: a fixed string is terminated and has room for the terminator", at)
		}
		return nil

	case t.Kind == KindStruct:
		names := make(map[string]bool, len(t.Fields))
		for _, f := range t.Fields {
			if names[f.Name] {
				return fmt.Errorf("ndr: %s: duplicate member %q", at, f.Name)
			}
			names[f.Name] = true
		}
		last := t.TailIndex()
		for i, f := range t.Fields {
			if f.Ignore {
				continue
			}
			// every parameter of a message is a top-level value, a conformant array in it is
			// written in place.
			if err := f.Type.validate(seen, at+"."+f.Name, t, i == last || t.Params); err != nil {
				return err
			}
		}
		return nil

	case t.Kind == KindArray:
		if t.Len < 0 {
			return fmt.Errorf("ndr: %s: negative length", at)
		}
		if t.Length != nil && t.Size == nil && t.Len <= 0 {
			return fmt.Errorf("ndr: %s: a varying array has a size, fixed or conformant", at)
		}
		if t.Length != nil && t.Length.Func == nil && (scope == nil || scope.FieldIndex(t.Length.Field) < 0) {
			return fmt.Errorf("ndr: %s: the length %q is not a member of the struct", at, t.Length.Field)
		}
		if t.Size != nil {
			if t.Size.Func == nil && (scope == nil || scope.FieldIndex(t.Size.Field) < 0) {
				return fmt.Errorf("ndr: %s: the size %q is not a member of the struct", at, t.Size.Field)
			}
			if t.Elem != nil && t.Elem.Kind == KindArray && t.Elem.Size != nil {
				return fmt.Errorf("ndr: %s: an array of conformant arrays is not supported", at)
			}
		}
		// the elements are not the last member of anything.
		return t.Elem.validate(seen, at+"[]", scope, false)

	case t.Kind == KindUnion:
		if t.Switch == nil || !t.Switch.Kind.IsPrimitive() || t.Switch.Kind == KindFloat32 || t.Switch.Kind == KindFloat64 {
			return fmt.Errorf("ndr: %s: the discriminant of a union is an integer", at)
		}
		if !t.Encapsulated {
			if t.SwitchIs == "" || scope == nil || scope.FieldIndex(t.SwitchIs) < 0 {
				return fmt.Errorf("ndr: %s: the discriminant %q of the union is not a member of the struct", at, t.SwitchIs)
			}
		}
		for _, c := range t.Cases {
			if c.Type == nil {
				continue
			}
			if err := c.Type.validate(seen, at+"."+c.Name, nil, false); err != nil {
				return err
			}
		}
		return nil

	case t.Kind == KindPointer:
		if t.Elem == nil {
			return fmt.Errorf("ndr: %s: pointer without a referent type", at)
		}
		if t.Elem.Kind == KindPointer {
			// the value of a pointer is its referent: a null pointer to a pointer
			// and a pointer to a null pointer could not be told apart.
			return fmt.Errorf("ndr: %s: pointer to a pointer is not supported", at)
		}
		// the referent is written on its own, with its own size words.
		return t.Elem.validate(seen, at+"*", scope, true)
	}

	return fmt.Errorf("ndr: %s: unsupported kind %s", at, t.Kind)
}
