package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"testing"

	"meshsat/internal/database"
	"meshsat/internal/reticulum"
)

// memRoutes is a routing table that records what was asked of it.
type memRoutes struct {
	declared map[[reticulum.TruncatedHashLen]byte]reticulum.DeclaredRoute
	removed  [][reticulum.TruncatedHashLen]byte
}

func newMemRoutes() *memRoutes {
	return &memRoutes{declared: map[[reticulum.TruncatedHashLen]byte]reticulum.DeclaredRoute{}}
}

func (m *memRoutes) ProcessDeclared(d reticulum.DeclaredRoute) bool {
	m.declared[d.Dest] = d
	return true
}

func (m *memRoutes) Remove(dest [reticulum.TruncatedHashLen]byte) bool {
	delete(m.declared, dest)
	m.removed = append(m.removed, dest)
	return true
}

func (m *memRoutes) Lookup(dest [reticulum.TruncatedHashLen]byte) *reticulum.RouteEntry {
	return nil
}

type memPeers struct{ rows []database.TrustedPeer }

func (m *memPeers) ListTrustedPeers() ([]database.TrustedPeer, error) { return m.rows, nil }

// peerRow builds a trusted peer with a self-signed manifest naming one bearer.
func peerRow(t *testing.T, bearerType string, cost float64, auto bool) database.TrustedPeer {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	// The routing identity is what a route is keyed on: a 32-hex dest hash.
	var dest [reticulum.TruncatedHashLen]byte
	copy(dest[:], pub[:reticulum.TruncatedHashLen])
	m := NewManifest(hex.EncodeToString(pub), hex.EncodeToString(dest[:]), "kit",
		[]Bearer{{Type: bearerType, Address: "0", Cost: cost, MTU: 200}})
	if err := m.Sign(priv); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return database.TrustedPeer{
		SignerID:        hex.EncodeToString(pub),
		RoutingIdentity: hex.EncodeToString(dest[:]),
		Alias:           "kit",
		ManifestJSON:    string(raw),
		AutoFederate:    auto,
	}
}

func TestReconcileDeclaresRoutesForFederatedPeers(t *testing.T) {
	row := peerRow(t, "mesh", 0, true)
	routes := newMemRoutes()
	b := NewBondManager(&memPeers{rows: []database.TrustedPeer{row}}, routes)

	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 1 {
		t.Fatalf("%d routes declared, want 1", len(routes.declared))
	}
	for dest, d := range routes.declared {
		if d.Iface != reticulum.IfaceMesh {
			t.Errorf("route is via %s, want mesh", d.Iface)
		}
		if d.Cost != 0 {
			t.Errorf("cost %v, want 0", d.Cost)
		}
		if d.Hops != 1 {
			t.Errorf("hops %d, want 1", d.Hops)
		}
		if dest != mustDest(t, row.RoutingIdentity) {
			t.Error("route keyed on the wrong destination")
		}
	}
}

// The operator's "off" must take the route down, not merely skip it.
func TestReconcileSkipsAPeerWithAutoFederateOff(t *testing.T) {
	row := peerRow(t, "mesh", 0, false)
	routes := newMemRoutes()
	b := NewBondManager(&memPeers{rows: []database.TrustedPeer{row}}, routes)
	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 0 {
		t.Fatalf("%d routes declared for a peer with federate off", len(routes.declared))
	}
}

// Turning the toggle off after routes exist withdraws them.
func TestReconcileWithdrawsWhenFederateIsTurnedOff(t *testing.T) {
	row := peerRow(t, "mesh", 0, true)
	peers := &memPeers{rows: []database.TrustedPeer{row}}
	routes := newMemRoutes()
	b := NewBondManager(peers, routes)

	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 1 {
		t.Fatal("no route to withdraw")
	}

	off := row
	off.AutoFederate = false
	peers.rows = []database.TrustedPeer{off}
	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 0 {
		t.Fatal("the route survived the toggle being turned off")
	}
	if len(routes.removed) != 1 {
		t.Errorf("%d withdrawals, want 1", len(routes.removed))
	}
}

// A revoked peer's row is gone, so its route goes too.
func TestReconcileWithdrawsARevokedPeer(t *testing.T) {
	row := peerRow(t, "mesh", 0, true)
	peers := &memPeers{rows: []database.TrustedPeer{row}}
	routes := newMemRoutes()
	b := NewBondManager(peers, routes)

	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	peers.rows = nil
	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 0 {
		t.Fatal("a revoked peer kept a live route")
	}
}

// A bearer type this binary cannot transmit on contributes no route.
func TestReconcileSkipsAnUnknownBearer(t *testing.T) {
	row := peerRow(t, "carrier-pigeon", 0, true)
	routes := newMemRoutes()
	b := NewBondManager(&memPeers{rows: []database.TrustedPeer{row}}, routes)
	if err := b.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(routes.declared) != 0 {
		t.Fatalf("%d routes declared for an unusable bearer", len(routes.declared))
	}
}

// Several bearers: the cheapest one this bridge can carry wins.
func TestBearerForPicksTheCheapestCarryable(t *testing.T) {
	m := &CapabilityManifest{}
	m.Bearers = []Bearer{
		{Type: "sms", Cost: 0.005},
		{Type: "mesh", Cost: 0},
	}
	got, iface, ok := bearerFor(m)
	if !ok {
		t.Fatal("no bearer chosen")
	}
	if got.Type != "mesh" || iface != reticulum.IfaceMesh {
		t.Errorf("chose %+v via %s, want mesh", got, iface)
	}
}

// Re-reconciling the same rows must not touch the table: this runs on a timer.
func TestReconcileIsIdempotent(t *testing.T) {
	row := peerRow(t, "mesh", 0, true)
	peers := &memPeers{rows: []database.TrustedPeer{row}}
	routes := newMemRoutes()
	b := NewBondManager(peers, routes)

	for i := 0; i < 3; i++ {
		if err := b.Reconcile(); err != nil {
			t.Fatal(err)
		}
	}
	if len(routes.declared) != 1 {
		t.Fatalf("%d routes after three reconciles, want 1", len(routes.declared))
	}
	if len(routes.removed) != 0 {
		t.Errorf("%d withdrawals during idempotent reconciles", len(routes.removed))
	}
}

func mustDest(t *testing.T, s string) [reticulum.TruncatedHashLen]byte {
	t.Helper()
	d, err := parseDest(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
