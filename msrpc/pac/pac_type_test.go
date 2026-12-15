package pac

import (
	"bytes"
	"testing"
)

func zeroFixture() ([]byte, []*PACInfoBuffer) {
	b := make([]byte, 0, 160)
	var bufs []*PACInfoBuffer
	for i, typ := range []uint32{0x1, 0x6, 0x7, 0x10, 0x13} {
		off := uint64(len(b))
		b = append(b, bytes.Repeat([]byte{byte(0xA0 + i)}, 24)...)
		bufs = append(bufs, &PACInfoBuffer{Type: typ, Offset: off, BufferLength: 24})
	}
	return b, bufs
}

func TestZeroOutSignatureInputs(t *testing.T) {
	cases := []struct {
		name  string
		fn    func([]byte, []*PACInfoBuffer) ([]byte, error)
		zeroT map[uint32]bool
	}{
		{"server", ZeroOutServerSignatureInput, map[uint32]bool{0x6: true, 0x7: true}},
		{"full", ZeroOutFullChecksumInput, map[uint32]bool{0x6: true, 0x7: true, 0x13: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, bufs := zeroFixture()
			orig := bytes.Clone(in)
			out, err := tc.fn(in, bufs)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(in, orig) {
				t.Fatal("input modified")
			}
			want := bytes.Clone(orig)
			for _, buf := range bufs {
				if tc.zeroT[buf.Type] {
					clear(want[buf.Offset+4 : buf.Offset+uint64(buf.BufferLength)])
				}
			}
			if !bytes.Equal(out, want) {
				t.Fatalf("got %x want %x", out, want)
			}
		})
	}
}

func TestZeroOutSignatureInputsEdges(t *testing.T) {
	in, bufs := zeroFixture()

	t.Run("missing buffer and nil entry", func(t *testing.T) {
		out, err := ZeroOutServerSignatureInput(in, []*PACInfoBuffer{nil, bufs[0], bufs[3]})
		if err != nil || !bytes.Equal(out, in) {
			t.Fatalf("err=%v equal=%v", err, bytes.Equal(out, in))
		}
	})

	t.Run("short data", func(t *testing.T) {
		if _, err := ZeroOutServerSignatureInput(in[:bufs[1].Offset+10], bufs); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("short buffer length", func(t *testing.T) {
		b := &PACInfoBuffer{Type: 0x6, Offset: 0, BufferLength: 3}
		if _, err := ZeroOutFullChecksumInput(in, []*PACInfoBuffer{b}); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("length only signature header", func(t *testing.T) {
		b := &PACInfoBuffer{Type: 0x6, Offset: 0, BufferLength: 4}
		out, err := ZeroOutServerSignatureInput(in, []*PACInfoBuffer{b})
		if err != nil || !bytes.Equal(out, in) {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("offset overflow", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		b := &PACInfoBuffer{Type: 0x6, Offset: ^uint64(0) - 2, BufferLength: 24}
		if _, err := ZeroOutServerSignatureInput(in, []*PACInfoBuffer{b}); err == nil {
			t.Fatal("expected error")
		}
	})
}
