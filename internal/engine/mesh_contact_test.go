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

func TestRecordNodeUpsertsDirectoryContact(t *testing.T) {
	db := meshTestDB(t)
	w := &DirectoryMeshContacts{Store: directory.NewSQLStore(db.DB)}
	ctx := context.Background()

	if err := w.RecordNode(ctx, "!750f27fd", "Node B", "B"); err != nil {
		t.Fatalf("first record: %v", err)
	}

	store := directory.NewSQLStore(db.DB)
	c, err := store.FindByAddress(ctx, directory.KindMeshtastic, "!750f27fd")
	if err != nil {
		t.Fatalf("the node is not resolvable by address: %v", err)
	}
	if c.DisplayName != "Node B" {
		t.Errorf("display name %q, want %q", c.DisplayName, "Node B")
	}
	if len(c.Addresses) != 1 {
		t.Fatalf("%d addresses, want 1", len(c.Addresses))
	}
	if c.Addresses[0].Kind != directory.KindMeshtastic || c.Addresses[0].Value != "!750f27fd" {
		t.Errorf("address %+v, want kind MESHTASTIC value !750f27fd", c.Addresses[0])
	}
	if c.Addresses[0].Label != "B" {
		t.Errorf("label %q, want the short name", c.Addresses[0].Label)
	}

	// Same node announcing again with a new name: one contact, renamed.
	if err := w.RecordNode(ctx, "!750f27fd", "Node B renamed", "BR"); err != nil {
		t.Fatalf("second record: %v", err)
	}
	c2, err := store.FindByAddress(ctx, directory.KindMeshtastic, "!750f27fd")
	if err != nil {
		t.Fatalf("resolve after rename: %v", err)
	}
	if c2.ID != c.ID {
		t.Errorf("the second announcement created contact %s, want the existing %s", c2.ID, c.ID)
	}
	if c2.DisplayName != "Node B renamed" {
		t.Errorf("rename did not take: %q", c2.DisplayName)
	}

	// Two different nodes are two contacts.
	if err := w.RecordNode(ctx, "!a35b5ecc", "Tower", "TWR"); err != nil {
		t.Fatalf("third record: %v", err)
	}
	if _, err := store.FindByAddress(ctx, directory.KindMeshtastic, "!a35b5ecc"); err != nil {
		t.Errorf("second node not recorded: %v", err)
	}
}

// A node with no name set is still addressable.
func TestRecordNodeFallsBackToID(t *testing.T) {
	db := meshTestDB(t)
	w := &DirectoryMeshContacts{Store: directory.NewSQLStore(db.DB)}
	ctx := context.Background()

	if err := w.RecordNode(ctx, "!0000beef", "", ""); err != nil {
		t.Fatalf("record: %v", err)
	}
	c, err := directory.NewSQLStore(db.DB).FindByAddress(ctx, directory.KindMeshtastic, "!0000beef")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if c.DisplayName != "!0000beef" {
		t.Errorf("display name %q, want the node id", c.DisplayName)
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
