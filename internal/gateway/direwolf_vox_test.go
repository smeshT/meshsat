package gateway

import (
	"strings"
	"testing"
)

// A cable that keys itself carries a level knob and triggers PTT on VOX, so
// the radio is keyed by audio and there is nothing for Direwolf to assert.
// Emitting PTT CM108 on such a kit makes Direwolf look for a CM108 HID chip
// that is not on the bus. [MESHSAT-1905]
func TestRenderDirewolfConfWithoutPTT(t *testing.T) {
	for _, line := range []string{"NONE", "VOX", "none"} {
		t.Run(line, func(t *testing.T) {
			conf := renderDirewolfConf(APRSConfig{
				Callsign: "KJ5FQT", SSID: 8, AudioCard: "3", PTTLine: line,
			})
			if strings.Contains(conf, "PTT") {
				t.Errorf("ptt_line %q emitted a PTT directive; a VOX cable must get none:\n%s", line, conf)
			}
			if !strings.Contains(conf, "ADEVICE  plughw:3,0") {
				t.Errorf("the audio card did not reach ADEVICE:\n%s", conf)
			}
		})
	}
}

// Every other cable keeps the behaviour it had.
func TestRenderDirewolfConfPTTUnchanged(t *testing.T) {
	cm108 := renderDirewolfConf(APRSConfig{Callsign: "KJ5FQT", SSID: 8, AudioCard: "0"})
	if !strings.Contains(cm108, "PTT CM108") {
		t.Errorf("the default no longer emits PTT CM108:\n%s", cm108)
	}
	rts := renderDirewolfConf(APRSConfig{Callsign: "KJ5FQT", SSID: 8, AudioCard: "0", PTTLine: "RTS", PTTDevice: "/dev/ttyUSB1"})
	if !strings.Contains(rts, "PTT /dev/ttyUSB1 RTS") {
		t.Errorf("the serial path changed:\n%s", rts)
	}
}
