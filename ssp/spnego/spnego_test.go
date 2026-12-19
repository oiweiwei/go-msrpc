package spnego

import (
	"context"
	"encoding/asn1"
	"fmt"
	"reflect"
	"testing"

	"github.com/oiweiwei/go-msrpc/ssp/gssapi"
)

func TestNegTokenInit2(t *testing.T) {

	negInit2 := &NegTokenInit{
		MechTypes:    []asn1.ObjectIdentifier{MechanismTypeSPNEGO},
		HintName:     HintName,
		HintAddress:  []byte{1, 2, 3},
		MechToken:    []byte{1, 2, 3, 4},
		MechTokenMIC: []byte{5, 6, 7, 8},
	}

	b, err := negInit2.Marshal(context.Background())
	if err != nil {
		t.Errorf("init2: marshal: %v", err)
	}

	negInit2Exp := &NegTokenInit{}

	if err := negInit2Exp.Unmarshal(context.Background(), b); err != nil {
		t.Errorf("init2: unmarshal: %v", err)
	}

	if !reflect.DeepEqual(negInit2, negInit2Exp) {
		t.Errorf("neg init 2 marshal/unmarshal does not match")
	}

	fmt.Println(negInit2)
	fmt.Println(negInit2Exp)
}

// fakeMechanism records what the authentifier hands to the mechanism.
type fakeMechanism struct {
	oid       gssapi.OID
	secondary []gssapi.OID
	accepted  [][]byte // payloads passed to Accept
	resets    int
}

func (m *fakeMechanism) Type() gssapi.OID                             { return m.oid }
func (m *fakeMechanism) SecondaryType() []gssapi.OID                  { return m.secondary }
func (m *fakeMechanism) ResetSecurityService(context.Context) error   { m.resets++; return nil }
func (m *fakeMechanism) Capabilities(context.Context) gssapi.Cap      { return 0 }
func (m *fakeMechanism) WrapSizeLimit(context.Context, int, bool) int { return 0 }
func (m *fakeMechanism) Init(ctx context.Context, tok *gssapi.Token) (*gssapi.Token, error) {
	return &gssapi.Token{Payload: []byte("init:" + m.oid.String())}, nil
}
func (m *fakeMechanism) Accept(ctx context.Context, tok *gssapi.Token) (*gssapi.Token, error) {
	m.accepted = append(m.accepted, tok.Payload)
	return &gssapi.Token{Payload: []byte("accept:" + m.oid.String())}, nil
}
func (m *fakeMechanism) Wrap(context.Context, *gssapi.MessageToken) (*gssapi.MessageToken, error) {
	return nil, nil
}
func (m *fakeMechanism) Unwrap(context.Context, *gssapi.MessageToken) (*gssapi.MessageToken, error) {
	return nil, nil
}
func (m *fakeMechanism) MakeSignature(context.Context, *gssapi.MessageToken) (*gssapi.MessageToken, error) {
	return &gssapi.MessageToken{}, nil
}
func (m *fakeMechanism) VerifySignature(context.Context, *gssapi.MessageToken) error { return nil }

// fakeFactory is a mechanism factory with optional secondary types (gssapi.MechanismWithSecondaryType).
type fakeFactory struct {
	oid       asn1.ObjectIdentifier
	secondary []gssapi.OID
	mech      *fakeMechanism
}

func (f fakeFactory) New(context.Context) (gssapi.Mechanism, error) {
	if f.mech != nil {
		return f.mech, nil
	}
	return &fakeMechanism{oid: gssapi.OID(f.oid)}, nil
}
func (f fakeFactory) DefaultConfig(context.Context) (gssapi.MechanismConfig, error) {
	return nil, nil
}
func (f fakeFactory) Type() gssapi.OID            { return gssapi.OID(f.oid) }
func (f fakeFactory) SecondaryType() []gssapi.OID { return f.secondary }

