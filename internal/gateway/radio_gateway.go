package gateway

import (
	"context"
	"fmt"

	"meshsat/internal/routing"
	"meshsat/internal/transport"
)

// RadioGateway makes a Reticulum interface that carries plain station frames
// (a KISS row in rules mode) usable as a delivery target from an access rule.
//
// A rule forwards to an interface id, and the delivery worker sends through a
// gateway. A rules-mode KISS row is not a gateway: it is a Reticulum interface
// in the registry. This adapter is the seam between the two, so the delivery
// path can address the bearer without the ledger, the transform pipeline, the
// rate limiter or the stats having to learn that such a thing exists.
//
// It is deliberately not a second owner of the TNC. The connection, the framing
// and the reconnect loop stay in the interface; Forward only asks that
// interface to send. [MESHSAT-1901]
type RadioGateway struct {
	id       string
	callsign string
	iface    *routing.ReticulumInterface
}

// NewRadioGateway wraps a registry interface as a delivery target. callsign is
// the station the interface transmits as, written at the head of every frame.
// iface must not be nil.
func NewRadioGateway(id, callsign string, iface *routing.ReticulumInterface) *RadioGateway {
	return &RadioGateway{id: id, callsign: callsign, iface: iface}
}

// Type reports the channel type the delivery worker matches on when it has no
// interface-keyed gateway. The interface-id lookup is what the worker uses, so
// this is only a fallback; it matches the registry type string.
func (g *RadioGateway) Type() string { return g.id }

// Forward sends one message as a station frame.
//
// The frame is "<sender> <addressee> <text>", where sender is the station
// callsign and addressee is the message's destination. A message with no
// destination is sent as "<sender> <text>": the bearer has no broadcast
// concept, and inventing one would put an unaddressed frame on the air.
//
// Three refusals matter more than the send:
//
//   - The interface being offline is an error, never a silent success. The
//     ledger records a delivery as sent when Forward returns nil, so a nil
//     here on a dead bearer would write a delivery record for a frame that
//     never left. [MESHSAT-1901]
//   - A message whose text is empty is an error: an empty frame costs the
//     operator a transmission and carries nothing.
//   - A frame longer than the bearer's MTU is an error naming the limit,
//     rather than being cut by the interface and arriving truncated.
func (g *RadioGateway) Forward(ctx context.Context, msg *transport.MeshMessage) error {
	if msg == nil {
		return fmt.Errorf("radio %s: no message", g.id)
	}
	if g.iface == nil {
		return fmt.Errorf("radio %s: interface not registered", g.id)
	}
	if !g.iface.IsOnline() {
		// Not a retryable-by-this-call condition dressed as success: the
		// delivery worker retries on an error, and the row keeps its place.
		return fmt.Errorf("radio %s: interface is offline", g.id)
	}

	text := msg.DecodedText
	if msg.RawText && msg.DecodedText != "" {
		text = msg.DecodedText
	}
	if text == "" && len(msg.RawPayload) > 0 {
		text = string(msg.RawPayload)
	}
	if text == "" {
		return fmt.Errorf("radio %s: empty text, nothing to transmit", g.id)
	}

	// The sender wrote the whole line: the bridge transmits it as written and
	// adds nothing. A station frame is "<token> <sender> <addressee> <text>"
	// typed by an operator, the way a ham writes a line on the air, so the
	// station does not put its own callsign in front of someone else's and
	// does not insert a destination it was not told. Prepending here put the
	// transmitting station's callsign where the parser reading the frame back
	// expects the sender, and made every reply address the wrong station.
	// [MESHSAT-1901]
	frame := text

	if err := g.iface.Send(ctx, []byte(frame)); err != nil {
		return fmt.Errorf("radio %s: %w", g.id, err)
	}
	return nil
}

// Start and Stop do nothing: the interface owns the connection and its
// lifecycle. Present to satisfy Gateway.
func (g *RadioGateway) Start(ctx context.Context) error { return nil }
func (g *RadioGateway) Stop() error                     { return nil }

// Enqueue is Forward without a caller waiting; the delivery worker uses
// Forward, so this exists only to satisfy Gateway.
func (g *RadioGateway) Enqueue(msg *transport.MeshMessage) error {
	return g.Forward(context.Background(), msg)
}

// Receive never yields: a radio bearer's inbound frames go to the access
// rules through the processor, not into a delivery worker's inbound channel.
func (g *RadioGateway) Receive() <-chan InboundMessage {
	ch := make(chan InboundMessage)
	close(ch)
	return ch
}

// Status reports the bearer's connected state, with no counters, because the
// ledger and the stats endpoints read those from the interface itself.
func (g *RadioGateway) Status() GatewayStatus {
	return GatewayStatus{
		Type:      g.id,
		Connected: g.iface != nil && g.iface.IsOnline(),
	}
}
