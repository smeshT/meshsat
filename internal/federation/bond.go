// Package federation — the bond manager (MESHSAT-639).
//
// A manifest is a promise: "I am this kit, and here is where you can reach
// me." The bond manager is what turns those promises into routes. It walks
// the persisted peers and reconciles the routing table against them, so the
// work is driven by state in the database rather than by the wire. That makes
// it idempotent and restart-safe for free: a fresh process derives the same
// routes from the same rows, and a peer that stopped declaring a bearer loses
// it on the next reconcile because it is no longer in the manifest.
//
// What this deliberately does not do:
//
//   - It does not pick bearers by price. resolveStrategy and the precedence
//     policies already answer "which bearer, may it spend", against
//     MaxCostCents and directory.ScopePrecedence. A second spend rule here
//     would be a third place to keep in sync with those.
//   - It does not touch access rules. A rule decides whether to forward; a
//     route decides how to reach. They are different layers, and a derived
//     route that looked like a rule would get hand-edited and stop being
//     derived.
//   - It does not verify manifests. Verification happened on receipt, before
//     the row was written.
package federation

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"meshsat/internal/database"
	"meshsat/internal/reticulum"
)

// PeerStore is the slice of the database the bond manager reads.
type PeerStore interface {
	ListTrustedPeers() ([]database.TrustedPeer, error)
}

// RouteTable is the routing table it writes.
type RouteTable interface {
	ProcessDeclared(d reticulum.DeclaredRoute) bool
	Remove(dest [reticulum.TruncatedHashLen]byte) bool
	Lookup(dest [reticulum.TruncatedHashLen]byte) *reticulum.RouteEntry
}

// BondManager reconciles declared routes against trusted peers.
type BondManager struct {
	peers  PeerStore
	routes RouteTable
	// now is injectable so expiry tests need not sleep.
	now func() time.Time
	// routeTTL bounds how long a derived route lives. A manifest is at most
	// DefaultMaxAge old when accepted, so a route from one should not
	// outlive its evidence by much.
	routeTTL time.Duration
	// placed remembers which destinations this manager declared, so a route
	// that a peer stops declaring can be withdrawn without touching routes
	// learned from announces.
	placed map[[reticulum.TruncatedHashLen]byte]string // dest -> signer
}

// NewBondManager returns a manager over the given peer store and route table.
func NewBondManager(peers PeerStore, routes RouteTable) *BondManager {
	return &BondManager{
		peers:    peers,
		routes:   routes,
		now:      time.Now,
		routeTTL: DefaultMaxAge,
		placed:   make(map[[reticulum.TruncatedHashLen]byte]string),
	}
}

// Reconcile derives routes from every trusted peer with auto_federate on, and
// withdraws the routes of peers that have been removed or switched off.
//
// Safe to call as often as you like: the same rows produce the same routes,
// and a route already in place is refreshed rather than replaced.
func (b *BondManager) Reconcile() error {
	peers, err := b.peers.ListTrustedPeers()
	if err != nil {
		return fmt.Errorf("bond: trusted peers unreadable: %w", err)
	}

	want := make(map[[reticulum.TruncatedHashLen]byte]string, len(peers))
	for _, p := range peers {
		// An operator's "off" is off: the routes come down, not merely
		// get skipped at dispatch, or the toggle would be advisory.
		if !p.AutoFederate {
			continue
		}
		dest, err := parseDest(p.RoutingIdentity)
		if err != nil {
			log.Warn().Str("signer", short(p.SignerID)).Err(err).
				Msg("bond: peer has no usable routing identity, skipped")
			continue
		}
		m, err := parseManifest(p.ManifestJSON)
		if err != nil {
			log.Warn().Str("signer", short(p.SignerID)).Err(err).
				Msg("bond: peer's manifest unreadable, skipped")
			continue
		}
		bearer, iface, ok := bearerFor(m)
		if !ok {
			log.Debug().Str("signer", short(p.SignerID)).
				Msg("bond: peer declares no bearer this bridge can carry")
			continue
		}
		want[dest] = p.SignerID
		b.routes.ProcessDeclared(reticulum.DeclaredRoute{
			Dest:       dest,
			Iface:      iface,
			Cost:       bearer.Cost,
			Hops:       1,
			SigningPub: signerKey(p.SignerID),
			TTL:        b.routeTTL,
		})
	}

	// Withdraw what we placed and no longer want. Keying the withdrawal on
	// our own record rather than on the table means an announced route to
	// the same destination is left alone.
	for dest, signer := range b.placed {
		if _, still := want[dest]; still {
			continue
		}
		b.routes.Remove(dest)
		log.Info().Str("signer", short(signer)).
			Str("dest", hex.EncodeToString(dest[:])).
			Msg("bond: route withdrawn")
	}
	b.placed = want
	return nil
}

