package spnego

import (
	"context"
	"encoding/asn1"
	"fmt"

	"github.com/oiweiwei/go-msrpc/ssp/gssapi"
)

type Config struct {
	IsServer bool
	// The services available.
	Capabilities gssapi.Cap
	// The list of negotiated mechanisms.
	MechanismsList []gssapi.MechanismFactory
	// Require mechanism list MIC.
	RequireMechanismListMIC bool
	// Do not send the mechanism list MIC (RFC 4178, section 5: optional if the preferred mechanism of the initiator
	// is selected). For the peers that do not support it: sending the MIC consumes a sequence number of the
	// mechanism, which Windows Server 2003 does not count, and its first protected message is rejected.
	NoMechanismListMIC bool
}

type SelectedMechanism struct {
	gssapi.Mechanism
	OID        asn1.ObjectIdentifier
	Optimistic bool
}

func (s SelectedMechanism) IsValid() bool {
	return s.Mechanism != nil && len(s.OID) > 0
}

// Matches function returns true if the oid is the one the mechanism was selected under or one of
// the types of the mechanism itself (the embedded interface does not promote SecondaryType).
func (s SelectedMechanism) Matches(oid gssapi.OID) bool {
	return (gssapi.OID)(s.OID).Equal(oid) || gssapi.MatchesType(s.Mechanism, oid)
}

func (s SelectedMechanism) MechanismEx() (gssapi.MechanismEx, bool) {
	mechEx, ok := (any)(s.Mechanism).(gssapi.MechanismEx)
	return mechEx, ok
}

type MechanismOption struct {
	// OID of the mechanism.
	OID asn1.ObjectIdentifier
	// Optimistic indicates whether the mechanism was selected optimistically (the first mechanism of the initiator).
	Optimistic bool
}

func NewSelectedMechanism(ctx context.Context, factory gssapi.MechanismFactory, opts MechanismOption) (SelectedMechanism, error) {

	mech, err := factory.New(ctx)
	if err != nil {
		return SelectedMechanism{}, fmt.Errorf("mechanism new: %w", err)
	}

	ret := SelectedMechanism{
		Mechanism: mech,
		OID:       (asn1.ObjectIdentifier)(mech.Type()),
	}

	if len(opts.OID) > 0 {
		ret.OID = opts.OID
	}

	if opts.Optimistic {
		ret.Optimistic = true
	}

	return ret, nil
}

type Authentifier struct {
	// The authentifier configuration.
	*Config
	// The selected mechanism.
	Mechanism SelectedMechanism
	// The retrieved Mechanism List.
	RetrievedMechanismList []asn1.ObjectIdentifier
}

func (a *Authentifier) Negotiate(ctx context.Context) ([]byte, error) {

	var err error

	a.Mechanism, err = NewSelectedMechanism(ctx, a.MechanismsList[0], MechanismOption{Optimistic: true})
	if err != nil {
		return nil, fmt.Errorf("spnego: init: %w", err)
	}

	// initiate payload.

	mechTok, err := a.Mechanism.Init(ctx, &gssapi.Token{})
	if err != nil {
		return nil, fmt.Errorf("spnego: init: mechanism: %w", err)
	}

	neg := &NegTokenInit{
		MechTypes: a.MakeMechanismList(ctx),
		MechToken: mechTok.Payload,
	}

	b, err := neg.Marshal(ctx)
	if err != nil {
		return nil, fmt.Errorf("spnego: init: marshal neg token init: %w", err)
	}

	return b, nil
}

func (a *Authentifier) Reject(ctx context.Context) ([]byte, error) {

	resp := &NegTokenResp{
		State:    Reject,
		IsTarget: true,
	}

	b, err := resp.Marshal(ctx)
	if err != nil {
		return nil, fmt.Errorf("spnego: reject: marshal neg token resp: %w", err)
	}

	return b, nil
}

const Init2HintName = "not_defined_in_RFC4178@please_ignore"

