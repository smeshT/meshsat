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

// RecordNode refreshes the address row of a node the operator has already
// made a contact of, and does nothing for a node nobody has named.
//
// A NODEINFO_APP proves a radio exists, not whose it is. Creating a contact
// per announcing node fills the address book with devices wearing their own
// names, which is how "sjmesht" and a person called Jack end up as two
// entries the operator has to merge by hand. A known address is refreshed
// here; an unknown one is left for /api/directory/unassigned, where the
// operator decides whether it is a person, a second address of an existing
// person, or nothing. [MESHSAT-1908]
func (w *DirectoryMeshContacts) RecordNode(ctx context.Context, nodeID, longName, shortName string) error {
	if w == nil || w.Store == nil || nodeID == "" {
		return nil
	}

	existing, err := w.Store.FindByAddress(ctx, directory.KindMeshtastic, nodeID)
	if err != nil || existing == nil {
		// Heard, not named: a candidate, not a contact.
		return nil
	}
	name := strings.TrimSpace(longName)
	if name == "" {
		name = strings.TrimSpace(shortName)
	}
	if name == "" {
		return nil
	}
	for i := range existing.Addresses {
		a := &existing.Addresses[i]
		if a.Kind == directory.KindMeshtastic && a.Value == nodeID && a.Label != name {
			a.Label = name
			return w.Store.UpdateAddress(ctx, a)
		}
	}
	return nil
}
