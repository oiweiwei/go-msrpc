package dcerpc

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/oiweiwei/go-msrpc/ndr"
	"github.com/oiweiwei/go-msrpc/ssp/gssapi"
)

type echoOperation struct {
	Operation
	request, response uint32
	extra             []uint32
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
	if err := r.ReadData(&op.response); err != nil {
		return err
	}
	for i := range op.extra {
		if err := r.ReadData(&op.extra[i]); err != nil {
			return err
		}
	}
	return nil
}

// Run the normal send and receive loops against an in-memory echo server.
func newEchoClient(t testing.TB, words int) *clientConn {
	client, server := net.Pipe()
	settings := NewTransport()
	ctx, cancel := context.WithCancel(t.Context())
	tr := &transport{
		binded:    true,
		settings:  &settings,
		cc:        NewBufferedConn(client, settings.FragmentSize()),
		conn:      &conn{},
		tx:        make([]byte, settings.MaxXmitFrag),
		rx:        make([]byte, settings.MaxRecvFrag),
		txQ:       make(chan *call),
		rxQ:       make(chan *call, settings.MultiplexingOutstandingCalls),
		close:     cancel,
		closeWait: new(sync.WaitGroup),
	}
	tr.closeWait.Go(func() { tr.sendLoop(ctx) })
	tr.closeWait.Go(func() { tr.recvLoop(ctx) })
	t.Cleanup(func() {
		server.Close()
		tr.shutdown(ctx)
	})
	go func() {
		// Echo opnum 0's single uint32, followed by zeroes for larger
		// responses. Keep the call ID and update frag_length and alloc_hint.
		packet := make([]byte, RequestSize+4*words)
		for {
			if _, err := io.ReadFull(server, packet[:RequestSize+4]); err != nil {
				return
			}
			packet[2] = byte(PacketTypeResponse)
			binary.LittleEndian.PutUint16(packet[8:], uint16(len(packet)))
			binary.LittleEndian.PutUint32(packet[HeaderSize:], uint32(words*4))
			if _, err := server.Write(packet); err != nil {
				return
			}
		}
	}()
	return newTestClient(tr)
}

func newTestClient(tr *transport) *clientConn {
	return tr.makeConn(&option{
		Security:      &Security{},
		Presentations: []*Presentation{{TransferSyntax: TransferNDRSyntaxV2_0}},
	})
}

func (op *echoOperation) invoke(ctx context.Context, conn *clientConn) <-chan error {
	done := make(chan error, 1)
	go func() { done <- conn.Invoke(ctx, op) }()
	return done
}

func TestConcurrentInvokeKeepsResponseBuffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newEchoClient(t, 1)
		resume := make(chan struct{})
		first := &echoOperation{request: 1, resume: resume}
		second := &echoOperation{request: 2}
		doneA := first.invoke(t.Context(), conn)
		synctest.Wait()
		// The second request can be sent, but its response must not
		// overwrite the first while the decoder is paused.
		doneB := second.invoke(t.Context(), conn)
		synctest.Wait()
		close(resume)
		if err := <-doneA; err != nil {
			t.Fatal(err)
		}
		if err := <-doneB; err != nil {
			t.Fatal(err)
		}
		if first.response != first.request || second.response != second.request {
			t.Fatalf("got replies %d and %d, want 1 and 2", first.response, second.response)
		}
	})
}

func TestCancelDuringFinalDecode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newEchoClient(t, 1)
		ctx, cancel := context.WithCancel(t.Context())
		resume := make(chan struct{})
		first := &echoOperation{request: 1, resume: resume}
		done := first.invoke(ctx, conn)
		synctest.Wait()
		cancel()
		close(resume)
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}

		// The transport must still receive Ready for the first call.
		second := &echoOperation{request: 2}
		if err := conn.Invoke(t.Context(), second); err != nil {
			t.Fatal(err)
		}
		if second.response != second.request {
			t.Fatalf("got reply %d, want 2", second.response)
		}
	})
}

func TestFinalDecodePastReceiverDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newEchoClient(t, 1)
		resume := make(chan struct{})
		op := &echoOperation{request: 1, resume: resume}
		done := op.invoke(t.Context(), conn)
		synctest.Wait()
		time.Sleep(conn.transport.settings.Deadline + time.Millisecond)
		close(resume)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("Ready still blocked after the receiver exited")
		}
		if err := conn.transport.HasErr(); err == nil || err.Error() != "caller-ready timer expired" {
			t.Fatalf("expected a receiver acknowledgement timeout, got %v", err)
		}
	})
}

func TestReadPacketReadyOnError(t *testing.T) {
	for _, tc := range []struct {
		name       string
		packetType PacketType
		wantErr    error
		wantReady  int
	}{
		{"read", 0, io.ErrUnexpectedEOF, 0},
		{"unwrap", PacketTypeResponse, gssapi.ErrNoContext, 1},
		{"decode", PacketTypeShutdown, ErrShutdown, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := NewTransport()
			conn := newTestClient(&transport{settings: &settings})
			conn.security = &Security{established: true, ctx: t.Context(), Level: AuthLevelPktIntegrity}
			wire := &call{
				recv: make([]byte, settings.MaxRecvFrag),
				inQ:  make(chan error, 2),
				outQ: make(chan Header, 1),
			}
			if tc.wantReady > 0 {
				hdr := Header{
					PacketType:  tc.packetType,
					PacketFlags: PacketFlagFirstFrag | PacketFlagLastFrag,
					PacketDRep:  settings.DataRepresentation,
					FragLength:  RequestSize,
				}
				if err := hdr.WriteTo(t.Context(), ndr.NDR20(wire.recv)); err != nil {
					t.Fatal(err)
				}
				wire.outQ <- hdr
			}
			close(wire.outQ)
			if _, err := conn.readPacket(t.Context(), wire, &Packet{}); !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			if got := len(wire.inQ); got != tc.wantReady {
				t.Fatalf("got %d Ready calls, want %d", got, tc.wantReady)
			}
		})
	}
}

func BenchmarkConcurrentInvoke(b *testing.B) {
	for _, words := range []int{1, 512} {
		for _, workers := range []int{1, 2, 4, 8, 16} {
			b.Run(fmt.Sprintf("words=%d/workers=%d", words, workers), func(b *testing.B) {
				conn := newEchoClient(b, words)
				ctx := b.Context()
				b.ReportAllocs()
				b.ResetTimer()
				var wg sync.WaitGroup
				for i := range workers {
					wg.Go(func() {
						op := &echoOperation{extra: make([]uint32, words-1)}
						for j := i; j < b.N; j += workers {
							op.request = uint32(j + 1)
							if err := conn.Invoke(ctx, op); err != nil {
								b.Error(err)
								return
							}
							if op.response != op.request {
								b.Errorf("got reply %d, want %d", op.response, op.request)
								return
							}
						}
					})
				}
				wg.Wait()
			})
		}
	}
}

func TestClientPacketMethodsAcrossFragments(t *testing.T) {
	ctx := t.Context()
	settings := NewTransport()
	conn := newTestClient(&transport{settings: &settings})
	conn.security = &Security{established: true, Level: AuthLevelConnect}
	wire := &call{
		xmit: make([]byte, settings.MaxXmitFrag),
		recv: make([]byte, settings.MaxRecvFrag),
		inQ:  make(chan error, 2),
		outQ: make(chan Header, 1),
	}

	// A caller can construct a Packet outside Invoke. The first response
	// fragment is larger than the preceding request.
	op := &echoOperation{extra: make([]uint32, 2)}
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
		if got := len(wire.inQ); got != 1 {
			t.Fatalf("got %d Ready calls, want 1", got)
		}
		<-wire.inQ
		if pkt.Len() != int(hdr.FragLength) {
			t.Fatalf("got fragment length %d, want %d", pkt.Len(), hdr.FragLength)
		}
	}
	readFragment(PacketFlagFirstFrag, 1, 2)
	readFragment(PacketFlagLastFrag, 3)
	if got := [3]uint32{op.response, op.extra[0], op.extra[1]}; got != [3]uint32{1, 2, 3} {
		t.Fatalf("got response %v, want [1 2 3]", got)
	}
}
