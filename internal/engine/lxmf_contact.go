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

// RecordPeer keys the peer on (RETICULUM, <32-hex hash>). A peer that keeps
// announcing refreshes one row instead of accumulating duplicates, and a
// rename follows the peer without disturbing the operator's own changes to
// the address row.
func (w *DirectoryLXMFContacts) RecordPeer(ctx context.Context, destHash, displayName string) error {
	if w == nil || w.Store == nil {
		return nil
	}
	dest := strings.ToLower(strings.TrimSpace(destHash))
	if len(dest) != 32 {
		return nil // not an LXMF destination hash: nothing to key on
	}

	// A peer that announces without a name is still reachable. The hash's
	// first eight characters name it the way the path table does, which is
	// what an operator watching announces would recognise.
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = dest[:8]
	}

	existing, err := w.Store.FindByAddress(ctx, directory.KindReticulum, dest)
	if err == nil && existing != nil {
		if existing.DisplayName != name {
			existing.DisplayName = name
			return w.Store.UpdateContact(ctx, existing)
		}
		return nil
	}

	c := &directory.Contact{
		DisplayName: name,
		Origin:      directory.OriginLocal,
	}
	if cerr := w.Store.CreateContact(ctx, c); cerr != nil {
		return cerr
	}
	return w.Store.AddAddress(ctx, &directory.Address{
		ContactID:   c.ID,
		Kind:        directory.KindReticulum,
		Value:       dest,
		Label:       "",
		PrimaryRank: 0, // 0 is the highest rank: the only address this has
	})
}
