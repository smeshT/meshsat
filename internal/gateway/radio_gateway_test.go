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

// A forward with a destination is "<callsign> <addressee> <text>", which is the
// frame the receiving bridge parses back into sender, addressee and text.
func TestRadioGatewayForwardWritesCallsignAddresseeText(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)

	if err := gw.Forward(context.Background(), &transport.MeshMessage{
		DecodedText: "hello",
		Destination: "kf0yry",
	}); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if got, want := rec.last(), "kj5fqt kf0yry hello"; got != want {
		t.Fatalf("frame = %q, want %q", got, want)
	}
}

// Without a destination the frame is "<callsign> <text>": the bearer has no
// broadcast concept, so no addressee is invented.
func TestRadioGatewayForwardWithoutDestination(t *testing.T) {
	rec := &recorder{}
	gw, _ := newTestRadio("kj5fqt", rec)

	if err := gw.Forward(context.Background(), &transport.MeshMessage{DecodedText: "hello"}); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if got, want := rec.last(), "kj5fqt hello"; got != want {
		t.Fatalf("frame = %q, want %q", got, want)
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
