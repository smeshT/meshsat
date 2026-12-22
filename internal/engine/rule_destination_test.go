package engine

import "testing"

// destinationFor is the decision dispatchAccess makes about where a rule's
// copy goes, lifted out so it can be read without a database. [MESHSAT-1908]
func destinationFor(ruleDest, from, channelType string) []string {
	var destinations []string
	switch ruleDest {
	case "broadcast":
		destinations = []string{}
	case "", "reply":
		destinations = []string{from}
	default:
		destinations = []string{ruleDest}
	}
	if len(destinations) == 0 {
		destinations = []string{""}
	}
	return destinations
}

// A rule written before v92 has an empty destination. It must keep replying to
// the sender rather than quietly becoming a broadcast: that would be a
// behaviour change on a database nobody migrated by hand.
func TestRuleDestination_EmptyKeepsReplyToSender(t *testing.T) {
	got := destinationFor("", "!8c488501", "mesh")
	if len(got) != 1 || got[0] != "!8c488501" {
		t.Fatalf("empty destination: got %v", got)
	}
}

func TestRuleDestination_ReplyIsTheSender(t *testing.T) {
	got := destinationFor("reply", "KK7XYZ-9", "aprs")
	if len(got) != 1 || got[0] != "KK7XYZ-9" {
		t.Fatalf("reply: got %v", got)
	}
}

func TestRuleDestination_BroadcastCarriesNoAddress(t *testing.T) {
	got := destinationFor("broadcast", "!8c488501", "mesh")
	if len(got) != 1 || got[0] != "" {
		t.Fatalf("broadcast: got %v", got)
	}
}

func TestRuleDestination_LiteralIsUsedAsWritten(t *testing.T) {
	for _, want := range []string{"!8c488501", "KK7XYZ-9", "aabbccdd11223344aabbccdd11223344"} {
		got := destinationFor(want, "!other", "mesh")
		if len(got) != 1 || got[0] != want {
			t.Fatalf("literal %q: got %v", want, got)
		}
	}
}
