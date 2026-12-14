package dcom

import "testing"

func TestDualStringArrayInvalidSecurityOffset(t *testing.T) {
	a := &DualStringArray{SecurityOffset: 3, StringArray: []uint16{7, 0}}
	if got := a.GetStringBindings(); len(got) != 0 {
		t.Fatalf("unexpected string bindings: %v", got)
	}
	if got := a.GetSecurityBindings(); len(got) != 0 {
		t.Fatalf("unexpected security bindings: %v", got)
	}
}

func TestDualStringArrayBindings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		bindings []uint16
		security []uint16
	}{
		{"complete", []uint16{7, 'a', 0, 0}, []uint16{10, 0xffff, 'b', 0, 0}},
		{"unterminated", []uint16{7, 'a', 0, 7, 'x'}, []uint16{10, 0xffff, 'b', 0, 10, 0xffff, 'y'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &DualStringArray{
				SecurityOffset: uint16(len(tc.bindings)),
				StringArray:    append(tc.bindings, tc.security...),
			}
			bindings, security := a.GetStringBindings(), a.GetSecurityBindings()
			if len(bindings) != 1 || len(security) != 1 {
				t.Fatalf("got %d string and %d security bindings, want one of each", len(bindings), len(security))
			}
			wantBinding := StringBinding{TowerID: 7, NetworkAddr: "a"}
			if *bindings[0] != wantBinding {
				t.Errorf("got %+v, want %+v", *bindings[0], wantBinding)
			}
			wantSecurity := SecurityBinding{AuthnType: 10, AuthzService: 0xffff, PrincipalName: "b"}
			if *security[0] != wantSecurity {
				t.Errorf("got %+v, want %+v", *security[0], wantSecurity)
			}
		})
	}
}
