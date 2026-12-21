package routing

import (
	"encoding/json"
	"testing"

	"meshsat/internal/database"
)

// The row must build into a live interface object, not just validate. A type
// that validates and then fails to construct is a form that saves and does
// nothing.
func TestAX25RowBuilds(t *testing.T) {
	raw, _ := json.Marshal(AX25InterfaceConfig{
		KISSAddr: "tcp://127.0.0.1:8001",
		Callsign: "KJ5FQT-1",
	})
	m := NewIfaceManager(IfaceManagerConfig{})
	iface, itype, mtu, summary, err := m.build(database.RoutingIface{
		ID: "ax25_0", Type: DynTypeAX25, Config: string(raw),
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if iface == nil {
		t.Fatal("build returned no interface")
	}
	if string(itype) != "ax25" {
		t.Errorf("interface type = %q, want ax25", string(itype))
	}
	if mtu != AX25HWMTU {
		t.Errorf("mtu = %d, want %d", mtu, AX25HWMTU)
	}
	if summary == "" {
		t.Error("no summary: the row would show nothing in the interface list")
	}
}
