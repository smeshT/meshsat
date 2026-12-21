package engine

import "testing"

// An ax25 row opens no serial device: it dials a KISS TNC over TCP or rides
// the APRS gateway's link. Treated as hardware it sat unbound for ever, and
// because the delivery worker only drains an online interface, a station frame
// the rules routed to it stayed in the queue. [MESHSAT-1904]
// An ax25 row binds no device, but that is no longer how it is kept online.
// It used to be listed as deviceless so the manager would call it online from
// the moment it was enabled; now the transport reports its own state through
// SetOnline/SetOffline as its link attaches and drops. Listing it here again
// would put back the bug that motivated this: a row reading online while its
// TNC was gone, with the delivery worker draining a queue into a closed
// socket. [MESHSAT-1906]
func TestAX25IsNotDeclaredDeviceless(t *testing.T) {
	if !channelNeedsDeviceBind("ax25", `{"kiss_addr":"tcp://127.0.0.1:8001"}`) {
		t.Error("ax25 is back in the deviceless list: its state must come from the transport, not the channel type")
	}
}

// A kiss row is both kinds and the answer comes from its own port.
func TestKISSDeviceNeedFollowsItsPort(t *testing.T) {
	cases := []struct {
		name   string
		config string
		want   bool // needs a device
	}{
		{"tcp TNC", `{"port":"tcp://127.0.0.1:8001"}`, false},
		{"tcp uppercase", `{"port":"TCP://127.0.0.1:8001"}`, false},
		{"serial TNC", `{"port":"/dev/ttyUSB0"}`, true},
		{"by-id serial TNC", `{"port":"/dev/serial/by-id/usb-1a86_USB_Serial-if00-port0"}`, true},
		// Unreadable or absent config keeps the old behaviour: a real TNC
		// must never be made unbindable by a parse failure.
		{"empty config", ``, true},
		{"unparseable config", `{not json`, true},
		{"no port field", `{"baud":115200}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := channelNeedsDeviceBind("kiss", tc.config); got != tc.want {
				t.Errorf("channelNeedsDeviceBind(kiss, %s) = %v, want %v", tc.config, got, tc.want)
			}
		})
	}
}

// The types that already worked must be unchanged.
func TestExistingDeviceNeedsUnchanged(t *testing.T) {
	for _, typ := range []string{"mqtt", "webhook", "lxmf", "cell"} {
		if channelNeedsDeviceBind(typ, "") {
			t.Errorf("%s needs no device but was reported as needing one", typ)
		}
	}
	for _, typ := range []string{"mesh", "iridium", "cellular", "zigbee"} {
		if !channelNeedsDeviceBind(typ, "") {
			t.Errorf("%s needs hardware but was reported as needing none", typ)
		}
	}
}
