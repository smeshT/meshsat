package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"

	"meshsat/internal/routing"
	"meshsat/internal/transport"
)

// recorder captures what the adapter asked the interface to send.
type recorder struct {
	mu     sync.Mutex
	frames []string
	sent   int
}

func (r *recorder) send(ctx context.Context, packet []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent++
	r.frames = append(r.frames, string(packet))
	return nil
}

func (r *recorder) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.frames) == 0 {
		return ""
	}
	return r.frames[len(r.frames)-1]
}

func newTestRadio(callsign string, rec *recorder) (*RadioGateway, *routing.ReticulumInterface) {
	ri := routing.NewReticulumInterface("kiss_0", "kiss", 256, rec.send)
	return NewRadioGateway("kiss_0", callsign, ri), ri
}

// The sender writes the whole line and the station transmits it as written.
// A line the operator typed is "<token> <sender> <addressee> <text>": the
// station neither puts its own callsign in front of it nor inserts a
// destination. Doing either shifted every field, so the station reading the
// frame back took the transmitting station's callsign as the sender and the
// bridge token as the addressee. [MESHSAT-1901]
func TestRadioGatewaySendsTheLineAsWritten(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("nocall", rec)

	line := "[[Otero_HF]] kj5fqt kf0yry hello"
	if err := gw.Forward(context.Background(), &transport.MeshMessage{DecodedText: line}); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if got := rec.last(); got != line {
		t.Fatalf("frame = %q, want it byte for byte as written %q", got, line)
	}
}

// A destination on the message does not put anything in front of the line
// either: the addressee is a field the sender typed, not something the
// station inserts.
func TestRadioGatewayIgnoresDestinationOnTheLine(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("nocall", rec)

	line := "[[Otero_HF]] kj5fqt kf0yry hello"
	if err := gw.Forward(context.Background(), &transport.MeshMessage{
		DecodedText: line,
		Destination: "kf0yry",
	}); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if got := rec.last(); got != line {
		t.Fatalf("frame = %q, want %q", got, line)
	}
}

// An offline interface is an error, never a silent success: the ledger records
// a delivery as sent when Forward returns nil.
func TestRadioGatewayOfflineIsAnError(t *testing.T) {
	rec := &recorder{}
	gw, ri := newTestRadio("kj5fqt", rec)
	ri.SetOnline(false)

	err := gw.Forward(context.Background(), &transport.MeshMessage{DecodedText: "hello"})
	if err == nil {
		t.Fatal("Forward on an offline interface returned nil, want an error")
	}
	if !strings.Contains(err.Error(), "offline") {
		t.Fatalf("error = %v, want it to name the offline interface", err)
	}
	if rec.sent != 0 {
		t.Fatalf("interface sent %d frames while offline, want 0", rec.sent)
	}
}

// Empty text is refused rather than keying the transmitter for nothing.
func TestRadioGatewayEmptyTextIsAnError(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)

	if err := gw.Forward(context.Background(), &transport.MeshMessage{}); err == nil {
		t.Fatal("Forward of an empty message returned nil, want an error")
	}
	if rec.sent != 0 {
		t.Fatalf("interface sent %d frames for an empty message, want 0", rec.sent)
	}
}

// A frame over the bearer's MTU is refused with the limit, not cut silently.
func TestRadioGatewayOversizeIsAnError(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)

	err := gw.Forward(context.Background(), &transport.MeshMessage{
		DecodedText: strings.Repeat("x", 400),
	})
	if err == nil {
		t.Fatal("Forward of an oversize frame returned nil, want an error")
	}
	if !strings.Contains(err.Error(), "256") {
		t.Fatalf("error = %v, want it to name the MTU", err)
	}
}

// No message is an error, not a panic.
func TestRadioGatewayNilMessage(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)

	if err := gw.Forward(context.Background(), nil); err == nil {
		t.Fatal("Forward(nil) returned nil, want an error")
	}
}

// Status reports the bearer's connected state so the UI shows it honestly.
func TestRadioGatewayStatusFollowsInterface(t *testing.T) {
	rec := &recorder{}
	gw, ri := newTestRadio("kj5fqt", rec)

	if !gw.Status().Connected {
		t.Fatal("Status().Connected = false on an online interface")
	}
	ri.SetOnline(false)
	if gw.Status().Connected {
		t.Fatal("Status().Connected = true on an offline interface")
	}
}

// The adapter is a Gateway, so the delivery worker accepts it.
func TestRadioGatewayImplementsGateway(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)
	var _ Gateway = gw
	if gw.Receive() == nil {
		t.Fatal("Receive returned nil channel")
	}
}
