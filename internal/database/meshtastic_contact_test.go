package database

import "testing"

// A node that announces itself twice must not become two contacts, and a
// rename must follow the node rather than create a second address.
func TestUpsertMeshtasticContact(t *testing.T) {
	db := newTestDB(t)

	id1, err := db.UpsertMeshtasticContact("!7a0f27fd", "Node B", "B")
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	c, err := db.ResolveContact("meshtastic", "!7a0f27fd")
	if err != nil {
		t.Fatalf("resolve after insert: %v", err)
	}
	if c.ID != id1 {
		t.Errorf("resolved %d, want the inserted %d", c.ID, id1)
	}
	if c.DisplayName != "Node B" {
		t.Errorf("display name %q, want %q", c.DisplayName, "Node B")
	}
	if len(c.Addresses) != 1 || c.Addresses[0].Type != "meshtastic" {
		t.Fatalf("addresses %+v, want one meshtastic address", c.Addresses)
	}
	if c.Addresses[0].Label != "B" {
		t.Errorf("label %q, want the short name %q", c.Addresses[0].Label, "B")
	}
	if !c.Addresses[0].IsPrimary {
		t.Error("the node address is not primary: a send to this contact has nowhere to go")
	}

	// Same node, new name: one contact, renamed.
	id2, err := db.UpsertMeshtasticContact("!7a0f27fd", "Node B renamed", "BR")
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if id2 != id1 {
		t.Errorf("second announcement created contact %d, want the existing %d", id2, id1)
	}
	all, err := db.GetContacts()
	if err != nil {
		t.Fatalf("get contacts: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("%d contacts after two announcements, want 1", len(all))
	}
	if all[0].DisplayName != "Node B renamed" {
		t.Errorf("rename did not take: %q", all[0].DisplayName)
	}

	// Two different nodes are two contacts.
	if _, err := db.UpsertMeshtasticContact("!a35b5ecc", "Tower", "TWR"); err != nil {
		t.Fatalf("third upsert: %v", err)
	}
	all, _ = db.GetContacts()
	if len(all) != 2 {
		t.Fatalf("%d contacts, want 2", len(all))
	}
}

// A node with no name set is still addressable.
func TestUpsertMeshtasticContactFallsBackToID(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.UpsertMeshtasticContact("!0000beef", "", ""); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	c, err := db.ResolveContact("meshtastic", "!0000beef")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if c.DisplayName != "!0000beef" {
		t.Errorf("display name %q, want the node id", c.DisplayName)
	}
}

func TestUpsertMeshtasticContactRequiresNodeID(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.UpsertMeshtasticContact("", "Name", "N"); err == nil {
		t.Error("an empty node id was accepted")
	}
}
