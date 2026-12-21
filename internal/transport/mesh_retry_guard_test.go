package transport

import (
	"context"
	"strings"
	"testing"
)

// The scan is not the only way a port reaches the Meshtastic transport: an
// explicit port, one the supervisor assigned once, or a config saved when the
// device was a radio all reopen a literal path, and a retry loop reopens it for
// the life of the process. A port excluded after it was claimed keeps being
// opened and reset unless the connect path asks the guard too. [MESHSAT-1902]
func TestMeshtasticRefusesAPortThatBelongsToAnotherDevice(t *testing.T) {
	const port = "/dev/ttyUSB97"
	ReservePort(port, PortOwnerExcluded)
	defer UnreservePort(port)

	tr := NewDirectMeshTransport(port)
	err := tr.connectLocked(context.Background())
	if err == nil {
		t.Fatal("connected to a port that belongs to another device: it will be reset under its owner")
	}
	if !strings.Contains(err.Error(), PortOwnerExcluded) {
		t.Errorf("error %q does not name the owner: an operator cannot tell why mesh_0 is idle", err)
	}
	if strings.Contains(err.Error(), "no Meshtastic device found") {
		t.Error("reported a scan miss for a reserved port: the reason has to be that the port belongs to someone")
	}
}
