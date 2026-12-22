package engine

import (
	"context"
	"testing"

	"meshsat/internal/directory"
)

// An announce proves a machine exists, not who owns it. A peer nobody has
// named must not become a contact: that is how a device ends up in the
// address book wearing its own name. [MESHSAT-1908]
func TestDirectoryLXMFContacts_UnknownPeerIsNotAContact(t *testing.T) {
	db := testDB(t)
	store := directory.NewSQLStore(db.DB)
	w := &DirectoryLXMFContacts{Store: store}

	const dest = "e43f715ea099b4c544b2b39e0d756cf4"
	if err := w.RecordPeer(context.Background(), dest, "sjgraph"); err != nil {
		t.Fatal(err)
	}

	c, err := store.FindByAddress(context.Background(), directory.KindReticulum, dest)
	if err == nil && c != nil {
		t.Fatalf("an unknown peer became contact %q", c.DisplayName)
	}
	all, err := store.ListContacts(context.Background(), directory.ContactFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Fatalf("contacts created from nothing: %d", len(all))
	}
}

// A peer that is already somebody's address keeps that contact, and the
// name it announces lands on the address row, never on the contact.
func TestDirectoryLXMFContacts_KnownPeerUpdatesTheAddressLabel(t *testing.T) {
	db := testDB(t)
	store := directory.NewSQLStore(db.DB)
	w := &DirectoryLXMFContacts{Store: store}

	const dest = "0e66bf1e29792d9e95317f196a67ee0d"
	jack := &directory.Contact{DisplayName: "Jack", Origin: directory.OriginLocal}
	if err := store.CreateContact(context.Background(), jack); err != nil {
		t.Fatal(err)
	}
	addr := &directory.Address{ContactID: jack.ID, Kind: directory.KindReticulum, Value: dest}
	if err := store.AddAddress(context.Background(), addr); err != nil {
		t.Fatal(err)
	}

	if err := w.RecordPeer(context.Background(), dest, "sjgraph"); err != nil {
		t.Fatal(err)
	}

	got, err := store.Resolve(context.Background(), jack.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Jack" {
		t.Fatalf("the contact was renamed to %q", got.DisplayName)
	}
	if len(got.Addresses) != 1 || got.Addresses[0].Label != "sjgraph" {
		t.Fatalf("address label: %+v", got.Addresses)
	}
}

// Anything that is not a 32-hex destination hash is not an LXMF peer.
func TestDirectoryLXMFContacts_IgnoresNonHashes(t *testing.T) {
	db := testDB(t)
	store := directory.NewSQLStore(db.DB)
	w := &DirectoryLXMFContacts{Store: store}
	for _, bad := range []string{"", "abc", "!8c488501", "zzzz715ea099b4c544b2b39e0d756cf4"} {
		if err := w.RecordPeer(context.Background(), bad, "x"); err != nil {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if all, _ := store.ListContacts(context.Background(), directory.ContactFilter{}); len(all) != 0 {
		t.Fatalf("a bad hash made a contact")
	}
}

// A Meshtastic node announcing is the same evidence, with the same rule.
func TestDirectoryMeshContacts_UnknownNodeIsNotAContact(t *testing.T) {
	db := testDB(t)
	store := directory.NewSQLStore(db.DB)
	w := &DirectoryMeshContacts{Store: store}

	if err := w.RecordNode(context.Background(), "!8c488501", "sjmesht", "0988"); err != nil {
		t.Fatal(err)
	}
	if c, err := store.FindByAddress(context.Background(), directory.KindMeshtastic, "!8c488501"); err == nil && c != nil {
		t.Fatalf("an unknown node became contact %q", c.DisplayName)
	}
}

func TestDirectoryMeshContacts_KnownNodeUpdatesTheAddressLabel(t *testing.T) {
	db := testDB(t)
	store := directory.NewSQLStore(db.DB)
	w := &DirectoryMeshContacts{Store: store}

	jack := &directory.Contact{DisplayName: "Jack", Origin: directory.OriginLocal}
	if err := store.CreateContact(context.Background(), jack); err != nil {
		t.Fatal(err)
	}
	if err := store.AddAddress(context.Background(), &directory.Address{
		ContactID: jack.ID, Kind: directory.KindMeshtastic, Value: "!8c488501",
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.RecordNode(context.Background(), "!8c488501", "sjmesht", "0988"); err != nil {
		t.Fatal(err)
	}
	got, err := store.Resolve(context.Background(), jack.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Jack" {
		t.Fatalf("the contact was renamed to %q", got.DisplayName)
	}
	if got.Addresses[0].Label != "sjmesht" {
		t.Fatalf("label %q", got.Addresses[0].Label)
	}
}
