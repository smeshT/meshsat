package routing

import (
	"encoding/json"
	"testing"
)

// A row that reaches its radio over a socket still needs to keep the radio's
// own serial device away from every other subsystem's scan. The field carries
// the device and nothing else: the row opens Port, and ReservePort is only
// named. [MESHSAT-1902]
func TestReservePortAcceptedOnASocketRow(t *testing.T) {
	raw, err := json.Marshal(KISSInterfaceConfig{
		Port:        "tcp://127.0.0.1:8001",
		Mode:        KISSModeRules,
		Callsign:    "NOCALL",
		ReservePort: "/dev/ttyUSB1",
	})
	if err != nil {
		t.Fatal(err)
	}
	norm, err := ValidateDynConfig(DynTypeKISS, raw)
	if err != nil {
		t.Fatalf("reserve_port rejected: %v", err)
	}
	var got KISSInterfaceConfig
	if err := json.Unmarshal(norm, &got); err != nil {
		t.Fatal(err)
	}
	if got.ReservePort != "/dev/ttyUSB1" {
		t.Errorf("reserve_port = %q, want /dev/ttyUSB1", got.ReservePort)
	}
	if got.Port != "tcp://127.0.0.1:8001" {
		t.Errorf("port = %q, want the socket unchanged", got.Port)
	}
}

// A network address in reserve_port would be recorded in the port guard under
// a name no scan ever produces: it reads as protection and is none.
func TestReservePortRejectsANetworkAddress(t *testing.T) {
	raw, _ := json.Marshal(KISSInterfaceConfig{Port: "tcp://127.0.0.1:8001", ReservePort: "tcp://127.0.0.1:8001"})
	if _, err := ValidateDynConfig(DynTypeKISS, raw); err == nil {
		t.Fatal("a tcp:// reserve_port was accepted")
	}
}

// And a name that is not a device path is refused for the same reason.
func TestReservePortRejectsANonDevicePath(t *testing.T) {
	raw, _ := json.Marshal(KISSInterfaceConfig{Port: "tcp://127.0.0.1:8001", ReservePort: "ttyUSB1"})
	if _, err := ValidateDynConfig(DynTypeKISS, raw); err == nil {
		t.Fatal("a relative reserve_port was accepted")
	}
}
