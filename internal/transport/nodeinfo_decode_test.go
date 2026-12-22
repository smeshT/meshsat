package transport

import (
	"testing"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
	"google.golang.org/protobuf/proto"
)

// A NODEINFO_APP payload is a User submessage. It used to arrive in
// RawPayload and never be read, so every node on the mesh stayed anonymous
// and nothing could write it into the address book. [MESHSAT-1908]
func TestNodeInfoPayloadIsDecoded(t *testing.T) {
	payload, err := proto.Marshal(&pb.User{
		Id:        "!7a0f27fd",
		LongName:  "Node B",
		ShortName: "B",
		HwModel:   pb.HardwareModel(43),
	})
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}

	pkt := &ProtoMeshPacket{
		From: 0x7a0f27fd,
		To:   0xffffffff,
		Decoded: &ProtoData{
			PortNum: PortNumNodeInfo,
			Payload: payload,
		},
	}
	msg := protoPacketToMeshMessage(pkt)

	if msg.User == nil {
		t.Fatal("nodeinfo payload was not decoded: User is nil")
	}
	if msg.User.LongName != "Node B" {
		t.Errorf("long name %q, want %q", msg.User.LongName, "Node B")
	}
	if msg.User.ShortName != "B" {
		t.Errorf("short name %q, want %q", msg.User.ShortName, "B")
	}
	if msg.User.ID != "!7a0f27fd" {
		t.Errorf("id %q, want %q", msg.User.ID, "!7a0f27fd")
	}
	// The raw payload still has to be carried: the routing path reads it.
	if len(msg.RawPayload) == 0 {
		t.Error("decoding dropped RawPayload")
	}
}

// Text packets must not gain a User, and a nodeinfo with no payload must not
// panic.
func TestNonNodeInfoCarriesNoUser(t *testing.T) {
	msg := protoPacketToMeshMessage(&ProtoMeshPacket{
		From:    0x7a0f27fd,
		To:      0xffffffff,
		Decoded: &ProtoData{PortNum: PortNumTextMessage, Payload: []byte("Test")},
	})
	if msg.User != nil {
		t.Error("a text packet carried a User")
	}
	if msg.DecodedText != "Test" {
		t.Errorf("text %q, want %q", msg.DecodedText, "Test")
	}

	empty := protoPacketToMeshMessage(&ProtoMeshPacket{
		From:    0x7a0f27fd,
		Decoded: &ProtoData{PortNum: PortNumNodeInfo},
	})
	if empty.User != nil {
		t.Error("an empty nodeinfo payload produced a User")
	}
}
