package engine

import (
	"context"
	"strings"

	"meshsat/internal/directory"
)

// MeshContactWriter records a Meshtastic node in the operator's address book
// from the identity it broadcasts on the mesh.
//
// The node publishes a NODEINFO_APP carrying its long name, short name,
// hardware model and role. Reading that payload was the first half; this is
// the second, and it has to land in the directory and not the legacy address
// book. send-to-contact resolves directory_contacts/directory_addresses, so a
// row in contacts/contact_addresses is a name the operator can see and cannot
// send to. The v44 migration backfills legacy rows one way, once: anything
// written to the legacy pair afterwards never reaches the directory.
// [MESHSAT-1908]
type MeshContactWriter interface {
	// RecordNode creates or renames the directory contact for a node.
	RecordNode(ctx context.Context, nodeID, longName, shortName string) error
}

// DirectoryMeshContacts is the MeshContactWriter over the directory store.
type DirectoryMeshContacts struct {
	Store directory.Store
}

// RecordNode keys the node on (MESHTASTIC, !nodeid). A node that keeps
// announcing refreshes one row instead of accumulating duplicates, and a
// rename follows the node without disturbing the operator's own changes to
// the primary address.
func (w *DirectoryMeshContacts) RecordNode(ctx context.Context, nodeID, longName, shortName string) error {
	if w == nil || w.Store == nil || nodeID == "" {
		return nil
	}

	// A node that has not set a name is still reachable: fall back to the id
	// rather than store an empty display name the address book cannot show.
	name := strings.TrimSpace(longName)
	if name == "" {
		name = strings.TrimSpace(shortName)
	}
	if name == "" {
		name = nodeID
	}

	existing, err := w.Store.FindByAddress(ctx, directory.KindMeshtastic, nodeID)
	if err == nil && existing != nil {
		// Rename only. The address row belongs to the operator once it
		// exists: its label, rank and verified flag are theirs to set.
		if existing.DisplayName != name {
			existing.DisplayName = name
			return w.Store.UpdateContact(ctx, existing)
		}
		return nil
	}

	c := &directory.Contact{
		DisplayName: name,
		Notes:       "",
		Origin:      directory.OriginLocal,
	}
	if cerr := w.Store.CreateContact(ctx, c); cerr != nil {
		return cerr
	}
	return w.Store.AddAddress(ctx, &directory.Address{
		ContactID:   c.ID,
		Kind:        directory.KindMeshtastic,
		Value:       nodeID,
		Label:       shortName,
		PrimaryRank: 0, // 0 is the highest rank: the only address this has
	})
}