var (
	oidNTLM   = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 2, 2, 10}
	oidKRB5   = asn1.ObjectIdentifier{1, 2, 840, 113554, 1, 2, 2}
	oidMSKRB5 = asn1.ObjectIdentifier{1, 2, 840, 48018, 1, 2, 2}
	// the Kerberos factory as the krb5 package declares it: the Microsoft identifier is a secondary type.
	krb5Factory = fakeFactory{oid: oidKRB5, secondary: []gssapi.OID{gssapi.OID(oidMSKRB5)}}
)

// The acceptor selects in the order of the initiator, matches secondary types (Windows lists the
// Microsoft Kerberos identifier first and sends the optimistic token under it), names the
// identifier as the initiator listed it, and knows whether the selection is the optimistic one.
func TestSelectMechanism(t *testing.T) {
	for _, tc := range []struct {
		name           string
		acceptor       []gssapi.MechanismFactory
		initiator      []asn1.ObjectIdentifier
		wantSelected   asn1.ObjectIdentifier
		wantOptimistic bool
	}{
		{"windows kerberos alias first", []gssapi.MechanismFactory{fakeFactory{oid: oidNTLM}, krb5Factory},
			[]asn1.ObjectIdentifier{oidMSKRB5, oidKRB5, oidNTLM}, oidMSKRB5, true},
		{"initiator order wins over acceptor order", []gssapi.MechanismFactory{krb5Factory, fakeFactory{oid: oidNTLM}},
			[]asn1.ObjectIdentifier{oidNTLM, oidKRB5}, oidNTLM, true},
		{"first offered mechanism not supported", []gssapi.MechanismFactory{fakeFactory{oid: oidNTLM}},
			[]asn1.ObjectIdentifier{oidMSKRB5, oidKRB5, oidNTLM}, oidNTLM, false},
		{"alias without secondary type is not matched", []gssapi.MechanismFactory{fakeFactory{oid: oidKRB5}, fakeFactory{oid: oidNTLM}},
			[]asn1.ObjectIdentifier{oidMSKRB5, oidNTLM}, oidNTLM, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Authentifier{Config: &Config{MechanismsList: tc.acceptor}, RetrievedMechanismList: tc.initiator}
			if _, err := a.SelectMechanism(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !a.Mechanism.OID.Equal(tc.wantSelected) || a.Mechanism.Optimistic != tc.wantOptimistic {
				t.Fatalf("selected %v optimistic %v, want %v %v", a.Mechanism.OID, a.Mechanism.Optimistic, tc.wantSelected, tc.wantOptimistic)
			}
		})
	}
}

// The optimistic token belongs to the first mechanism of the initiator: the acceptor passes it to the
// selected mechanism only if that is the first one; otherwise it answers with supportedMech and no
// token (RFC 4178, section 4.2.2).
func TestServerRespondOptimisticToken(t *testing.T) {
	for _, tc := range []struct {
		name         string
		offered      []asn1.ObjectIdentifier
		wantAccepted bool
		wantSupport  asn1.ObjectIdentifier
	}{
		{"selected is the optimistic mechanism", []asn1.ObjectIdentifier{oidNTLM, oidKRB5}, true, oidNTLM},
		{"selected is not the optimistic mechanism", []asn1.ObjectIdentifier{oidKRB5, oidNTLM}, false, oidNTLM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mech := &fakeMechanism{oid: gssapi.OID(oidNTLM)}
			a := &Authentifier{Config: &Config{IsServer: true, MechanismsList: []gssapi.MechanismFactory{fakeFactory{oid: oidNTLM, mech: mech}}}}
			init, err := (&NegTokenInit{MechTypes: tc.offered, MechToken: []byte("optimistic")}).Marshal(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b, err := a.ServerRespond(context.Background(), init)
			if err != nil {
				t.Fatal(err)
			}
			resp := &NegTokenResp{}
			if err := resp.Unmarshal(context.Background(), b); err != nil {
				t.Fatal(err)
			}
			if got := len(mech.accepted) == 1 && string(mech.accepted[0]) == "optimistic"; got != tc.wantAccepted {
				t.Fatalf("optimistic token accepted %v (calls %q), want %v", got, mech.accepted, tc.wantAccepted)
			}
			if !resp.SupportedMech.Equal(tc.wantSupport) || resp.State != AcceptIncomplete {
				t.Fatalf("response supportedMech %v state %v", resp.SupportedMech, resp.State)
			}
			if !tc.wantAccepted && len(resp.ResponseToken) != 0 {
				t.Fatalf("response token %q, want none", resp.ResponseToken)
			}
		})
	}
}

