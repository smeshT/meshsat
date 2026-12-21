package transport

import "testing"

// A port excluded after it was already claimed must lose the claim. Recording
// the exclusion alone only guards the next scan, and the current holder keeps
// the device: it holds an open descriptor and keeps resetting it. The live
// case is the HF modem's control line, a CH340 the Meshtastic auto-detect
// claims within a scan of boot and the operator's KISS row excludes a moment
// later. [MESHSAT-1902]
func TestExcludePortReleasesAnExistingClaim(t *testing.T) {
	s := NewDeviceSupervisor()
	const port = "/dev/ttyUSB99"

	if !s.registry.ClaimPort(port, RoleMeshtastic) {
		t.Fatal("claim failed: the test would not prove anything")
	}
	if got := s.registry.GetPortRole(port); got != RoleMeshtastic {
		t.Fatalf("role before exclusion = %q, want meshtastic", got)
	}

	s.ExcludePort(port)

	if got := s.registry.GetPortRole(port); got != RoleNone {
		t.Errorf("role after exclusion = %q: the holder kept the port, so it keeps opening and resetting it", got)
	}
	if !s.IsExcluded(port) {
		t.Error("the port is not excluded after ExcludePort")
	}
	// The exclusion's own reservation must survive the claim release: a
	// scanner that never sees the registry still has to be refused.
	if owner := PortOwner(port); owner != PortOwnerExcluded {
		t.Errorf("guard owner = %q, want %q: the port is open to every scanner again", owner, PortOwnerExcluded)
	}
}

// Excluding a port nobody holds still has to exclude it.
func TestExcludePortOnAnUnclaimedPort(t *testing.T) {
	s := NewDeviceSupervisor()
	const port = "/dev/ttyUSB98"

	s.ExcludePort(port)

	if !s.IsExcluded(port) {
		t.Error("the port is not excluded")
	}
	if owner := PortOwner(port); owner != PortOwnerExcluded {
		t.Errorf("guard owner = %q, want %q", owner, PortOwnerExcluded)
	}
}
