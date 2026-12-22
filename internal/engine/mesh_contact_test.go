package engine

import (
	"context"
	"testing"

	"meshsat/internal/database"
	"meshsat/internal/directory"
)

// A node that announces itself twice must not become two contacts, and a
// rename must follow the node. The row has to be a directory contact, because
// that is what send-to-contact resolves. [MESHSAT-1908]
func meshTestDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.New(":memory:")
	if err != nil {
		t.Fatalf("test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// A NODEINFO_APP proves a radio exists, not whose it is. An unknown node
// must not become a contact: that is how the address book fills with devices
// wearing their own names, which the operator then has to merge by hand.
// [MESHSAT-1908]
func TestRecordNodeDoesNotCreateAContact(t *testing.T) {
	db := meshTestDB(t)
	w := &DirectoryMeshContacts{Store: directory.NewSQLStore(db.DB)}
	ctx := context.Background()

	if err := w.RecordNode(ctx, "!750f27fd", "Node B", "B"); err != nil {
		t.Fatalf("record: %v", err)
	}

	store := directory.NewSQLStore(db.DB)
	if c, err := store.FindByAddress(ctx, directory.KindMeshtastic, "!750f27fd"); err == nil && c != nil {
		t.Fatalf("an unknown node became contact %q", c.DisplayName)
	}
	if all, _ := store.ListContacts(ctx, directory.ContactFilter{}); len(all) != 0 {
		t.Fatalf("%d contacts created from an announce", len(all))
	}

	// Attached by the operator, then the node announces a new name: the
	// label on the address follows, the contact's name does not.
	jack := &directory.Contact{DisplayName: "Jack", Origin: directory.OriginLocal}
	if err := store.CreateContact(ctx, jack); err != nil {
		t.Fatal(err)
	}
	if err := store.AddAddress(ctx, &directory.Address{
		ContactID: jack.ID, Kind: directory.KindMeshtastic, Value: "!750f27fd",
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.RecordNode(ctx, "!750f27fd", "Node B renamed", "BR"); err != nil {
		t.Fatalf("second record: %v", err)
	}
	got, err := store.Resolve(ctx, jack.ID)
	if err != nil {
		t.Fatalf("resolve after announce: %v", err)
	}
	if got.DisplayName != "Jack" {
		t.Errorf("the contact was renamed to %q", got.DisplayName)
	}
	if got.Addresses[0].Label != "Node B renamed" {
		t.Errorf("label %q, want the announced long name", got.Addresses[0].Label)
	}
}

// A nameless node is not a candidate either: there is nothing to show the
// operator, and inventing the id as a person is the thing this avoids.
func TestRecordNodeWithoutANameRecordsNothing(t *testing.T) {
	db := meshTestDB(t)
	w := &DirectoryMeshContacts{Store: directory.NewSQLStore(db.DB)}
	ctx := context.Background()

	if err := w.RecordNode(ctx, "!0000beef", "", ""); err != nil {
		t.Fatalf("record: %v", err)
	}
	if c, err := directory.NewSQLStore(db.DB).FindByAddress(ctx, directory.KindMeshtastic, "!0000beef"); err == nil && c != nil {
		t.Fatalf("a nameless node became contact %q", c.DisplayName)
	}
}

// Nothing to record, nothing to do: no empty contact is created.
func TestRecordNodeIgnoresEmptyID(t *testing.T) {
	db := meshTestDB(t)
	w := &DirectoryMeshContacts{Store: directory.NewSQLStore(db.DB)}
	if err := w.RecordNode(context.Background(), "", "Name", "N"); err != nil {
		t.Fatalf("record with no id: %v", err)
	}
	contacts, err := directory.NewSQLStore(db.DB).ListContacts(context.Background(), directory.ContactFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(contacts) != 0 {
		t.Errorf("%d contacts created from an empty node id", len(contacts))
	}
}
