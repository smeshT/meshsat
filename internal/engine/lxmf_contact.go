package engine

import (
	"context"
	"strings"

	"meshsat/internal/directory"
)

// LXMFContactWriter records a Reticulum peer in the operator's address book
// from the identity it announces.
//
// A Meshtastic node becomes a contact from its NODEINFO_APP; a Reticulum peer
// becomes one the same way, from the app data on its lxmf.delivery announce,
// which carries the display name the peer chose. Without this a peer that
// announces is a routing path and nothing more: the bridge can reach it, the
// operator cannot name it, and send-to-contact has no row to resolve. The send
// side already accepts a Reticulum address (contactDestination and
// prepareContactAddress both handle it), so this is the only missing half.
// [MESHSAT-1908]
type LXMFContactWriter interface {
	// RecordPeer creates or renames the directory contact for an LXMF peer.
	// destHash is the 32-character hex lxmf.delivery destination hash.
	RecordPeer(ctx context.Context, destHash, displayName string) error
}

// DirectoryLXMFContacts is the LXMFContactWriter over the directory store.
type DirectoryLXMFContacts struct {
	Store directory.Store
}

// RecordPeer refreshes the address row of a peer the operator has already
// made a contact of, and does nothing for a peer nobody has named.
//
// An announce proves a machine exists. It does not say who owns it: the
// display name is the peer's own label, and two peers that are one person
// (an LXMF client and a mesh node on the same desk) would become two people
// in the address book, each with the name of a device. So an announce is
// evidence, not identity: a known address is refreshed, an unknown one is
// left for /api/directory/unassigned to list, where the operator attaches it
// to a contact or ignores it. [MESHSAT-1908]
func (w *DirectoryLXMFContacts) RecordPeer(ctx context.Context, destHash, displayName string) error {
	if w == nil || w.Store == nil {
		return nil
	}
	dest := strings.ToLower(strings.TrimSpace(destHash))
	if len(dest) != 32 {
		return nil // not an LXMF destination hash: nothing to key on
	}

	existing, err := w.Store.FindByAddress(ctx, directory.KindReticulum, dest)
	if err != nil || existing == nil {
		// Heard, not named: a candidate, not a contact.
		return nil
	}
	// The contact exists and its name is the operator's. Record what the
	// peer calls itself on its own address row, where it belongs.
	name := strings.TrimSpace(displayName)
	if name == "" {
		return nil
	}
	for i := range existing.Addresses {
		a := &existing.Addresses[i]
		if a.Kind == directory.KindReticulum && a.Value == dest && a.Label != name {
			a.Label = name
			return w.Store.UpdateAddress(ctx, a)
		}
	}
	return nil
}
