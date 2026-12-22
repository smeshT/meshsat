package rules

import (
	"testing"

	"meshsat/internal/database"
)

// A rule that names a contact matches the sender when the message came from any
// of that contact's addresses. [MESHSAT-1908]
func TestMatchSourceContact_AnyAddressOfTheContact(t *testing.T) {
	e := NewAccessEvaluator(nil)
	e.SetContactAddresses(func(id string) ([]string, bool) {
		if id != "c1" {
			return nil, false
		}
		return []string{"!8c488501", "KK7XYZ-9", "aabbccdd11223344aabbccdd11223344"}, true
	})

	for _, from := range []string{"!8c488501", "8c488501", "kk7xyz-9", "KK7XYZ-9"} {
		rule := database.AccessRule{SourceContactID: "c1"}
		if !e.matchSourceContact(rule, RouteMessage{From: from}) {
			t.Fatalf("sender %q should match the contact", from)
		}
	}
}

func TestMatchSourceContact_OtherSenderDoesNotMatch(t *testing.T) {
	e := NewAccessEvaluator(nil)
	e.SetContactAddresses(func(string) ([]string, bool) { return []string{"!8c488501"}, true })
	rule := database.AccessRule{SourceContactID: "c1"}
	if e.matchSourceContact(rule, RouteMessage{From: "!750f27fd"}) {
		t.Fatal("a different sender must not match")
	}
}

// A rule with no contact is every rule written before v92: it matches whoever
// sent the message, as it always did.
func TestMatchSourceContact_NoContactMatchesAnyone(t *testing.T) {
	e := NewAccessEvaluator(nil)
	if !e.matchSourceContact(database.AccessRule{}, RouteMessage{From: "!anything"}) {
		t.Fatal("a rule without a contact must match any sender")
	}
	if !e.matchSourceContact(database.AccessRule{}, RouteMessage{}) {
		t.Fatal("a rule without a contact must match even an empty sender")
	}
}

// A rule that names a contact matches nothing until the resolver is installed,
// and nothing for a contact that does not resolve. Matching everything instead
// would forward for a party that was never identified.
func TestMatchSourceContact_UnresolvableContactMatchesNothing(t *testing.T) {
	e := NewAccessEvaluator(nil)
	rule := database.AccessRule{SourceContactID: "c1"}
	if e.matchSourceContact(rule, RouteMessage{From: "!8c488501"}) {
		t.Fatal("no resolver installed: must not match")
	}
	e.SetContactAddresses(func(string) ([]string, bool) { return nil, false })
	if e.matchSourceContact(rule, RouteMessage{From: "!8c488501"}) {
		t.Fatal("unknown contact: must not match")
	}
}
