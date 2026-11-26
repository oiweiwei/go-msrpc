package reflect_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
)

func TestCoercePrimitives(t *testing.T) {
	for _, tc := range []struct {
		k    ndrreflect.Kind
		in   any
		want any
		bad  bool
	}{
		{ndrreflect.KindInt32, 5, int32(5), false},
		{ndrreflect.KindInt32, int64(-7), int32(-7), false},
		{ndrreflect.KindInt32, float64(3), int32(3), false}, // what JSON gives
		{ndrreflect.KindInt32, 1.5, nil, true},
		{ndrreflect.KindInt32, int64(1) << 40, nil, true},
		{ndrreflect.KindUint8, 255, uint8(255), false},
		{ndrreflect.KindUint8, 256, nil, true},
		{ndrreflect.KindUint8, -1, nil, true},
		{ndrreflect.KindInt8, -128, int8(-128), false},
		{ndrreflect.KindUint64, uint64(1) << 63, uint64(1) << 63, false},
		{ndrreflect.KindInt64, uint64(1) << 63, nil, true},
		{ndrreflect.KindFloat32, 2, float32(2), false},
		{ndrreflect.KindInt32, "5", nil, true},
		{ndrreflect.KindInt32, nil, int32(0), false},
		{ndrreflect.KindUint32, uint32(9), uint32(9), false},
	} {
		got, err := ndrreflect.Coerce(&ndrreflect.TypeDesc{Kind: tc.k}, tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("%s <- %#v: want an error, got %#v", tc.k, tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s <- %#v: %#v %v, want %#v", tc.k, tc.in, got, err, tc.want)
		}
	}
}

// A struct from a JSON document and back, with a union, an array, a string and a null pointer.
func TestFromJSONAndBack(t *testing.T) {

	leaf := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "L", Align: 4, Fields: []ndrreflect.FieldDesc{
		{Name: "v", Type: prim(ndrreflect.KindInt32)},
	}}
	u := &ndrreflect.TypeDesc{Kind: ndrreflect.KindUnion, Name: "U", Align: 4, Encapsulated: true, Switch: prim(ndrreflect.KindInt32),
		Cases: []ndrreflect.CaseDesc{
			{Name: "a", Labels: []int64{1}, Type: prim(ndrreflect.KindInt16)},
			{Name: "l", Labels: []int64{2}, Type: leaf},
		}}
	d := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "T", Align: 5, Fields: []ndrreflect.FieldDesc{
		{Name: "id", Type: prim(ndrreflect.KindUint32)},
		{Name: "pair", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Len: 2, Elem: prim(ndrreflect.KindInt16)}},
		{Name: "u", Type: u},
		{Name: "next", Type: &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: leaf}},
	}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	in := `{"id": 7, "pair": [1, -2], "u": {"switch": 2, "value": {"v": 9}}, "next": null}`
	if err := json.Unmarshal([]byte(in), &doc); err != nil {
		t.Fatal(err)
	}
	s, err := ndrreflect.FromMap(d, doc)
	if err != nil {
		t.Fatal(err)
	}

	// it is an ordinary value of the engine: it goes on the wire and comes back.
	b, err := ndr.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	back := ndrreflect.NewStruct(d)
	if err := ndr.Unmarshal(b, back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, s) {
		t.Errorf("round trip\n got  %#v\n want %#v", back, s)
	}

	out, err := json.Marshal(back.ToMap())
	if err != nil {
		t.Fatal(err)
	}
	var again, want any
	json.Unmarshal(out, &again)
	json.Unmarshal([]byte(in), &want)
	if !reflect.DeepEqual(again, want) {
		t.Errorf("plain form\n got  %s\n want %s", out, in)
	}
}

func TestFromMapErrors(t *testing.T) {
	d := ptrStructDesc()
	for name, m := range map[string]map[string]any{
		"unknown member": {"nope": 1},
		"wrong type":     {"id": "x"},
		"out of range":   {"id": int64(1) << 40},
	} {
		if _, err := ndrreflect.FromMap(d, m); err == nil {
			t.Errorf("%s: want an error", name)
		} else if !strings.Contains(err.Error(), "P") && name != "wrong type" {
			t.Errorf("%s: the error should say where: %v", name, err)
		}
	}
}

func ptrStructDesc() *ndrreflect.TypeDesc {
	return &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: "P", Align: 5, Fields: []ndrreflect.FieldDesc{
		{Name: "id", Type: prim(ndrreflect.KindInt32)},
	}}
}