func (a *Authentifier) ServerRespond(ctx context.Context, b []byte) ([]byte, error) {

	var err error

	if len(b) == 0 {

		init2 := &NegTokenInit{
			MechTypes: a.MakeMechanismList(ctx),
			HintName:  Init2HintName,
		}

		a.RetrievedMechanismList = init2.MechTypes

		if a.Mechanism, err = a.SelectMechanism(ctx); err != nil {
			return nil, err
		}

		if !a.Mechanism.IsValid() {
			return nil, fmt.Errorf("spnego: init: no mechanism selected")
		}

		tok, err := a.Mechanism.Accept(ctx, &gssapi.Token{})
		if err != nil {
			return nil, fmt.Errorf("spnego: init: mechanism accept: %w", err)
		}

		init2.MechToken = tok.Payload

		b, err := init2.Marshal(ctx)
		if err != nil {
			return nil, fmt.Errorf("spnego: init: marshal neg token init: %w", err)
		}

		return b, nil
	}

	if a.IsNegTokenInit(ctx, b) {

		init := &NegTokenInit{}

		if err := init.Unmarshal(ctx, b); err != nil {
			return nil, fmt.Errorf("spnego: init: unmarshal neg token init: %w", err)
		}

		a.RetrievedMechanismList = init.MechTypes

		if a.Mechanism, err = a.SelectMechanism(ctx); err != nil {
			return nil, fmt.Errorf("spnego: init: select mechanism: %w", err)
		}

		if !a.Mechanism.IsValid() {
			return nil, fmt.Errorf("spnego: init: no mechanism selected")
		}

		if !a.Mechanism.Optimistic {
			// the optimistic token belongs to the first mechanism of the initiator, not to the
			// selected one: discard it and let the initiator start the selected mechanism
			// (RFC 4178, section 4.2.2).
			b, err := (&NegTokenResp{SupportedMech: a.Mechanism.OID, State: AcceptIncomplete, IsTarget: true}).Marshal(ctx)
			if err != nil {
				return nil, fmt.Errorf("spnego: init: marshal neg token resp: %w", err)
			}
			return b, nil
		}

		tok, err := a.Mechanism.Accept(ctx, &gssapi.Token{Payload: init.MechToken})
		if err != nil {
			return nil, fmt.Errorf("spnego: init: mechanism accept: %w", err)
		}

		resp := &NegTokenResp{
			SupportedMech: a.Mechanism.OID,
			ResponseToken: tok.Payload,
			State:         AcceptIncomplete,
			IsTarget:      true,
		}

		if gssapi.IsComplete(ctx) {

			// create mechanism list mic.
			sgn, err := a.ComputeSignature(ctx, init.MechTokenMIC)
			if err != nil {
				return nil, fmt.Errorf("spnego: init: compute mech list mic: %w", err)
			}

			resp.MechListMIC = sgn
			resp.State = AcceptCompleted
		}

		b, err := resp.Marshal(ctx)
		if err != nil {
			return nil, fmt.Errorf("spnego: init: marshal neg token resp: %w", err)
		}

		return b, nil
	}

	var resp = new(NegTokenResp)

	if err := resp.Unmarshal(ctx, b); err != nil {
		return nil, fmt.Errorf("spnego: init: unmarshal neg token resp: %w", err)
	}

	mechTok, err := a.Mechanism.Accept(ctx, &gssapi.Token{Payload: resp.ResponseToken})
	if err != nil {
		return nil, fmt.Errorf("spnego: init: mechanism accept: %w", err)
	}

	micTok := resp.MechListMIC

	resp = &NegTokenResp{
		SupportedMech: a.Mechanism.OID,
		ResponseToken: mechTok.Payload,
		State:         AcceptIncomplete,
		IsTarget:      true,
	}

	if a.Config.RequireMechanismListMIC {
		resp.State = RequestMIC
	}

	if gssapi.IsComplete(ctx) {
		if len(micTok) == 0 && a.Config.RequireMechanismListMIC {
			return nil, fmt.Errorf("spnego: init: mechanism list mic required but not provided")
		}
		// verify the mechanism list mic.
		resp.MechListMIC, err = a.ComputeSignature(ctx, micTok)
		if err != nil {
			return nil, fmt.Errorf("spnego: init: compute mech list mic: %w", err)
		}
		resp.State = AcceptCompleted
	}

	b, err = resp.Marshal(ctx)
	if err != nil {
		return nil, fmt.Errorf("spnego: init: marshal neg token resp: %w", err)
	}

	return b, nil
}

