package api

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"meshsat/internal/database"
	"meshsat/internal/directory"
	"meshsat/internal/engine"
)

// The directory's contacts as JSON, for the compose screen. Send-to-contact
// resolves a contact in the directory (directory_contacts, which the Hub's
// pushes, vCard and QR imports fill), while GET /api/contacts serves the
// older contacts table; the picker read that one, so a directory contact
// could not be picked and a picked one could not be sent to. [MESHSAT-1584]

// @Summary List directory contacts
// @Description Every contact in the directory with its addresses (kind,
// @Description value, label, rank), the contacts send-to-contact and delivery
// @Description intents resolve, ordered by name. Keys are never included.
// @Description `?team=` filters by team.
// @Tags directory
// @Produce json
// @Param team query string false "Team filter"
// @Param limit query integer false "Max contacts (default 1000, at most 10000)"
// @Success 200 {array} directory.Contact
// @Failure 500 {object} map[string]string
// @Router /api/directory/contacts [get]
func (s *Server) handleListDirectoryContacts(w http.ResponseWriter, r *http.Request) {
	limit := 1000
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 {
		limit = min(v, 10000)
	}
	store := directory.NewSQLStore(s.db.DB)
	contacts, err := store.ListContacts(r.Context(), directory.ContactFilter{Team: r.URL.Query().Get("team"), Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range contacts {
		addrs, err := store.ListAddresses(r.Context(), contacts[i].ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		contacts[i].Addresses = addrs
		contacts[i].Keys = nil // never on this endpoint: a key row can be private key material
	}
	if contacts == nil {
		contacts = []directory.Contact{}
	}
	writeJSON(w, http.StatusOK, contacts)
}

// contactAddressOn resolves a directory contact to the address it carries on
// the given bearer, in the form that bearer reads.
//
// The contact is the durable party, the address is one of their machines. A
// rule or a send that names the contact asks "where does Jack receive on
// LXMF", which is a question the bearer answers: hand this a "mesh" bearer
// and the same contact yields a node id. It fails when the contact has no
// address of that kind, because the caller would otherwise send unaddressed.
// [MESHSAT-1908]
func (s *Server) contactAddressOn(contactID, channelType string) (string, error) {
	store := directory.NewSQLStore(s.db.DB)
	c, err := store.Resolve(context.Background(), contactID)
	if err != nil {
		return "", fmt.Errorf("resolve contact %s: %w", contactID, err)
	}
	want := engine.KindForChannelType(channelType)
	for _, a := range c.Addresses {
		if a.Kind != want {
			continue
		}
		if want == directory.KindReticulum {
			if b, err := hex.DecodeString(a.Value); err != nil || len(b) != 16 {
				return "", fmt.Errorf("contact %s has a malformed %s address", contactID, want)
			}
		}
		return a.Value, nil
	}
	return "", fmt.Errorf("contact %s has no %s address", contactID, want)
}

// @Summary A contact's conversation across every address it carries
// @Description Messages with this contact on each bearer it has an address
// @Description for, newest first. The directory contact is the party; the
// @Description messages are keyed by the addresses, so this reads whatever
// @Description bearers that party uses rather than a fixed transport list.
// @Tags directory
// @Produce json
// @Param id path string true "Contact id"
// @Param limit query integer false "Max messages (default 100)"
// @Success 200 {array} map[string]any
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /api/directory/contacts/{id}/conversation [get]
func (s *Server) handleDirectoryContactConversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "contact id is required")
		return
	}
	limit := 100
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 {
		limit = min(v, 1000)
	}
	store := directory.NewSQLStore(s.db.DB)
	c, err := store.Resolve(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such contact")
		return
	}

	var messages []database.UnifiedMessage
	for _, a := range c.Addresses {
		var msgs []database.UnifiedMessage
		var err error
		switch a.Kind {
		case directory.KindReticulum:
			// LXMF threads are keyed by the destination hash both ways.
			msgs, err = s.db.GetMessagesWithParty(a.Value, "reticulum", limit)
		case directory.KindMeshtastic:
			msgs, err = s.db.GetMessagesWithParty(a.Value, "meshtastic", limit)
		default:
			// A bearer with no message history table contributes nothing;
			// APRS and SMS are heard but not threaded here.
			continue
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		messages = append(messages, msgs...)
	}
	// Newest first across bearers: a thread is one thread even when the
	// party is reachable two ways and half of it arrived on each.
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].Timestamp > messages[j].Timestamp })
	if len(messages) > limit {
		messages = messages[:limit]
	}
	if messages == nil {
		messages = []database.UnifiedMessage{}
	}
	writeJSON(w, http.StatusOK, messages)
}
