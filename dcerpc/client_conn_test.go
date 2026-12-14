package dcerpc

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/oiweiwei/go-msrpc/ndr"
)

type echoOperation struct {
	Operation
	request, response uint32
	resume            <-chan struct{}
}

func (*echoOperation) OpNum() int     { return 0 }
func (*echoOperation) OpName() string { return "Echo" }

func (op *echoOperation) MarshalNDRRequest(_ context.Context, w ndr.Writer) error {
	return w.WriteData(op.request)
}

func (op *echoOperation) UnmarshalNDRResponse(_ context.Context, r ndr.Reader) error {
	if op.resume != nil {
		<-op.resume
	}
	return r.ReadData(&op.response)
}

func TestConcurrentInvokeKeepsResponseBuffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		settings := NewTransport()
		tr := &transport{
			binded:   true,
			settings: &settings,
			tx:       make([]byte, settings.MaxXmitFrag),
			rx:       make([]byte, settings.MaxRecvFrag),
			txQ:      make(chan *call),
		}
		conn := tr.makeConn(&option{
			Security:      &Security{},
			Presentations: []*Presentation{{TransferSyntax: TransferNDRSyntaxV2_0}},
		})

		// Echo the request stub in a single response fragment. Wait for Ready
		// before reusing the transport buffers, just like the receive loop.
		invoke := func(op *echoOperation) <-chan error {
			done := make(chan error, 1)
			go func() { done <- conn.Invoke(t.Context(), op) }()
			call := <-tr.txQ
			hdr := <-call.outQ
			call.inQ <- nil
			copy(tr.rx, tr.tx)
			hdr.PacketType = PacketTypeResponse
			w := ndr.NDR20(tr.rx)
			if err := hdr.WriteTo(t.Context(), w); err != nil {
				t.Fatal(err)
			}
			if err := (&Response{}).WriteTo(t.Context(), w); err != nil {
				t.Fatal(err)
			}
			call.outQ <- hdr
			<-call.inQ
			return done
		}

		// The transport is free to serve the second call while the first
		// call is still decoding its copy of the response.
		resume := make(chan struct{})
		first := &echoOperation{request: 1, resume: resume}
		second := &echoOperation{request: 2}
		done := invoke(first)
		synctest.Wait()
		if err := <-invoke(second); err != nil {
			t.Error(err)
		}
		close(resume)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if first.response != first.request || second.response != second.request {
			t.Fatalf("got replies %d and %d, want 1 and 2", first.response, second.response)
		}
	})
}

type fragmentedResponse struct {
	echoOperation
	words [3]uint32
}

func (op *fragmentedResponse) UnmarshalNDRResponse(_ context.Context, r ndr.Reader) error {
	for i := range op.words {
		if err := r.ReadData(&op.words[i]); err != nil {
			return err
		}
	}
	return nil
}

func TestClientPacketMethodsAcrossFragments(t *testing.T) {
	ctx := t.Context()
	settings := NewTransport()
	tr := &transport{settings: &settings}
	conn := tr.makeConn(&option{
		Security:      &Security{},
		Presentations: []*Presentation{{TransferSyntax: TransferNDRSyntaxV2_0}},
	})
	wire := &call{
		xmit: make([]byte, settings.MaxXmitFrag),
		recv: make([]byte, settings.MaxRecvFrag),
		inQ:  make(chan error, 1),
		outQ: make(chan Header, 1),
	}

	// A caller can construct a Packet outside Invoke. The first response
	// fragment is larger than the preceding request.
	op := &fragmentedResponse{}
	pkt := &Packet{
		Header: Header{PacketFlags: PacketFlagFirstFrag},
		PDU:    &Request{},
		Body:   conn.BodyWriter(ctx, op),
	}
	defer pkt.Body.Close()
	wire.inQ <- nil
	if err := conn.WritePacket(ctx, wire, pkt); err != nil {
		t.Fatal(err)
	}
	hdr := <-wire.outQ
	hdr.PacketType = PacketTypeResponse
	pkt.Body = conn.BodyReader(ctx, op)
	defer pkt.Body.Close()
	readFragment := func(flags PacketFlag, words ...uint32) {
		t.Helper()
		hdr.PacketFlags = flags
		hdr.FragLength = uint16(HeaderSize + 8 + 4*len(words))
		w := ndr.NDR20(wire.recv)
		if err := hdr.WriteTo(ctx, w); err != nil {
			t.Fatal(err)
		}
		if err := (&Response{}).WriteTo(ctx, w); err != nil {
			t.Fatal(err)
		}
		for _, word := range words {
			if err := w.WriteData(word); err != nil {
				t.Fatal(err)
			}
		}
		wire.outQ <- hdr
		if _, err := conn.ReadPacket(ctx, wire, pkt); err != nil {
			t.Fatal(err)
		}
		<-wire.inQ
		if pkt.Len() != int(hdr.FragLength) {
			t.Fatalf("got fragment length %d, want %d", pkt.Len(), hdr.FragLength)
		}
	}
	readFragment(PacketFlagFirstFrag, 1, 2)
	readFragment(PacketFlagLastFrag, 3)
	if op.words != [3]uint32{1, 2, 3} {
		t.Fatalf("got response %v, want [1 2 3]", op.words)
	}
}
