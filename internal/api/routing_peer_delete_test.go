package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"meshsat/internal/routing"
)

// A peer address is host:port. A colon in a path segment has to be
// percent-encoded to survive the request line, so the UI's delete goes out as
// /api/routing/peers/host%3A4242. chi.URLParam hands that back still encoded;
// matched against the live outbound map and the persisted list it matched
// nothing, so RemovePeer missed, every entry survived the filter, and the
// handler still answered 204. The peer stayed connected and returned on the
// next start. [MESHSAT-1907]
func TestDeletePeerByEncodedAddress(t *testing.T) {
	s := newTestServerWithDB(t)
	base, stopBridge := context.WithCancel(context.Background())
	defer stopBridge()
	s.SetBaseContext(base)

	tcp := routing.NewTCPInterface(routing.TCPInterfaceConfig{Name: "tcp_0", ReconnectInterval: 50 * time.Millisecond}, nil)
	if err := tcp.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer tcp.Stop()
	s.SetTCPInterface(tcp)

	peer := startPeerListener(t)
	addr := peer.ln.Addr().String()

	hs := httptest.NewServer(s.Router())
	defer hs.Close()

	resp, err := http.Post(hs.URL+"/api/routing/peers", "application/json", strings.NewReader(`{"address":"`+addr+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/routing/peers: %d", resp.StatusCode)
	}
	if got := s.loadPeers(); len(got) != 1 {
		t.Fatalf("persisted %d peers after add, want 1", len(got))
	}

	// Exactly what the settings page sends: encodeURIComponent(addr).
	req, err := http.NewRequest(http.MethodDelete, hs.URL+"/api/routing/peers/"+url.PathEscape(addr), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status %d, want 204", resp.StatusCode)
	}

	if got := s.loadPeers(); len(got) != 0 {
		t.Errorf("persisted list still holds %v: the peer returns on the next start", got)
	}
	for _, p := range tcp.ListPeers() {
		if p.Address == addr {
			t.Errorf("peer %s is still listed after delete", addr)
		}
	}
	// The loop must actually stop: no new connections once it is cancelled.
	before := peer.count()
	time.Sleep(300 * time.Millisecond)
	if after := peer.count(); after > before+1 {
		t.Errorf("%d new connections after delete (%d -> %d): the outbound loop survived", after-before, before, after)
	}
}
