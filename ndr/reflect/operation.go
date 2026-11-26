package reflect

import (
	"context"
	"fmt"

	"github.com/oiweiwei/go-msrpc/ndr"
)

// OperationDesc describes an operation of an interface: its number and the messages of the
// call, structs whose Params is true.
type OperationDesc struct {
	// Name is the name of the operation, e.g. "/t5/v1/Op".
	Name string
	// Num is the operation number.
	Num int
	// Request is the message of the parameters that are in.
	Request *TypeDesc
	// Response is the message of the parameters that are out, and of the return value.
	Response *TypeDesc
}

// Validate function checks the descriptor of the operation.
func (d *OperationDesc) Validate() error {
	for _, m := range []*TypeDesc{d.Request, d.Response} {
		if m == nil || m.Kind != KindStruct || !m.Params {
			return fmt.Errorf("ndr: %s: a message is a struct of parameters", d.Name)
		}
		if err := m.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Call is a call of an operation: the values of the request and of the response. It is an
// ndr.Operation, so it can be invoked by a client and be served.
type Call struct {
	desc     *OperationDesc
	request  *Struct
	response *Struct
}

var _ ndr.Operation = (*Call)(nil)

// NewCall function returns a call of the operation with the parameters zero.
func NewCall(d *OperationDesc) *Call {
	return &Call{desc: d, request: NewStruct(d.Request), response: NewStruct(d.Response)}
}

// Desc function returns the operation.
func (c *Call) Desc() *OperationDesc { return c.desc }

// Request function returns the parameters that are in.
func (c *Call) Request() *Struct { return c.request }

// Response function returns the parameters that are out and the return value.
func (c *Call) Response() *Struct { return c.response }

// OpNum function implements the ndr.Operation interface.
func (c *Call) OpNum() int { return c.desc.Num }

// OpName function implements the ndr.Operation interface.
func (c *Call) OpName() string { return c.desc.Name }

// MarshalNDRRequest function implements the ndr.Operation interface.
func (c *Call) MarshalNDRRequest(ctx context.Context, w ndr.Writer) error {
	return c.request.MarshalNDR(ctx, w)
}

// UnmarshalNDRRequest function implements the ndr.Operation interface.
func (c *Call) UnmarshalNDRRequest(ctx context.Context, r ndr.Reader) error {
	return c.request.UnmarshalNDR(ctx, r)
}

// MarshalNDRResponse function implements the ndr.Operation interface.
func (c *Call) MarshalNDRResponse(ctx context.Context, w ndr.Writer) error {
	return c.response.MarshalNDR(ctx, w)
}

// UnmarshalNDRResponse function implements the ndr.Operation interface.
func (c *Call) UnmarshalNDRResponse(ctx context.Context, r ndr.Reader) error {
	return c.response.UnmarshalNDR(ctx, r)
}
