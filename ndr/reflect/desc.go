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
)

var kindNames = [...]string{
	KindInvalid: "invalid", KindBool: "bool",
	KindInt8: "int8", KindUint8: "uint8", KindInt16: "int16", KindUint16: "uint16",
	KindInt32: "int32", KindUint32: "uint32", KindInt64: "int64", KindUint64: "uint64",
	KindFloat32: "float32", KindFloat64: "float64", KindInt3264: "ndr.Int3264", KindUint3264: "ndr.Uint3264",
	KindStruct: "struct", KindArray: "array", KindPointer: "pointer",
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

	// Elem is the type of the elements of an array, or of the referent of a pointer.
	Elem *TypeDesc
	// Len is the number of elements of a fixed array.
	Len int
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
// members have unique names. Types that refer to each other (a struct that points to itself)
// are valid.
func (t *TypeDesc) Validate() error { return t.validate(map[*TypeDesc]bool{}, t.name()) }

func (t *TypeDesc) name() string {
	if t == nil {
		return "<nil>"
	}
	if t.Name != "" {
		return t.Name
	}
	return t.Kind.String()
}

func (t *TypeDesc) validate(seen map[*TypeDesc]bool, at string) error {

	if t == nil {
		return fmt.Errorf("ndr: %s: no type", at)
	}
	if seen[t] {
		return nil
	}
	seen[t] = true

	switch {
	case t.Kind.IsPrimitive():
		return nil

	case t.Kind == KindStruct:
		names := make(map[string]bool, len(t.Fields))
		for _, f := range t.Fields {
			if names[f.Name] {
				return fmt.Errorf("ndr: %s: duplicate member %q", at, f.Name)
			}
			names[f.Name] = true
			if f.Ignore {
				continue
			}
			if err := f.Type.validate(seen, at+"."+f.Name); err != nil {
				return err
			}
		}
		return nil

	case t.Kind == KindArray:
		if t.Len < 0 {
			return fmt.Errorf("ndr: %s: negative length", at)
		}
		return t.Elem.validate(seen, at+"[]")

	case t.Kind == KindPointer:
		if t.Elem == nil {
			return fmt.Errorf("ndr: %s: pointer without a referent type", at)
		}
		if t.Elem.Kind == KindPointer {
			// the value of a pointer is its referent: a null pointer to a pointer
			// and a pointer to a null pointer could not be told apart.
			return fmt.Errorf("ndr: %s: pointer to a pointer is not supported", at)
		}
		return t.Elem.validate(seen, at+"*")
	}

	return fmt.Errorf("ndr: %s: unsupported kind %s", at, t.Kind)
}
