package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"meshsat/internal/directory"
)

// addContact posts a name and returns the decoded contact.
func addContact(t *testing.T, s *Server, name string) directory.Contact {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/directory/contacts", strings.NewReader(`{"display_name":"`+name+`"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create %q: %d %s", name, w.Code, w.Body.String())
	}
	var c directory.Contact
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDirectoryCreateContact_NameIsEnough(t *testing.T) {
	s := newTestServerWithDB(t)
	c := addContact(t, s, "Jack")
	if c.ID == "" {
		t.Fatal("no id")
	}
	if c.DisplayName != "Jack" {
		t.Fatalf("name %q", c.DisplayName)
	}
	if c.Origin != directory.OriginLocal {
		t.Fatalf("origin %q, want local", c.Origin)
	}
}

func TestDirectoryCreateContact_RejectsEmptyName(t *testing.T) {
	s := newTestServerWithDB(t)
	req := httptest.NewRequest("POST", "/api/directory/contacts", strings.NewReader(`{"display_name":""}`))
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", w.Code)
	}
}

// The operator's case: one party, reachable on two bearers.
func TestDirectoryContact_TakesAnAddressOnEachBearer(t *testing.T) {
	s := newTestServerWithDB(t)
	c := addContact(t, s, "Jack")
	store := directory.NewSQLStore(s.db.DB)
	for _, a := range []directory.Address{
		{Kind: directory.KindReticulum, Value: "0e66bf1e29792d9e95317f196a67ee0d", Label: "sjgraph"},
		{Kind: directory.KindMeshtastic, Value: "!8c488501", Label: "sjmesht"},
	} {
		a.ContactID = c.ID
		if err := store.AddAddress(context.Background(), &a); err != nil {
			t.Fatalf("add %s: %v", a.Kind, err)
		}
	}
	got, err := store.Resolve(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Addresses) != 2 {
		t.Fatalf("addresses: %+v", got.Addresses)
	}
}

// Deleting a contact takes its addresses with it: a merge attaches the
// address to the survivor first, then deletes the device.
func TestDirectoryDeleteContact_CascadesAddresses(t *testing.T) {
	s := newTestServerWithDB(t)
	c := addContact(t, s, "sjmesht")
	store := directory.NewSQLStore(s.db.DB)
	a := directory.Address{ContactID: c.ID, Kind: directory.KindMeshtastic, Value: "!8c488501"}
	if err := store.AddAddress(context.Background(), &a); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("DELETE", "/api/directory/contacts/"+c.ID, nil)
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if got, err := store.FindByAddress(context.Background(), directory.KindMeshtastic, "!8c488501"); err == nil && got != nil {
		t.Fatal("address survived its contact")
	}
}
