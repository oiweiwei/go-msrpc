package dcerpc

import "testing"

type closeCountingConn struct {
	RawConn
	closes int
}

func (c *closeCountingConn) Close() error {
	c.closes++
	return nil
}

func TestShutdownBeforeBind(t *testing.T) {
	raw := &closeCountingConn{}
	tr := &transport{cc: NewBufferedConn(raw, 0)}

	// The parent connection and the transport's asynchronous close can both
	// reach shutdown after an unsuccessful bind.
	for range 2 {
		if err := tr.shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if raw.closes != 1 {
		t.Fatalf("raw connection closed %d times, want 1", raw.closes)
	}
}