// The initiator follows the acceptor's supportedMech: another mechanism is started (its first token
// is sent), a secondary type of the current mechanism is not a switch.
func TestRespondSupportedMechanism(t *testing.T) {
	for _, tc := range []struct {
		name      string
		supported asn1.ObjectIdentifier
		wantToken string
		restart   bool
	}{
		{"acceptor selects another mechanism", oidNTLM, "init:" + gssapi.OID(oidNTLM).String(), true},
		{"acceptor names the secondary type", oidMSKRB5, "init:" + gssapi.OID(oidKRB5).String(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Authentifier{Config: &Config{MechanismsList: []gssapi.MechanismFactory{krb5Factory, fakeFactory{oid: oidNTLM}}}}
			mech := &fakeMechanism{oid: gssapi.OID(oidKRB5), secondary: []gssapi.OID{gssapi.OID(oidMSKRB5)}}
			a.Mechanism = SelectedMechanism{Mechanism: mech, OID: oidKRB5, Optimistic: true}
			in, err := (&NegTokenResp{SupportedMech: tc.supported, State: AcceptIncomplete, IsTarget: true}).Marshal(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b, err := a.Respond(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			out := &NegTokenResp{}
			if err := out.Unmarshal(context.Background(), b); err != nil {
				t.Fatal(err)
			}
			if restarted := a.Mechanism.Mechanism != gssapi.Mechanism(mech); restarted != tc.restart {
				t.Fatalf("mechanism restarted %v, want %v", restarted, tc.restart)
			}
			if string(out.ResponseToken) != tc.wantToken {
				t.Fatalf("response token %q, want %q", out.ResponseToken, tc.wantToken)
			}
		})
	}
}

func TestComputeSignatureRequiredMIC(t *testing.T) {
	a := &Authentifier{Config: &Config{RequireMechanismListMIC: true, MechanismsList: []gssapi.MechanismFactory{krb5Factory}}}
	a.Mechanism = SelectedMechanism{Mechanism: &fakeMechanism{oid: gssapi.OID(oidKRB5)}, OID: oidKRB5}
	if _, err := a.ComputeSignature(context.Background(), nil); err == nil {
		t.Fatal("missing initiator mech list mic accepted while required")
	}
	a.Config.RequireMechanismListMIC = false
	if sgn, err := a.ComputeSignature(context.Background(), nil); err != nil || sgn != nil {
		t.Fatalf("optional mic: sgn %v err %v", sgn, err)
	}
}

// The optional ResetSecurityService of the mechanism (NTLM re-creates its ciphers after the
// mech list MIC) must be reached through SelectedMechanism, which embeds only the interface.
func TestComputeSignatureResetsSecurityService(t *testing.T) {
	mech := &fakeMechanism{oid: gssapi.OID(oidNTLM)}
	a := &Authentifier{Config: &Config{MechanismsList: []gssapi.MechanismFactory{fakeFactory{oid: oidNTLM}}}}
	a.Mechanism = SelectedMechanism{Mechanism: mech, OID: oidNTLM}
	if _, err := a.ComputeSignature(context.Background(), []byte("mic")); err != nil {
		t.Fatal(err)
	}
	if mech.resets != 1 {
		t.Fatalf("security service reset %d times, want 1", mech.resets)
	}
}
