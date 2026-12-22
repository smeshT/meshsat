package engine

import (
	"context"
	"testing"

	"meshsat/internal/directory"
)

// A peer announcing without a name is still reachable, and the row it gets is
// named the way the path table names it: the first eight characters of its
// destination hash. [MESHSAT-1908]
func TestDirectoryLXMFContacts_FallsBackToTheHashPrefix(t *testing.T) {
	store := newDirStore(t, testDB(t))
	w := &DirectoryLXMFContacts{Store: store}
	const dest = "e43f715ea099b4c544b2b39e0d756cf4"

	if err := w.RecordPeer(context.Background(), dest, ""); err != nil {
		t.Fatal(err)
	}
	c, err := store.FindByAddress(context.Background(), directory.KindReticulum, dest)
	if err != nil || c == nil {
		t.Fatalf("peer not recorded: %v", err)
	}
	if c.DisplayName != dest[:8] {
		t.Fatalf("display name %q, want %q", c.DisplayName, dest[:8])
	}
}

func TestDirectoryLXMFContacts_UsesTheAnnouncedName(t *testing.T) {
	store := newDirStore(t, testDB(t))
	w := &DirectoryLXMFContacts{Store: store}
	const dest = "86397b4f9f90ce6598082fb349ef357e"

	if err := w.RecordPeer(context.Background(), dest, "sjgraph"); err != nil {
		t.Fatal(err)
	}
	c, err := store.FindByAddress(context.Background(), directory.KindReticulum, dest)
	if err != nil || c == nil {
		t.Fatalf("peer not recorded: %v", err)
	}
	if c.DisplayName != "sjgraph" {
		t.Fatalf("display name %q", c.DisplayName)
	}

	// A second announce with a new name renames the row, never adds another.
	if err := w.RecordPeer(context.Background(), dest, "sjgraph2"); err != nil {
		t.Fatal(err)
	}
	again, err := store.FindByAddress(context.Background(), directory.KindReticulum, dest)
	if err != nil || again == nil {
		t.Fatal(err)
	}
	if again.ID != c.ID {
		t.Fatal("a rename created a second contact")
	}
	if again.DisplayName != "sjgraph2" {
		t.Fatalf("rename did not take: %q", again.DisplayName)
	}
}

// Anything that is not a 32-hex destination hash is not an LXMF peer.
func TestDirectoryLXMFContacts_IgnoresNonHashes(t *testing.T) {
	store := newDirStore(t, testDB(t))
	w := &DirectoryLXMFContacts{Store: store}
	for _, bad := range []string{"", "abc", "!8c488501", "zzzz715ea099b4c544b2b39e0d756cf4"} {
		if err := w.RecordPeer(context.Background(), bad, "x"); err != nil {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}
