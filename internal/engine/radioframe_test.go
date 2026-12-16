package engine

import "testing"

// The frame is "<sender> <addressee> <text>" and nothing is removed from Text:
// an operator reading a message must see the frame it came from.
func TestParseRadioFrameSplitsFieldsAndKeepsText(t *testing.T) {
	frame := "KJ5FQT KF0YRY hello there"
	p := ParseRadioFrame([]byte(frame), "KJ5FQT")
	if p.Sender != "KJ5FQT" {
		t.Errorf("sender = %q, want KJ5FQT", p.Sender)
	}
	if p.Addressee != "KF0YRY" {
		t.Errorf("addressee = %q, want KF0YRY", p.Addressee)
	}
	if p.Text != frame {
		t.Errorf("text was altered: %q", p.Text)
	}
}

// A frame with no leading callsign is from the station itself.
func TestParseRadioFrameWithoutCallsignIsTheStation(t *testing.T) {
	p := ParseRadioFrame([]byte("net check in"), "KJ5FQT")
	if p.Sender != "KJ5FQT" {
		t.Errorf("sender = %q, want the interface callsign", p.Sender)
	}
	if p.Addressee != "" {
		t.Errorf("addressee = %q, want empty", p.Addressee)
	}
	if p.Text != "net check in" {
		t.Errorf("text was altered: %q", p.Text)
	}
}

// The first field being a callsign is decided by shape, not by guesswork: a
// bare count is a message, not a station.
func TestParseRadioFrameCallsignShape(t *testing.T) {
	cases := []struct {
		in       string
		wantFrom string
		wantAddr string
	}{
		{"W1AW KF0YRY text", "W1AW", "KF0YRY"},
		{"KJ5FQT-7 KF0YRY portable", "KJ5FQT-7", "KF0YRY"},
		{"5 4 3 2 1", "KJ5FQT", ""},           // numbers are not a station
		{"hello KF0YRY", "KJ5FQT", ""},        // first field has no digit: not a callsign
		{"KF0YRY", "KF0YRY", ""},              // a callsign alone, no addressee
		{"", "KJ5FQT", ""},                    // empty frame is the station
		{"KJ5FQT KF0YRY", "KJ5FQT", "KF0YRY"}, // callsign and addressee, no body
	}
	for _, c := range cases {
		p := ParseRadioFrame([]byte(c.in), "KJ5FQT")
		if p.Sender != c.wantFrom {
			t.Errorf("%q: sender = %q, want %q", c.in, p.Sender, c.wantFrom)
		}
		if p.Addressee != c.wantAddr {
			t.Errorf("%q: addressee = %q, want %q", c.in, p.Addressee, c.wantAddr)
		}
	}
}

// A receiving station must be able to tell what it sent from what it heard:
// a frame carrying another station's callsign is not attributed to this one.
func TestParseRadioFrameKeepsAnotherStationsCallsign(t *testing.T) {
	p := ParseRadioFrame([]byte("W1AW KJ5FQT hello"), "KJ5FQT")
	if p.Sender != "W1AW" {
		t.Errorf("sender = %q, want W1AW: an incoming frame keeps its own sender", p.Sender)
	}
}
