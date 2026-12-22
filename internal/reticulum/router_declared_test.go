package reticulum

import (
	"testing"
	"time"
)

func hashOf(b byte) [TruncatedHashLen]byte {
	var h [TruncatedHashLen]byte
	h[0] = b
	return h
}

func TestProcessDeclaredAddsARoute(t *testing.T) {
	rt := NewRouter(0)
	dest := hashOf(1)
	if !rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0}) {
		t.Fatal("a declared route was not added")
	}
	e := rt.Lookup(dest)
	if e == nil {
		t.Fatal("the declared route is not resolvable")
	}
	if e.Interface != IfaceMesh || e.Cost != 0 {
		t.Errorf("route is %+v, want mesh at cost 0", e)
	}
	// Never zero: a zero-hop route reads as "this is me".
	if e.Hops != 1 {
		t.Errorf("hops %d, want 1 for an undeclared distance", e.Hops)
	}
}

// A declared route must compete on cost with an announced one, not win by
// being written second.
func TestProcessDeclaredKeepsACheaperRoute(t *testing.T) {
	rt := NewRouter(0)
	dest := hashOf(2)
	rt.routes[dest] = &RouteEntry{
		DestHash: dest, Interface: IfaceMesh, Cost: 0, Hops: 1,
		LastSeen: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
	if rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceIridium, Cost: 0.05}) {
		t.Fatal("a dearer declared route displaced a cheaper one")
	}
	if got := rt.Lookup(dest).Interface; got != IfaceMesh {
		t.Errorf("route is via %s, want mesh kept", got)
	}
}

func TestProcessDeclaredDisplacesADearerRoute(t *testing.T) {
	rt := NewRouter(0)
	dest := hashOf(3)
	rt.routes[dest] = &RouteEntry{
		DestHash: dest, Interface: IfaceIridium, Cost: 0.05, Hops: 1,
		LastSeen: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
	if !rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0}) {
		t.Fatal("a free declared route did not displace a paid one")
	}
	if got := rt.Lookup(dest).Interface; got != IfaceMesh {
		t.Errorf("route is via %s, want mesh", got)
	}
}

// Equal cost, more hops: keep the shorter announced route.
func TestProcessDeclaredKeepsFewerHops(t *testing.T) {
	rt := NewRouter(0)
	dest := hashOf(4)
	rt.routes[dest] = &RouteEntry{
		DestHash: dest, Interface: IfaceMesh, Cost: 0, Hops: 1,
		LastSeen: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
	if rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0, Hops: 3}) {
		t.Fatal("a longer declared route displaced a shorter one")
	}
}

// The declared route expires with its manifest, not on the router's longer
// default, so a silent peer stops looking reachable.
func TestProcessDeclaredHonoursItsOwnTTL(t *testing.T) {
	rt := NewRouter(time.Hour)
	dest := hashOf(5)
	rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0, TTL: time.Millisecond})
	time.Sleep(5 * time.Millisecond)
	if e := rt.Lookup(dest); e != nil {
		t.Fatalf("a route declared with a 1ms TTL is still live after 5ms: %+v", e)
	}
}

// Re-declaring the same route refreshes it rather than replacing the entry, so
// a peer that re-announces does not churn the table.
func TestProcessDeclaredRefreshesInPlace(t *testing.T) {
	rt := NewRouter(0)
	dest := hashOf(6)
	rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0})
	first := rt.Lookup(dest)
	time.Sleep(2 * time.Millisecond)
	rt.ProcessDeclared(DeclaredRoute{Dest: dest, Iface: IfaceMesh, Cost: 0})
	if second := rt.Lookup(dest); second != first {
		t.Error("a repeat declaration replaced the entry instead of refreshing it")
	}
}
