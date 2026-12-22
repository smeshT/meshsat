package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"meshsat/internal/directory"
)

// handleCreateDirectoryContact is "add contact": a name, and nothing else.
// Addresses are added one at a time through POST /directory/contacts/{id}/
// addresses, which is what makes one party reachable on several bearers
// without the create call having to know which. [MESHSAT-1908]
func (s *Server) handleCreateDirectoryContact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DisplayName string `json:"display_name"`
		Notes       string `json:"notes"`
		Org         string `json:"org"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if body.DisplayName == "" {
		writeError(w, http.StatusBadRequest, "display_name is required")
		return
	}
	c := &directory.Contact{DisplayName: body.DisplayName, Notes: body.Notes, Org: body.Org}
	store := directory.NewSQLStore(s.db.DB)
	if err := store.CreateContact(r.Context(), c); err != nil {
		writeDirectoryStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// handleDeleteDirectoryContact removes a contact and the addresses, keys and
// group memberships that hang off it. It is what a merge needs: attach the
// address to the surviving contact, then delete the one that was a device
// mistaken for a person. [MESHSAT-1908]
func (s *Server) handleDeleteDirectoryContact(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	store := directory.NewSQLStore(s.db.DB)
	if err := store.DeleteContact(r.Context(), id); err != nil {
		writeDirectoryStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
