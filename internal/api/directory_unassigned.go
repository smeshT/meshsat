package api

import (
	"net/http"

	"meshsat/internal/directory"
)

// unassignedAddress is a party the bridge has heard and no contact owns.
// It is what "heard nodes" lists: reachable, namable, and not yet a person.
type unassignedAddress struct {
	Kind        string `json:"kind"`
	Value       string `json:"value"`
	DisplayName string `json:"display_name,omitempty"`
	Hops        int    `json:"hops,omitempty"`
	Interface   string `json:"interface,omitempty"`
	LastSeen    string `json:"last_seen,omitempty"`
}

// handleListUnassigned lists announced LXMF peers that no directory address
// already names. An announce proves a machine exists; it does not prove who
// owns it, so these are candidates for a contact, never contacts. The
// operator attaches one with POST /directory/contacts/{id}/addresses.
// [MESHSAT-1908]
func (s *Server) handleListUnassigned(w http.ResponseWriter, r *http.Request) {
	out := []unassignedAddress{}
	// Meshtastic nodes: a NODEINFO_APP is the same evidence as an LXMF
	// announce, and the operator promotes them the same way.
	if s.mesh != nil {
		store := directory.NewSQLStore(s.db.DB)
		if nodes, err := s.mesh.GetNodes(r.Context()); err == nil {
			for _, n := range nodes {
				if n.UserID == "" {
					continue
				}
				if c, cerr := store.FindByAddress(r.Context(), directory.KindMeshtastic, n.UserID); cerr == nil && c != nil {
					continue
				}
				name := n.LongName
				if name == "" {
					name = n.ShortName
				}
				out = append(out, unassignedAddress{
					Kind:        string(directory.KindMeshtastic),
					Value:       n.UserID,
					DisplayName: name,
					LastSeen:    n.LastHeardStr,
				})
			}
		}
	}
	if s.lxmfRouter != nil {
		store := directory.NewSQLStore(s.db.DB)
		for _, p := range s.lxmfRouter.Peers() {
			if p.DestHash == "" {
				continue
			}
			// Already somebody's address: not a candidate.
			if c, err := store.FindByAddress(r.Context(), directory.KindReticulum, p.DestHash); err == nil && c != nil {
				continue
			}
			out = append(out, unassignedAddress{
				Kind:        string(directory.KindReticulum),
				Value:       p.DestHash,
				DisplayName: p.DisplayName,
				Hops:        p.Hops,
				Interface:   p.Interface,
				LastSeen:    p.LastSeen,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
