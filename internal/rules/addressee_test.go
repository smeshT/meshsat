package rules

import (
	"encoding/json"
	"testing"

	"meshsat/internal/database"
)

// A rule that says "only what is addressed to me" must not fire on the same
// callsign appearing inside the body. Keyword cannot express that; addressees
// can. [MESHSAT-1901]
func TestAddresseeFilterSeparatesTheFieldFromTheBody(t *testing.T) {
	e := &AccessEvaluator{}
	rule := database.AccessRule{
		ID:        1,
		Name:      "to me only",
		Action:    "allow",
		Enabled:   true,
		ForwardTo: "lxmf_0",
		Filters:   `{"addressees":"[\"KF0YRY\"]"}`,
	}

	addressed := RouteMessage{Text: "KJ5FQT kf0yry hello", Addressee: "kf0yry"}
	if !e.matchFilters(rule, addressed) {
		t.Fatal("a frame addressed to kf0yry must match a rule written KF0YRY")
	}

	// The callsign is in the body, but the frame is addressed elsewhere.
	notAddressed := RouteMessage{Text: "KJ5FQT W1AW kf0yry is on 40m", Addressee: "W1AW"}
	if e.matchFilters(rule, notAddressed) {
		t.Fatal("a frame addressed to W1AW must not match a rule for kf0yry just because the body names kf0yry")
	}

	// Keyword demonstrates the bug addressees exists to avoid.
	kw := rule
	kw.Filters = `{"keyword":"kf0yry"}`
	if !e.matchFilters(kw, notAddressed) {
		t.Fatal("keyword is expected to match the body; if this ever stops, addressees may be redundant")
	}
}

// An empty addressees list is no constraint, matching how channels, nodes and
// portnums behave.
func TestAddresseeFilterEmptyIsNoConstraint(t *testing.T) {
	e := &AccessEvaluator{}
	rule := database.AccessRule{ID: 2, Action: "allow", Enabled: true, Filters: `{"addressees":"[]"}`}
	if !e.matchFilters(rule, RouteMessage{Text: "anything"}) {
		t.Fatal("an empty addressees list must not restrict the rule")
	}
}

// A frame with no addressee must not satisfy a rule that names one: the field
// is absent, not empty-string-matches. Otherwise "only what is addressed to me"
// would also carry every frame that names no one.
func TestAddresseeFilterDoesNotMatchAnAbsentAddressee(t *testing.T) {
	e := &AccessEvaluator{}
	rule := database.AccessRule{ID: 3, Action: "allow", Enabled: true, Filters: `{"addressees":"[\"KF0YRY\"]"}`}
	if e.matchFilters(rule, RouteMessage{Text: "KJ5FQT hello"}) {
		t.Fatal("a frame with no addressee must not match a rule that names one")
	}
}

// The filters JSON is what the API stores. Channels, nodes and portnums are
// stored as a JSON array *inside a string*; addressees follows that convention
// so the existing rule editor and every stored rule keep working unchanged.
func TestAddresseeFilterRoundTripsAsNestedJSON(t *testing.T) {
	var f AccessFilters
	if err := json.Unmarshal([]byte(`{"addressees":"[\"N0CALL\",\"KJ5FQT-7\"]"}`), &f); err != nil {
		t.Fatal(err)
	}
	if f.Addressees != `["N0CALL","KJ5FQT-7"]` {
		t.Fatalf("addressees did not unmarshal: %q", f.Addressees)
	}

	rule := database.AccessRule{ID: 4, Action: "allow", Enabled: true, Filters: `{"addressees":"[\"N0CALL\"]"}`}
	e := &AccessEvaluator{}
	if !e.matchFilters(rule, RouteMessage{Addressee: "n0call"}) {
		t.Fatal("a nested-JSON addressees list must match, case-insensitively")
	}
	if e.matchFilters(rule, RouteMessage{Addressee: "W1AW"}) {
		t.Fatal("a nested-JSON addressees list must not match another addressee")
	}
}

// The filters JSON stores each list as a JSON array *inside a string*. A list
// written as a plain JSON array unmarshals into a string field with an error,
// and matchFilters treats an unmarshal error as "no filters" — so the rule
// matches everything instead of failing. That is the existing behaviour for
// nodes, channels and portnums, and addressees inherits it. This test pins the
// asymmetry so the gap is visible when it is fixed; it is not a claim that the
// behaviour is correct. [MESHSAT-1901, upstream gap]
func TestListsWrittenAsPlainArraysFailOpen(t *testing.T) {
	e := &AccessEvaluator{}
	msg := RouteMessage{Text: "hello", From: "!aaa111", Addressee: "W1AW"}

	cases := []struct{ name, filters string }{
		{"nodes plain array", `{"nodes":["!bbb222"]}`},
		{"addressees plain array", `{"addressees":["KF0YRY"]}`},
	}
	for _, c := range cases {
		r := database.AccessRule{ID: 9, Action: "allow", Enabled: true, Filters: c.filters}
		if !e.matchFilters(r, msg) {
			t.Errorf("%s: expected the documented fail-open behaviour; if this changed, update the test and the changelog", c.name)
		}
	}
}
