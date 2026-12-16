package ndr

import (
	"bytes"
	"testing"

	"github.com/oiweiwei/go-math"
)

type floatCountingChunk struct {
	ChunkedBuffer
	calls int
}

func (c *floatCountingChunk) Float() math.FloatFormat {
	c.calls++
	return c.ChunkedBuffer.Float()
}

func TestNDR20IntegerSkipsFloatFormat(t *testing.T) {
	var buf [4]byte
	c := &floatCountingChunk{ChunkedBuffer: NewChunk(buf[:], DefaultDataRepresentation)}
	if err := NDR20(nil, c).WriteData(uint32(42)); err != nil {
		t.Fatal(err)
	}
	c.ChunkedBuffer = NewChunk(buf[:], DefaultDataRepresentation)
	var got uint32
	if err := NDR20(nil, c).ReadData(&got); err != nil {
		t.Fatal(err)
	}
	if got != 42 || c.calls != 0 {
		t.Fatalf("got %d and %d Float calls, want 42 and 0", got, c.calls)
	}
}

func TestNDR20FloatFormat(t *testing.T) {
	// Use a non-default format so falling back to IEEE would fail.
	drep := DataRepresentation(ByteOrderBigEndian | FloatingPointIBM)
	want := []byte{
		0x41, 0x10, 0, 0, // 1.0
		0, 0, 0, 0, // alignment
		0xc1, 0x28, 0, 0, 0, 0, 0, 0, // -2.5
	}
	w := NDR20(nil, drep)
	if err := w.WriteData(float32(1)); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteData(float64(-2.5)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.Bytes(), want) {
		t.Fatalf("got %x, want %x", w.Bytes(), want)
	}

	r := NDR20(want, drep)
	var f32 float32
	var f64 float64
	if err := r.ReadData(&f32); err != nil {
		t.Fatal(err)
	}
	if err := r.ReadData(&f64); err != nil {
		t.Fatal(err)
	}
	if f32 != 1 || f64 != -2.5 {
		t.Fatalf("got %v and %v, want 1 and -2.5", f32, f64)
	}
}

func BenchmarkNDR20Uint32(b *testing.B) {
	const count = 512
	var buf [4 * count]byte
	b.Run("Read", func(b *testing.B) {
		var v uint32
		b.ReportAllocs()
		for b.Loop() {
			r := NDR20(buf[:])
			for range count {
				if err := r.ReadData(&v); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("Write", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			w := NDR20(buf[:])
			for range count {
				if err := w.WriteData(uint32(42)); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
