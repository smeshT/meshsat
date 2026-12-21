package engine

import "testing"

// An ax25 row opens no serial device: it dials a KISS TNC over TCP or rides
// the APRS gateway's link. Treated as hardware it sat unbound for ever, and
// because the delivery worker only drains an online interface, a station frame
// the rules routed to it stayed in the queue. [MESHSAT-1904]
func TestAX25NeedsNoDevice(t *testing.T) {
	if channelNeedsDeviceBind("ax25", `{"kiss_addr":"tcp://127.0.0.1:8001"}`) {
		t.Error("ax25 was treated as needing a serial device: the row can never bind, and its frames never leave the queue")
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
