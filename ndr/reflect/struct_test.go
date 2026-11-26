package reflect_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
)

func prim(k ndrreflect.Kind) *ndrreflect.TypeDesc { return &ndrreflect.TypeDesc{Kind: k} }

// struct { int32 id; int32 *p; }, aligned as a struct with a pointer is.
func ptrStruct() *ndrreflect.TypeDesc {
	return &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "P", Align: 5, Fields: []ndrreflect.FieldDesc{
		{Name: "id", Type: prim(ndrreflect.KindInt32)},
		{Name: "p", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: prim(ndrreflect.KindInt32)}},
	}}
}

func TestStructWire(t *testing.T) {

	mixed := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "M", Align: 4, Fields: []ndrreflect.FieldDesc{
		{Name: "c", Type: prim(ndrreflect.KindUint8)},
		{Name: "l", Type: prim(ndrreflect.KindInt32)},
	}}
	fixed := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "F", Align: 2, Fields: []ndrreflect.FieldDesc{
		{Name: "a", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Len: 2, Elem: prim(ndrreflect.KindInt16)}},
	}}
	nested := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "N", Align: 4, Fields: []ndrreflect.FieldDesc{
		{Name: "x", Type: prim(ndrreflect.KindInt32)},
		{Name: "m", Type: mixed},
	}}

	// the inner struct starts at 4 but is aligned to 8, as its largest member is.
	inner := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "I", Align: 8, Fields: []ndrreflect.FieldDesc{
		{Name: "a", Type: prim(ndrreflect.KindInt32)},
		{Name: "b", Type: prim(ndrreflect.KindInt64)},
	}}
	outer := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "O", Align: 8, Fields: []ndrreflect.FieldDesc{
		{Name: "x", Type: prim(ndrreflect.KindInt32)},
		{Name: "i", Type: inner},
	}}

	for _, tc := range []struct {
		name string
		typ  *ndrreflect.TypeDesc
		set  map[string]any
		want []byte
	}{
		{"padding between members", mixed, map[string]any{"c": uint8(0x11), "l": int32(0x01020304)},
			[]byte{0x11, 0, 0, 0, 4, 3, 2, 1}},
		{"struct alignment, not the member's", outer, map[string]any{"x": int32(1), "i": func() any {
			i := ndrreflect.NewStruct(inner)
			_ = i.SetField("a", int32(2))
			_ = i.SetField("b", int64(3))
			return i
		}()}, []byte{1, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0}},
		{"fixed array", fixed, map[string]any{"a": []any{int16(1), int16(-2)}},
			[]byte{1, 0, 0xfe, 0xff}},
		{"nested", nested, map[string]any{"x": int32(9), "m": func() any {
			m := ndrreflect.NewStruct(mixed)
			_ = m.SetField("c", uint8(1))
			return m
		}()}, []byte{9, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0}},
		{"pointer, the referent follows the struct", ptrStruct(), map[string]any{"id": int32(1), "p": int32(7)},
			[]byte{1, 0, 0, 0, 5, 0, 0, 0, 7, 0, 0, 0}},
		{"null pointer", ptrStruct(), map[string]any{"id": int32(1), "p": nil},
			[]byte{1, 0, 0, 0, 0, 0, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := ndrreflect.NewStruct(tc.typ)
			for k, v := range tc.set {
				if err := s.SetField(k, v); err != nil {
					t.Fatal(err)
				}
			}
			got, err := ndr.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("got  % x\nwant % x", got, tc.want)
			}

			back := ndrreflect.NewStruct(tc.typ)
			if err := ndr.Unmarshal(got, back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, s) {
				t.Errorf("round trip\n got  %#v\n want %#v", back, s)
			}
		})
	}
}

// A struct that points to itself: a list.
func TestRecursiveStruct(t *testing.T) {
	node := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "Node", Align: 5}
	node.Fields = []ndrreflect.FieldDesc{
		{Name: "v", Type: prim(ndrreflect.KindInt32)},
		{Name: "next", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: node}},
	}
	if err := node.Validate(); err != nil {
		t.Fatal(err)
	}

	list := ndrreflect.NewStruct(node)
	cur := list
	for i := int32(1); i <= 3; i++ {
		cur.SetField("v", i)
		if i < 3 {
			n := ndrreflect.NewStruct(node)
			cur.SetField("next", n)
			cur = n
		}
	}
	b, err := ndr.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	back := ndrreflect.NewStruct(node)
	if err := ndr.Unmarshal(b, back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, list) {
		t.Errorf("round trip\n got  %#v\n want %#v", back, list)
	}
}