// ComputeSignature verifies the mechanism list MIC of the initiator and returns the MIC of the acceptor. The MIC is
// optional (RFC 4178, section 5): the acceptor answers with one only if the initiator sent one (or it is required),
// as the initiator does not expect it otherwise (and its sequence numbers would diverge).
func (a *Authentifier) ComputeSignature(ctx context.Context, tok []byte) ([]byte, error) {

	var sgn []byte

	if len(tok) == 0 && a.Config.RequireMechanismListMIC {
		return nil, fmt.Errorf("spnego: init: mech list mic is required but was not sent")
	}

	if len(tok) > 0 || a.Config.RequireMechanismListMIC {

		// create mechanism list mic.

		b, err := asn1.Marshal(a.MakeMechanismList(ctx))
		if err != nil {
			return nil, fmt.Errorf("spnego: init: marshal mech list: %w", err)
		}

		if len(tok) > 0 {
			if err := a.Mechanism.VerifySignature(ctx, &gssapi.MessageToken{Payload: b, Signature: tok}); err != nil {
				return nil, fmt.Errorf("spnego: init: verify mech list mic: %w", err)
			}
		}

		msgTok, err := a.Mechanism.MakeSignature(ctx, &gssapi.MessageToken{Payload: b})
		if err != nil {
			return nil, fmt.Errorf("spnego: init: make mech list signature: %w", err)
		}

		sgn = msgTok.Signature
	}

	rst, ok := (any)(a.Mechanism.Mechanism).(interface{ ResetSecurityService(context.Context) error })
	if ok {
		if err := rst.ResetSecurityService(ctx); err != nil {
			return nil, fmt.Errorf("spnego: init: reset security service: %w", err)
		}
	}

	return sgn, nil
}

func (a *Authentifier) Respond(ctx context.Context, b []byte) ([]byte, error) {

	var err error

	resp := &NegTokenResp{}

	if a.IsNegTokenInit(ctx, b) {

		init := &NegTokenInit{}

		if err := init.Unmarshal(ctx, b); err != nil {
			return nil, fmt.Errorf("spnego: init: unmarshal neg token init: %w", err)
		}

		a.RetrievedMechanismList = init.MechTypes

		if a.Mechanism, err = a.SelectMechanism(ctx); err != nil {
			return nil, gssapi.ErrFailure
		}

		if !a.Mechanism.IsValid() {
			return nil, gssapi.ErrUnavailable
		}

	} else {

		if err := resp.Unmarshal(ctx, b); err != nil {
			return nil, fmt.Errorf("spnego: init: unmarshal response: %w", err)
		}

		if resp.State == Reject {
			return nil, fmt.Errorf("spnego: init: %w", ErrReject)
		}

		if len(resp.SupportedMech) > 0 && !a.Mechanism.Matches((gssapi.OID)(resp.SupportedMech)) {
			// the acceptor selected another mechanism than the optimistic one: start it
			// (its first token goes into the next negTokenResp, RFC 4178, section 4.2.2).
			if a.Mechanism, err = a.SelectSupportedMechanism(ctx, resp.SupportedMech); err != nil {
				return nil, err
			}
			resp.ResponseToken = nil
		}

		if resp.State == AcceptCompleted {

			if len(resp.ResponseToken) > 0 {
				_, err = a.Mechanism.Init(ctx, &gssapi.Token{Payload: resp.ResponseToken})
				if err != nil {
					return nil, fmt.Errorf("spnego: init: mechanism init: %w", err)
				}
			}

			// the spnego negotiation completed successfully, verify
			// the mechanism list mic.

			b, err := asn1.Marshal(a.MakeMechanismList(ctx))
			if err != nil {
				return nil, fmt.Errorf("spnego: init: marshal mech list: %w", err)
			}

			if len(resp.MechListMIC) > 0 || a.Config.RequireMechanismListMIC {
				err = a.Mechanism.VerifySignature(ctx, &gssapi.MessageToken{Payload: b, Signature: resp.MechListMIC})
				if err != nil {
					return nil, fmt.Errorf("spnego: init: verify mech list mic: %w", err)
				}
			}

			// reset the security service.
			// (note that sequence number must not be resetted, only cipher sequence).

			rst, ok := (any)(a.Mechanism.Mechanism).(interface{ ResetSecurityService(context.Context) error })
			if ok {
				if err := rst.ResetSecurityService(ctx); err != nil {
					return nil, fmt.Errorf("spnego: init: reset security service: %w", err)
				}
			}

			return nil, nil
		}
	}

	mechTok, err := a.Mechanism.Init(ctx, &gssapi.Token{
		Payload: resp.ResponseToken,
	})
	if err != nil {
		return nil, err
	}

	resp = &NegTokenResp{
		ResponseToken: mechTok.Payload,
	}

	if gssapi.IsComplete(ctx) {

		// create mechanism list mic.

		if !a.Config.NoMechanismListMIC {

			b, err := asn1.Marshal(a.MakeMechanismList(ctx))
			if err != nil {
				return nil, fmt.Errorf("spnego: init: marshal mech list: %w", err)
			}

			sgn, err := a.Mechanism.MakeSignature(ctx, &gssapi.MessageToken{Payload: b})
			if err != nil {
				return nil, fmt.Errorf("spnego: init: make mech list signature: %w", err)
			}

			resp.MechListMIC = sgn.Signature
		}

		rst, ok := interface{}(a.Mechanism.Mechanism).(interface{ ResetSecurityService(context.Context) error })
		if ok {
			if err := rst.ResetSecurityService(ctx); err != nil {
				return nil, fmt.Errorf("spnego: init: reset security service: %w", err)
			}
		}

	}

	b, err = resp.Marshal(ctx)
	if err != nil {
		return nil, fmt.Errorf("spnego: init: marshal neg token resp: %w", err)
	}

	return b, nil
}

