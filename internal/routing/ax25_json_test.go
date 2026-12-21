package routing

import (
	"encoding/json"
	"testing"
)

// The row config arrives as JSON from the API and the interface config is
// also filled field-by-field from environment variables at startup. Without
// tags the decoder matches field names, so kiss_addr decodes to nothing and a
// valid row is rejected as having no KISS address. Caught by posting a real
// row to a running instance, not by a validation test that built the struct
// in Go.
func TestAX25ConfigDecodesFromRowJSON(t *testing.T) {
	const raw = `{"name":"ax25_0","kiss_addr":"tcp://127.0.0.1:8001","callsign":"N0CALL-1","dest_call":"APRS"}`
	var c AX25InterfaceConfig
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if c.KISSAddr != "tcp://127.0.0.1:8001" {
		t.Errorf("KISSAddr = %q: the decoder did not see the field, so every row is rejected as having no KISS address", c.KISSAddr)
	}
	if c.Callsign != "N0CALL-1" {
		t.Errorf("Callsign = %q", c.Callsign)
	}
	if c.DestCall != "APRS" {
		t.Errorf("DestCall = %q", c.DestCall)
	}
	if c.Name != "ax25_0" {
		t.Errorf("Name = %q", c.Name)
	}
}

// And a row posted the way the API posts it must validate.
func TestAX25RowFromAPIPassesValidation(t *testing.T) {
	const raw = `{"kiss_addr":"tcp://127.0.0.1:8001","callsign":"N0CALL-1","dest_call":"APRS"}`
	if _, err := ValidateDynConfig(DynTypeAX25, []byte(raw)); err != nil {
		t.Fatalf("a row shaped like the card's output was rejected: %v", err)
	}
}