// Withdraw tears down every derived route. Called on shutdown and when
// federation is turned off wholesale.
func (b *BondManager) Withdraw() {
	for dest, signer := range b.placed {
		b.routes.Remove(dest)
		log.Info().Str("signer", short(signer)).
			Str("dest", hex.EncodeToString(dest[:])).
			Msg("bond: route withdrawn")
	}
	b.placed = make(map[[reticulum.TruncatedHashLen]byte]string)
}

// bearerFor picks the bearer to route over.
//
// A manifest may declare several. The choice is the cheapest one this bridge
// can actually carry — not the cheapest one declared — because a bearer the
// local radios cannot reach is not a route, it is a wish. Ties go to the
// earlier declaration, which is manifest order and therefore stable.
func bearerFor(m *CapabilityManifest) (Bearer, reticulum.InterfaceType, bool) {
	var best Bearer
	var bestIface reticulum.InterfaceType
	found := false
	for _, b := range m.Bearers {
		iface, ok := interfaceTypeFor(b.Type)
		if !ok {
			continue
		}
		if !found || b.Cost < best.Cost {
			best, bestIface, found = b, iface, true
		}
	}
	return best, bestIface, found
}

// interfaceTypeFor maps a manifest bearer type to a local interface type.
// Unknown types are not routes: a bearer this binary has never heard of is
// one it cannot transmit on.
func interfaceTypeFor(bearerType string) (reticulum.InterfaceType, bool) {
	switch bearerType {
	case "mesh", "meshtastic":
		return reticulum.IfaceMesh, true
	case "aprs":
		return reticulum.IfaceAPRS, true
	case "ax25":
		return reticulum.IfaceAX25, true
	case "kiss":
		return reticulum.IfaceKISS, true
	case "wifi_ibss", "tcp":
		return reticulum.IfaceTCP, true
	case "sms":
		return reticulum.IfaceCellular, true
	case "iridium_sbd", "iridium_imt":
		return reticulum.IfaceIridium, true
	case "zigbee":
		return reticulum.IfaceZigBee, true
	case "ble":
		return reticulum.IfaceBLE, true
	}
	return "", false
}

// parseDest reads a Reticulum destination hash from hex.
func parseDest(hexHash string) ([reticulum.TruncatedHashLen]byte, error) {
	var out [reticulum.TruncatedHashLen]byte
	raw, err := hex.DecodeString(hexHash)
	if err != nil {
		return out, fmt.Errorf("routing identity is not hex")
	}
	if len(raw) != reticulum.TruncatedHashLen {
		return out, fmt.Errorf("routing identity is %d bytes, want %d", len(raw), reticulum.TruncatedHashLen)
	}
	copy(out[:], raw)
	return out, nil
}

func short(s string) string {
	if len(s) <= 12 {
		return s
	}
	return s[:12]
}

// parseManifest decodes a stored manifest. Rows written before the manifest
// column existed hold "", which is not an error: the peer is known but its
// bearers are not, so it simply contributes no routes.
func parseManifest(raw string) (*CapabilityManifest, error) {
	if raw == "" {
		return nil, fmt.Errorf("no manifest stored")
	}
	var m CapabilityManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("manifest is not JSON: %w", err)
	}
	return &m, nil
}

// signerKey decodes the peer's ed25519 key so a declared route carries the
// same attribution an announced one does.
func signerKey(signerID string) []byte {
	raw, err := hex.DecodeString(signerID)
	if err != nil {
		return nil
	}
	return raw
}
