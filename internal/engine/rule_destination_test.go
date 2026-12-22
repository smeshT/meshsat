package engine

import (
	"context"
	"testing"

	"meshsat/internal/database"
	"meshsat/internal/directory"
)

// fakeResolver answers with contacts held in memory, so the decision
// ruleDestinations makes can be tested without a database.
type fakeResolver struct {
	byID   map[string]*directory.Contact
	byAddr map[string]*directory.Contact
}

func (f *fakeResolver) Resolve(_ context.Context, id string) (*directory.Contact, error) {
	c, ok := f.byID[id]
	if !ok {
		return nil, directory.ErrNotFound
	}
	return c, nil
}

func (f *fakeResolver) GetPolicy(context.Context, directory.PolicyScope, string) (*directory.DispatchPolicy, error) {
	return nil, nil
}

func (f *fakeResolver) FindByAddress(_ context.Context, k directory.Kind, v string) (*directory.Contact, error) {
	c, ok := f.byAddr[string(k)+"|"+v]
	if !ok {
		return nil, directory.ErrNotFound
	}
	return c, nil
}

// jackHasBoth is the case the operator asked for: one party, a Reticulum
// address and a Meshtastic one, so a forward can cross bearers.
func jackHasBoth() *fakeResolver {
	const lx = "0e66bf1e29792d9e95317f196a67ee0d"
	c := &directory.Contact{
		ID:          "jack",
		DisplayName: "Jack",
		Addresses: []directory.Address{
			{Kind: directory.KindReticulum, Value: lx, PrimaryRank: 0},
			{Kind: directory.KindMeshtastic, Value: "!8c488501", PrimaryRank: 1},
		},
	}
	return &fakeResolver{
		byID:   map[string]*directory.Contact{"jack": c},
		byAddr: map[string]*directory.Contact{string(directory.KindReticulum) + "|" + lx: c, string(directory.KindMeshtastic) + "|!8c488501": c},
	}
}

func ruleWith(dest, destContact string) database.AccessRule {
	return database.AccessRule{Name: "t", Destination: dest, DestinationContactID: destContact}
}

// A rule written before v92 has an empty destination. It must keep replying to
// the sender rather than quietly becoming a broadcast.
func TestRuleDestination_EmptyKeepsReplyToSender(t *testing.T) {
	d := &Dispatcher{}
	got := d.ruleDestinations(ruleWith("", ""), "!8c488501", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("empty destination: got %v", got)
	}
}

func TestRuleDestination_BroadcastCarriesNoAddress(t *testing.T) {
	d := &Dispatcher{}
	got := d.ruleDestinations(ruleWith("broadcast", ""), "!8c488501", "mesh")
	if len(got) != 1 || got[0] != "" {
		t.Fatalf("broadcast: got %v", got)
	}
}

func TestRuleDestination_LiteralIsVerbatim(t *testing.T) {
	d := &Dispatcher{}
	got := d.ruleDestinations(ruleWith("KK7XYZ-9", ""), "!8c488501", "aprs")
	if len(got) != 1 || got[0] != "KK7XYZ-9" {
		t.Fatalf("literal: got %v", got)
	}
}

// The operator's address book case: the party is named by contact, and the
// address comes from that contact in the form the target bearer reads.
func TestRuleDestination_ContactResolvesToTheAddressThatBearerReads(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}

	got := d.ruleDestinations(ruleWith("", "jack"), "whatever", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("mesh: got %v, want !8c488501", got)
	}

	got = d.ruleDestinations(ruleWith("", "jack"), "whatever", "lxmf")
	if len(got) != 1 || got[0] != "0e66bf1e29792d9e95317f196a67ee0d" {
		t.Fatalf("lxmf: got %v", got)
	}
}

// Named a contact with no address on the target bearer: fail closed, never
// broadcast an addressed message onto a public mesh.
func TestRuleDestination_ContactWithoutBearerAddressDrops(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}
	got := d.ruleDestinations(ruleWith("", "jack"), "x", "aprs")
	if got != nil {
		t.Fatalf("want nil (dropped), got %v", got)
	}
}

// The contact reference wins over the literal so the literal is not a silent
// second answer.
func TestRuleDestination_ContactWinsOverLiteral(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}
	got := d.ruleDestinations(ruleWith("!ffffffff", "jack"), "x", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("got %v, want the contact's address", got)
	}
}

// A rule naming nobody keeps today's behaviour: the sender, translated to the
// target bearer when that party is known there.
func TestRuleDestination_ReplyTranslatesAcrossBearers(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}

	// LXMF in, mesh out: the sender is Jack's Reticulum hash, the copy goes
	// to his node id.
	got := d.ruleDestinations(ruleWith("reply", ""), "lxmf:0e66bf1e29792d9e95317f196a67ee0d", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("lxmf->mesh: got %v", got)
	}

	// Mesh in, lxmf out: the reverse.
	got = d.ruleDestinations(ruleWith("", ""), "!8c488501", "lxmf")
	if len(got) != 1 || got[0] != "0e66bf1e29792d9e95317f196a67ee0d" {
		t.Fatalf("mesh->lxmf: got %v", got)
	}
}

// Same bearer: the sender is already the right coordinate, unchanged.
func TestRuleDestination_ReplySameBearerIsUntouched(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}
	got := d.ruleDestinations(ruleWith("reply", ""), "!8c488501", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("same bearer: got %v", got)
	}
}

// A sender nobody knows stays as it was: today's behaviour, not an error.
func TestRuleDestination_UnknownSenderPassesThrough(t *testing.T) {
	d := &Dispatcher{recipientResolver: jackHasBoth()}
	got := d.ruleDestinations(ruleWith("reply", ""), "!deadbeef", "lxmf")
	if len(got) != 1 || got[0] != "!deadbeef" {
		t.Fatalf("unknown sender: got %v", got)
	}
}
