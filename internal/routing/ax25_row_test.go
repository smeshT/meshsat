package routing

import (
	"encoding/json"
	"strings"
	"testing"
)

// An ax25 row is how a radio carries APRS. It is not a kiss row: a kiss row
// puts Reticulum packets into KISS frames, and a TNC running packet radio has
// no Reticulum peer to hand them to. The two are separate types because they
// carry different things on the same socket. [MESHSAT-1903]

func TestAX25RowIsAKnownType(t *testing.T) {
	found := false
	for _, d := range DynTypes {
		if d == DynTypeAX25 {
			found = true
		}
	}
	if !found {
		t.Fatal("ax25 is not in DynTypes: the UI cannot offer it and the manager rejects the row")
	}
}

func TestAX25RowValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  AX25InterfaceConfig
		want string // substring of the error, "" for accept
	}{
		{
			name: "no kiss address",
			cfg:  AX25InterfaceConfig{Callsign: "KJ5FQT-1"},
			want: "kiss address required",
		},
		{
			name: "no callsign",
			cfg:  AX25InterfaceConfig{KISSAddr: "tcp://127.0.0.1:8001"},
			want: "callsign required",
		},
		{
			name: "callsign with punctuation",
			cfg:  AX25InterfaceConfig{KISSAddr: "tcp://127.0.0.1:8001", Callsign: "KJ5!!!"},
			want: "not letters and digits",
		},
		{
			name: "kiss address that is neither tcp nor the gateway",
			cfg:  AX25InterfaceConfig{KISSAddr: "8001", Callsign: "KJ5FQT-1"},
			want: "neither tcp://host:port",
		},
		{
			name: "tcp address is accepted",
			cfg:  AX25InterfaceConfig{KISSAddr: "tcp://127.0.0.1:8001", Callsign: "KJ5FQT-1"},
		},
		{
			name: "the gateway link is accepted and needs no host",
			cfg:  AX25InterfaceConfig{KISSAddr: KISSAddrGateway, Callsign: "KJ5FQT-1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.cfg)
			_, err := ValidateDynConfig(DynTypeAX25, raw)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("rejected a valid row: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("accepted an invalid row: expected an error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

// A row that omits the optional destination still transmits: the interface
// fills in its own default rather than sending an empty destination address.
func TestAX25RowWithoutDestinationIsAccepted(t *testing.T) {
	raw, _ := json.Marshal(AX25InterfaceConfig{
		KISSAddr: "tcp://127.0.0.1:8001",
		Callsign: "KJ5FQT-1",
	})
	if _, err := ValidateDynConfig(DynTypeAX25, raw); err != nil {
		t.Fatalf("rejected a row with no destination: %v", err)
	}
}