func (a *Authentifier) IsNegTokenInit(ctx context.Context, b []byte) bool {
	return len(b) > 0 && b[0] == 0x60 // Application|0
}

func (a *Authentifier) MakeMechanismList(ctx context.Context) []asn1.ObjectIdentifier {

	if len(a.RetrievedMechanismList) != 0 {
		return a.RetrievedMechanismList
	}

	mechTypes := make([]asn1.ObjectIdentifier, len(a.Config.MechanismsList))

	for i, mech := range a.Config.MechanismsList {
		mechTypes[i] = (asn1.ObjectIdentifier)(mech.Type())
	}

	return mechTypes
}

// SelectSupportedMechanism function returns the new instance of the mechanism the acceptor
// selected (supportedMech), which must be one of the mechanisms the initiator offered.
func (a *Authentifier) SelectSupportedMechanism(ctx context.Context, oid asn1.ObjectIdentifier) (SelectedMechanism, error) {

	for i := range a.MechanismsList {
		if gssapi.MatchesType(a.MechanismsList[i], (gssapi.OID)(oid)) {
			m, err := a.MechanismsList[i].New(ctx)
			if err != nil {
				return SelectedMechanism{}, fmt.Errorf("spnego: init: supported mechanism %v: %w", oid, err)
			}
			return SelectedMechanism{
				Mechanism:  m,
				OID:        oid,
				Optimistic: false,
			}, nil
		}
	}

	return SelectedMechanism{}, fmt.Errorf("spnego: init: acceptor selected a mechanism that was not offered: %v", oid)
}

func (a *Authentifier) SelectMechanism(ctx context.Context) (SelectedMechanism, error) {

	var err error

	// select the mechanism from the retrieved list, in the order of preference of the initiator.
	for j, rm := range a.RetrievedMechanismList {
		for i := range a.MechanismsList {
			if gssapi.MatchesType(a.MechanismsList[i], (gssapi.OID)(rm)) {
				if a.Mechanism, err = NewSelectedMechanism(ctx, a.MechanismsList[i], MechanismOption{
					OID:        rm,
					Optimistic: j == 0,
				}); err != nil {
					continue
				}
				return a.Mechanism, nil
			}
		}
	}

	return SelectedMechanism{}, err
}