func TestSetChecksTheType(t *testing.T) {
	s := ndrreflect.NewStruct(ptrStruct())
	if err := s.SetField("id", 5); err == nil || !strings.Contains(err.Error(), "int32") {
		t.Errorf("an int is not an int32: %v", err)
	}
	if err := s.SetField("nope", int32(1)); err == nil {
		t.Error("no such member")
	}
	if err := ndrreflect.Set(s, "p", int16(1)); err == nil {
		t.Error("the referent is an int32")
	}
	if err := ndrreflect.Set(s, "p", int32(1)); err != nil {
		t.Error(err)
	}
	if v, err := ndrreflect.Get[int32](s, "p"); err != nil || v != 1 {
		t.Errorf("%v %v", v, err)
	}
	if _, err := ndrreflect.Get[string](s, "id"); err == nil {
		t.Error("id is not a string")
	}
}

func TestValidate(t *testing.T) {
	bad := map[string]*ndrreflect.TypeDesc{
		"no type":    {Kind: ndrreflect.KindStruct, Name: "A", Fields: []ndrreflect.FieldDesc{{Name: "x"}}},
		"duplicate":  {Kind: ndrreflect.KindStruct, Name: "B", Fields: []ndrreflect.FieldDesc{{Name: "x", Type: prim(ndrreflect.KindBool)}, {Name: "x", Type: prim(ndrreflect.KindBool)}}},
		"ptr to ptr": {Kind: ndrreflect.KindPointer, Elem: &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: prim(ndrreflect.KindBool)}},
		"no kind":    {},
	}
	for name, d := range bad {
		if err := d.Validate(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// struct { int32 n; int32 data[n]; }: the size word precedes the struct, PreparePayload fills n.
func confStruct() *ndrreflect.TypeDesc {
	return &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "C", Align: 4, Fields: []ndrreflect.FieldDesc{
		{Name: "n", Type: prim(ndrreflect.KindInt32)},
		{Name: "data", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Size: &ndrreflect.Bound{Field: "n"}, Elem: prim(ndrreflect.KindInt32)}},
	}}
}

func TestConformantStruct(t *testing.T) {
	d := confStruct()
	if err := d.Validate(); err != nil || d.Dims() != 1 {
		t.Fatal(err, d.Dims())
	}
	s := ndrreflect.NewStruct(d)
	if err := s.SetField("data", []any{int32(5), int32(6)}); err != nil {
		t.Fatal(err)
	}
	got, err := ndr.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	// size word, n (set from the length), elements.
	want := []byte{2, 0, 0, 0, 2, 0, 0, 0, 5, 0, 0, 0, 6, 0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % x\nwant % x", got, want)
	}
	back := ndrreflect.NewStruct(d)
	if err := ndr.Unmarshal(got, back); err != nil || !reflect.DeepEqual(back, s) {
		t.Errorf("%v\n%#v\n%#v", err, back, s)
	}
}

func TestConformantPlacementIsValidated(t *testing.T) {
	arr := &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Size: &ndrreflect.Bound{Field: "n"}, Elem: prim(ndrreflect.KindInt32)}
	notLast := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "X", Fields: []ndrreflect.FieldDesc{
		{Name: "n", Type: prim(ndrreflect.KindInt32)}, {Name: "a", Type: arr}, {Name: "z", Type: prim(ndrreflect.KindInt32)},
	}}
	if err := notLast.Validate(); err == nil {
		t.Error("a conformant array must end its struct")
	}
	noSize := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "Y", Fields: []ndrreflect.FieldDesc{{Name: "a", Type: arr}}}
	if err := noSize.Validate(); err == nil {
		t.Error("the size must be a member")
	}
}

func TestStringThroughPointer(t *testing.T) {
	d := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "S", Align: 5, Fields: []ndrreflect.FieldDesc{
		{Name: "s", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: &ndrreflect.TypeDesc{Kind: ndrreflect.KindString, CharSize: 1, Terminated: true}}},
	}}
	s := ndrreflect.NewStruct(d)
	s.SetField("s", "ab")
	got, err := ndr.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	// referent id; max count 3, offset 0, actual count 3; "ab\0".
	want := []byte{1, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0, 'a', 'b', 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % x\nwant % x", got, want)
	}
}
