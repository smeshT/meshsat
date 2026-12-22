package api

import (
	"testing"

	"meshsat/internal/database"
)

func rule(fwdTo, dest, destContact string) database.AccessRule {
	return database.AccessRule{ForwardTo: fwdTo, Destination: dest, DestinationContactID: destContact}
}

// Only the shape is checkable without having heard the address. [MESHSAT-1908]
func TestValidateRuleDestination_Shapes(t *testing.T) {
	const lx = "0e66bf1e29792d9e95317f196a67ee0d"
	for _, c := range []struct {
		name  string
		rule  database.AccessRule
		valid bool
	}{
		{"lxmf hash on lxmf", rule("lxmf_0", lx, ""), true},
		{"node id on lxmf", rule("lxmf_0", "!8c488501", ""), false},
		{"short hash on lxmf", rule("lxmf_0", "0e66bf1e", ""), false},
		{"non-hex on lxmf", rule("lxmf_0", "zz66bf1e29792d9e95317f196a67ee0d", ""), false},
		{"node id on mesh", rule("mesh_0", "!8c488501", ""), true},
		{"node id without bang on mesh", rule("mesh_0", "8c488501", ""), true},
		{"lxmf hash on mesh", rule("mesh_0", lx, ""), false},
		{"broadcast is not an address", rule("mesh_0", "broadcast", ""), true},
		{"reply is not an address", rule("mesh_0", "reply", ""), true},
		{"empty keeps today", rule("mesh_0", "", ""), true},
		// The operator's address book: a contact reference is resolved at
		// dispatch, so no shape to check here.
		{"contact reference", rule("mesh_0", "", "jack"), true},
		{"contact reference with a junk literal", rule("mesh_0", "garbage", "jack"), true},
		// A bearer this validator says nothing about is left alone.
		{"callsign on aprs", rule("aprs_0", "KK7XYZ-9", ""), true},
	} {
		got := validateRuleDestination(c.rule) == ""
		if got != c.valid {
			t.Errorf("%s: valid=%v, want %v", c.name, got, c.valid)
		}
	}
}
