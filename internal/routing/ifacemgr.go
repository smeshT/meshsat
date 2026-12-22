package routing

// IfaceManager: the runtime lifecycle of the dynamic Reticulum interface
// types (rnode, udp, auto, kiss, tcp_rns), persisted in routing_ifaces and
// driven from Settings > Routing without a restart. Environment variables seed
// a first instance on a fresh database; after that the table is the truth.
// [MESHSAT-1350]

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"meshsat/internal/database"
	"meshsat/internal/reticulum"
	"meshsat/internal/rnode"
)

// Dynamic interface types.
const (
	DynTypeRNode = "rnode"
	DynTypeUDP   = "udp"
	DynTypeAuto  = "auto"
	DynTypeKISS  = "kiss"
	// DynTypeTCPRNS is the RNS TCP client (TCPRNSClient). Its first instance
	// is tcp_rns_0, MeshSat Android's link id; the name keeps it clear of the
	// static tcp_0.
	DynTypeTCPRNS = "tcp_rns"
	// DynTypeAX25 is an AX.25 packet interface on a KISS TNC, which is how a
	// radio carries APRS. It is a separate type from DynTypeKISS because the
	// two speak different things on the same socket: a kiss row puts Reticulum
	// packets into KISS frames, and an ax25 row puts AX.25 UI frames built
	// with its own source and destination callsigns. A KISS row pointed at a
	// TNC running packet radio therefore does not work, and never did — the
	// TNC has no Reticulum peer to hand the frame to.
	DynTypeAX25 = "ax25"
)

// DynTypes lists the types the manager knows, in UI order.
var DynTypes = []string{DynTypeRNode, DynTypeUDP, DynTypeAuto, DynTypeKISS, DynTypeTCPRNS, DynTypeAX25}

// APRSGatewayLink is what an ax25 row needs from the APRS gateway: one KISS
// link it can send on. The gateway package's APRSGateway satisfies it, and
// the manager takes it structurally so routing does not import gateway.
type APRSGatewayLink interface {
	KISSSendFrame(payload []byte) error
}

// FrameSource is the receive side of the same link, kept separate because a
// nil gateway has to be reported as nil and not as a typed nil interface.
type FrameSource interface {
	SubscribeFrames() (<-chan []byte, func())
}

// SubscribeGatewayFrames subscribes an ax25 row to the gateway's decoded
// frames, or reports nil when the value in hand cannot do it.
func SubscribeGatewayFrames(g any) (<-chan []byte, func()) {
	src, ok := g.(FrameSource)
	if !ok {
		return nil, nil
	}
	return src.SubscribeFrames()
}

// PacketSink is the processor side the manager plugs interfaces into.
type PacketSink interface {
	InjectReticulumPacket(packet []byte, sourceIface string)
	RegisterPacketSender(ifaceID string, fn func(ctx context.Context, data []byte) error)
	UnregisterPacketSender(ifaceID string)
	// InjectRadioFrame hands a frame that is not a Reticulum packet to the
	// access rules as if it arrived from sourceIface. Only a rule carries it
	// anywhere; nothing is put into the node. Used by a KISS row in rules
	// mode, where the bearer carries station frames and not a Reticulum
	// segment. [MESHSAT-1901]
	InjectRadioFrame(frame []byte, sourceIface, callsign string)
}

// dynIface is what every managed instance exposes to the manager.
type dynIface interface {
	Start(ctx context.Context) error
	Stop()
	Send(ctx context.Context, packet []byte) error
	IsOnline() bool
}

// IfaceManagerConfig wires the manager.
type IfaceManagerConfig struct {
	DB         *database.DB
	Registry   *InterfaceRegistry
	Sink       PacketSink
	BLEAdapter string
	// APRSGateway resolves the running APRS gateway, or nil when there is
	// none. An ax25 row that rides the gateway's TNC link asks for it on
	// every send, because the gateway is recreated by
	// PUT /api/gateways/aprs and a captured pointer would outlive its
	// target. [MESHSAT-403, MESHSAT-514]
	//
	// Declared structurally: the gateway package imports this one, so naming
	// its type here would be an import cycle.
	APRSGateway func() APRSGatewayLink

	// ReportState tells the interface manager what a link is doing, keyed by
	// row id: online when it attaches, offline when it drops, an error string
	// when the loss was a fault rather than a hangup. Installed by the engine
	// side, whose InterfaceManager owns the state. Without it a kiss or ax25
	// row's liveness would have to be guessed from its channel type at load
	// time, which is what this replaces. [MESHSAT-1906]
	ReportState func(id string, online bool, errMsg string)
	// OnRNodeSupervised is called for an RNode instance whose port is
	// "auto": main.go arms the device supervisor's RNode probe and routes
	// port found/lost callbacks to it. Nil disables auto ports.
	OnRNodeSupervised func(id string, r *RNodeInterface)
	// OnRNodeUnsupervised undoes the above when the instance stops.
	OnRNodeUnsupervised func(id string)
	// ExcludePort keeps the device supervisor off a KISS TNC's serial port.
	ExcludePort func(path string)
	// ClaimPort records that a serial path belongs to owner, so the device
	// supervisor's scan skips it. Unlike ExcludePort the port stays openable
	// by owner; an RNode bound to a fixed path uses this, because its driver
	// accepts only a port owned by its own name.
	ClaimPort func(path, owner string)
	// Coded holds the access-coded tcp_rns rows (coded.go); rnsstack reads
	// it as part of the node's transmitter. Nil refuses to start a coded row.
	Coded *CodedIfaces
	// ClientCert supplies the certificate a tcp_rns TLS connection presents
	// when the server asks for one; it is called at each such handshake.
	// main.go returns the Hub client certificate and key from hub_connection
	// when both are stored. Nil, or a nil certificate, presents none.
	ClientCert func() (*tls.Certificate, error)
}

// DynIfaceStatus is the API view of one managed interface. For tcp_rns,
// online means connected, last_error is the last connect or TLS handshake
// error (a connection clears it), and summary is "host:port", or
// "host:port, TLS" when the link is TLS.
type DynIfaceStatus struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Enabled   bool            `json:"enabled"`
	Running   bool            `json:"running"`
	Online    bool            `json:"online"`
	Config    json.RawMessage `json:"config"`
	LastError string          `json:"last_error,omitempty"`
	Summary   string          `json:"summary"`
	// Coded: a tcp_rns row with an access code. Its config is shown without
	// the passphrase, and the row is not among the registry's interfaces.
	Coded     bool   `json:"coded,omitempty"`
	Stats     any    `json:"stats,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type dynInstance struct {
	row     database.RoutingIface
	iface   dynIface
	ri      *ReticulumInterface
	coded   bool
	running bool
	lastErr string
	summary string
	cancel  context.CancelFunc
}

// IfaceManager owns the dynamic interfaces.
type IfaceManager struct {
	cfg  IfaceManagerConfig
	mu   sync.Mutex
	inst map[string]*dynInstance
	ctx  context.Context
	// opMu runs one create, update, delete, restart or reconcile at a time:
	// each spans an id allocation or a stop, save and start that mu alone
	// does not hold together (MESHSAT-1715 review).
	opMu sync.Mutex
}

// NewIfaceManager creates the manager.
func NewIfaceManager(cfg IfaceManagerConfig) *IfaceManager {
	return &IfaceManager{cfg: cfg, inst: make(map[string]*dynInstance)}
}

// ValidateDynConfig parses and checks a type's JSON config, returning the
// normalised JSON. It is what the API calls before saving.
func ValidateDynConfig(ifType string, raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	switch ifType {
	case DynTypeRNode:
		var c RNodeInterfaceConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("rnode config: %w", err)
		}
		if c.Port == "" {
			c.Port = "auto"
		}
		if c.Preset != "" {
			p := rnode.PresetByID(c.Preset)
			if p == nil {
				return nil, fmt.Errorf("unknown preset %q", c.Preset)
			}
			if c.Params.Frequency == 0 {
				c.Params.Frequency = p.Frequency
			}
			if c.Params.Bandwidth == 0 {
				c.Params.Bandwidth = p.Bandwidth
			}
			if c.Params.SF == 0 {
				c.Params.SF = p.SF
			}
			if c.Params.CR == 0 {
				c.Params.CR = p.CR
			}
			if c.Params.TXPower == 0 {
				c.Params.TXPower = p.TXPower
			}
		}
		if err := c.Params.Validate(); err != nil {
			return nil, err
		}
		if c.IDCallsign != "" && c.IDInterval == 0 {
			c.IDInterval = 10 * time.Minute
		}
		return json.Marshal(c)
	case DynTypeUDP:
		var c UDPInterfaceConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("udp config: %w", err)
		}
		if c.Device == "" && c.ForwardAddr == "" {
			return nil, fmt.Errorf("udp: a device or a forward address is required")
		}
		if c.Device == "wlan0" {
			return nil, fmt.Errorf("udp: wlan0 is the management path and may not carry a Reticulum interface")
		}
		return json.Marshal(c)
	case DynTypeAuto:
		var c AutoInterfaceConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("auto config: %w", err)
		}
		if c.GroupID == "" {
			c.GroupID = AutoDefaultGroup
		}
		if len(c.Devices) == 0 {
			c.Devices = []string{"eth0"}
		}
		for _, d := range c.Devices {
			if d == "wlan0" {
				return nil, fmt.Errorf("auto: wlan0 is the management path and may not carry a Reticulum interface")
			}
		}
		return json.Marshal(c)
	case DynTypeAX25:
		var c AX25InterfaceConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("ax25 config: %w", err)
		}
		c.KISSAddr = strings.TrimSpace(c.KISSAddr)
		c.Callsign = strings.TrimSpace(c.Callsign)
		c.DestCall = strings.TrimSpace(c.DestCall)
		if c.KISSAddr == "" {
			return nil, fmt.Errorf("ax25: kiss address required (tcp://host:port, or %q to ride the APRS gateway's TNC link)", KISSAddrGateway)
		}
		if c.KISSAddr != KISSAddrGateway {
			if !strings.HasPrefix(strings.ToLower(c.KISSAddr), "tcp://") &&
				!strings.Contains(c.KISSAddr, ":") {
				return nil, fmt.Errorf("ax25: kiss address %q is neither tcp://host:port nor %q", c.KISSAddr, KISSAddrGateway)
			}
		}
		// The interface transmits as someone: an AX.25 UI frame carries a
		// source address in every packet, so a row without a callsign has
		// nothing to put there and the TNC would send an empty address.
		if c.Callsign == "" {
			return nil, fmt.Errorf("ax25: callsign required, it is the source address of every frame")
		}
		if !validCallsign(strings.SplitN(c.Callsign, "-", 2)[0]) {
			return nil, fmt.Errorf("ax25: callsign %q is not letters and digits", c.Callsign)
		}
		if c.DestCall != "" && !validCallsign(strings.SplitN(c.DestCall, "-", 2)[0]) {
			return nil, fmt.Errorf("ax25: destination %q is not letters and digits", c.DestCall)
		}
		return json.Marshal(c)
	case DynTypeKISS:
		var c KISSInterfaceConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("kiss config: %w", err)
		}
		if c.Port == "" {
			return nil, fmt.Errorf("kiss: port required (/dev/... or tcp://host:port)")
		}
		c.Mode = strings.TrimSpace(c.Mode)
		c.Callsign = strings.TrimSpace(c.Callsign)
		switch c.ModeOrDefault() {
		case KISSModeReticulum, KISSModeRules:
		default:
			return nil, fmt.Errorf("kiss: mode is %q or %q", KISSModeReticulum, KISSModeRules)
		}
		if c.RulesMode() && c.Callsign == "" {
			// A rules row is a station: it transmits as someone, and a frame
			// arriving back is attributed to someone. Without a callsign the
			// rule author cannot write a rule that matches either direction.
			return nil, fmt.Errorf("kiss: mode %q needs a callsign to transmit as", KISSModeRules)
		}
		if c.Callsign != "" && !validCallsign(c.Callsign) {
			return nil, fmt.Errorf("kiss: callsign %q is not letters and digits", c.Callsign)
		}
		c.ReservePort = strings.TrimSpace(c.ReservePort)
		if c.ReservePort != "" {
			// A reserved port is a device this row keeps away from every other
			// subsystem. Accepting an address here would put a name in the
			// guard that no scan ever produces, which reads as protected and
			// is not. [MESHSAT-1902]
			if strings.HasPrefix(strings.ToLower(c.ReservePort), "tcp://") {
				return nil, fmt.Errorf("kiss: reserve_port is a serial device, not %q", c.ReservePort)
			}
			if !strings.HasPrefix(c.ReservePort, "/dev/") && !strings.HasPrefix(c.ReservePort, "/dev/serial/") {
				return nil, fmt.Errorf("kiss: reserve_port %q is not a /dev path", c.ReservePort)
			}
		}
		return json.Marshal(c)
	case DynTypeTCPRNS:
		var c TCPRNSConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("tcp_rns config: %w", err)
		}
		c.Host = strings.TrimSpace(c.Host)
		if c.Host == "" {
			return nil, fmt.Errorf("tcp_rns: host required")
		}
		if c.Port == 0 {
			c.Port = TCPRNSDefaultPort
		}
		if c.Port < 1 || c.Port > 65535 {
			return nil, fmt.Errorf("tcp_rns: port must be 1-65535")
		}
		c.IFACNetname = strings.TrimSpace(c.IFACNetname)
		if c.Coded() {
			if c.IFACNetname == "" || c.IFACPassphrase == "" {
				return nil, fmt.Errorf("tcp_rns: ifac_netname and ifac_passphrase go together")
			}
			if len(c.IFACNetname) > 128 || len(c.IFACPassphrase) > 256 {
				return nil, fmt.Errorf("tcp_rns: ifac_netname is at most 128 characters, ifac_passphrase 256")
			}
		}
		c.Managed = strings.TrimSpace(c.Managed)
		if c.Managed != "" && c.Managed != TCPRNSManagedHub {
			return nil, fmt.Errorf("tcp_rns: managed is empty or %q", TCPRNSManagedHub)
		}
		// The row the Hub keeps never becomes an ordinary one: uncoded, it
		// would run on the legacy layer, not as a leaf.
		if c.Managed == TCPRNSManagedHub && !c.Coded() {
			return nil, fmt.Errorf("tcp_rns: the row the Hub manages carries an access code")
		}
		// tls is kept as sent: port 443 turns TLS on at connect time
		// (TCPRNSEffectiveTLS), not in the stored switch.
		return json.Marshal(c)
	}
	return nil, fmt.Errorf("unknown interface type %q", ifType)
}

// Load reads the table and starts every enabled instance.
func (m *IfaceManager) Load(ctx context.Context) error {
	m.ctx = ctx
	rows, err := m.cfg.DB.ListRoutingIfaces()
	if err != nil {
		return err
	}
	for _, r := range rows {
		m.mu.Lock()
		m.inst[r.ID] = &dynInstance{row: r}
		m.mu.Unlock()
		if r.Enabled {
			if err := m.start(r.ID); err != nil {
				log.Warn().Err(err).Str("iface", r.ID).Msg("ifacemgr: start failed")
			}
		}
	}
	return nil
}

// Seed creates an instance from environment defaults when the table holds
// no instance of that type yet. Returns the id, or "" when nothing was done.
func (m *IfaceManager) Seed(ifType string, cfg any) (string, error) {
	rows, err := m.cfg.DB.ListRoutingIfaces()
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.Type == ifType {
			return "", nil
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	id, err := m.Create(ifType, raw, true)
	if err != nil {
		return "", err
	}
	log.Info().Str("iface", id).Msg("ifacemgr: seeded from environment; edit it under Settings > Routing from now on")
	return id, nil
}

// Create validates, persists and (if enabled) starts a new instance.
func (m *IfaceManager) Create(ifType string, raw json.RawMessage, enabled bool) (string, error) {
	if ifType == DynTypeTCPRNS && markedManaged(raw) {
		return "", errManagedByHub
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.create(ifType, raw, enabled)
}

func (m *IfaceManager) create(ifType string, raw json.RawMessage, enabled bool) (string, error) {
	norm, err := ValidateDynConfig(ifType, raw)
	if err != nil {
		return "", err
	}
	id, err := m.cfg.DB.NextRoutingIfaceID(ifType)
	if err != nil {
		return "", err
	}
	if (m.cfg.Registry != nil && m.cfg.Registry.Get(id) != nil) || m.cfg.Coded.Has(id) {
		return "", fmt.Errorf("interface id %s is already registered", id)
	}
	row := database.RoutingIface{ID: id, Type: ifType, Enabled: enabled, Config: string(norm)}
	if err := m.cfg.DB.SaveRoutingIface(row); err != nil {
		return "", err
	}
	m.mu.Lock()
	m.inst[id] = &dynInstance{row: row}
	m.mu.Unlock()
	if enabled {
		if err := m.start(id); err != nil {
			return id, err
		}
	}
	return id, nil
}

// Update replaces an instance's config and enabled flag and restarts it.
func (m *IfaceManager) Update(id string, raw json.RawMessage, enabled bool) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	in, ok := m.inst[id]
	m.mu.Unlock()
	if ok && in.row.Type == DynTypeTCPRNS && markedManaged(raw) && !markedManaged(json.RawMessage(in.row.Config)) {
		return errManagedByHub
	}
	return m.update(id, raw, enabled)
}

func (m *IfaceManager) update(id string, raw json.RawMessage, enabled bool) error {
	m.mu.Lock()
	in, ok := m.inst[id]
	m.mu.Unlock()
	if !ok {
		return database.ErrRoutingIfaceNotFound
	}
	if raw == nil {
		raw = json.RawMessage(in.row.Config)
	}
	if in.row.Type == DynTypeTCPRNS {
		raw = keepTCPRNSPassphrase(json.RawMessage(in.row.Config), raw)
		raw = keepTCPRNSManaged(json.RawMessage(in.row.Config), raw)
	}
	norm, err := ValidateDynConfig(in.row.Type, raw)
	if err != nil {
		return err
	}
	m.stop(id)
	row := in.row
	row.Enabled = enabled
	row.Config = string(norm)
	if err := m.cfg.DB.SaveRoutingIface(row); err != nil {
		return err
	}
	m.mu.Lock()
	in.row = row
	m.mu.Unlock()
	if enabled {
		return m.start(id)
	}
	return nil
}

// Restart stops and starts an instance.
func (m *IfaceManager) Restart(id string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	in, ok := m.inst[id]
	m.mu.Unlock()
	if !ok {
		return database.ErrRoutingIfaceNotFound
	}
	m.stop(id)
	if !in.row.Enabled {
		return fmt.Errorf("%s is disabled", id)
	}
	return m.start(id)
}

// Delete stops and removes an instance.
func (m *IfaceManager) Delete(id string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.delete(id)
}

func (m *IfaceManager) delete(id string) error {
	m.stop(id)
	if err := m.cfg.DB.DeleteRoutingIface(id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.inst, id)
	m.mu.Unlock()
	return nil
}

// Get returns one instance's status.
func (m *IfaceManager) Get(id string) (*DynIfaceStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.inst[id]
	if !ok {
		return nil, database.ErrRoutingIfaceNotFound
	}
	s := m.status(in)
	return &s, nil
}

// List returns every instance's status, ordered by id.
func (m *IfaceManager) List() []DynIfaceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DynIfaceStatus, 0, len(m.inst))
	for _, in := range m.inst {
		out = append(out, m.status(in))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// RNode returns the RNode instance behind an id (for the supervisor hooks).
func (m *IfaceManager) RNode(id string) *RNodeInterface {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in, ok := m.inst[id]; ok {
		if r, ok := in.iface.(*RNodeInterface); ok {
			return r
		}
	}
	return nil
}

// StopAll stops every running instance (shutdown).
func (m *IfaceManager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.inst))
	for id := range m.inst {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.stop(id)
	}
}

func (m *IfaceManager) status(in *dynInstance) DynIfaceStatus {
	s := DynIfaceStatus{
		ID: in.row.ID, Type: in.row.Type, Enabled: in.row.Enabled, Running: in.running,
		Config: json.RawMessage(in.row.Config), LastError: in.lastErr, Summary: in.summary, UpdatedAt: in.row.UpdatedAt,
	}
	if in.row.Type == DynTypeTCPRNS {
		var c TCPRNSConfig
		if err := json.Unmarshal([]byte(in.row.Config), &c); err != nil {
			s.Config = json.RawMessage(`{}`) // never the stored text, which may hold a passphrase
		} else if c.Coded() {
			c.IFACPassphrase = ""
			s.Config, _ = json.Marshal(c)
			s.Coded = true
		}
	}
	if in.iface != nil && in.running {
		s.Online = in.iface.IsOnline()
		if in.coded && !m.cfg.Coded.Armed(in.row.ID) {
			// Connected, but the node is not running: nothing is sent and
			// everything received is dropped.
			if s.Online {
				s.LastError = "connected, but the Reticulum node is not running: nothing crosses this row"
			}
			s.Online = false
		}
		switch x := in.iface.(type) {
		case *RNodeInterface:
			st := x.Stats()
			s.Stats = map[string]any{"rnode": st, "port": x.Port(), "bitrate": x.Bitrate()}
			if le := x.LastError(); le != "" {
				s.LastError = le
			}
		case *UDPInterface:
			rx, tx := x.Counters()
			s.Stats = map[string]any{"rx_bytes": rx, "tx_bytes": tx}
		case *AutoInterface:
			s.Stats = map[string]any{"peers": x.Peers(), "peer_count": x.PeerCount(), "group": x.GroupHex()}
		case *KISSInterface:
			rx, tx := x.Counters()
			s.Stats = map[string]any{"rx_bytes": rx, "tx_bytes": tx}
			if le := x.LastError(); le != "" {
				s.LastError = le
			}
		case *TCPRNSClient:
			rx, tx := x.Counters()
			s.Stats = map[string]any{"rx_bytes": rx, "tx_bytes": tx}
			if le := x.LastError(); le != "" {
				s.LastError = le
			}
		}
	}
	return s
}

func (m *IfaceManager) build(row database.RoutingIface) (dynIface, reticulum.InterfaceType, int, string, error) {
	sink := m.cfg.Sink
	cb := func(packet []byte) {
		if sink != nil {
			sink.InjectReticulumPacket(packet, row.ID)
		}
	}
	if row.Type == DynTypeKISS {
		// A rules row's frames are station frames, so they must not reach the
		// node. The branch is made here, once, from the row's own config: one
		// frame, one consumer. [MESHSAT-1901]
		var kc KISSInterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &kc); err == nil && kc.RulesMode() {
			kissID, kissCS := row.ID, kc.Callsign
			cb = func(frame []byte) {
				if sink != nil {
					sink.InjectRadioFrame(frame, kissID, kissCS)
				}
			}
		}
	}
	switch row.Type {
	case DynTypeRNode:
		var c RNodeInterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		c.Name = row.ID
		if c.BLEAdapter == "" {
			c.BLEAdapter = m.cfg.BLEAdapter
		}
		// An RNode bound to a fixed serial path claims that device before the
		// device supervisor's scan looks at VID:PIDs, the same way a KISS row
		// does. Without the claim, an ESP32 RNode is indistinguishable from a
		// Meshtastic radio: both report the generic Espressif pair 303a:1001,
		// so the scan classified the RNode as Meshtastic, claimed its tty under
		// that role, and then the port guard refused rnode_0 its own device with
		// "belongs to meshtastic" -- forever, since the refusal repeated every
		// backoff. The claim is under this interface's own name because the
		// driver accepts a port owned by itself (rnode_interface.go:326) and
		// refuses one owned by anyone else -- including "excluded", which is
		// available to nobody. tcp:// and ble:// are not serial and have no
		// port to claim. [MESHSAT-1349]
		if m.cfg.ClaimPort != nil && c.Port != "" && c.Port != "auto" &&
			!strings.HasPrefix(strings.ToLower(c.Port), "tcp://") &&
			!strings.HasPrefix(strings.ToLower(c.Port), "ble://") {
			m.cfg.ClaimPort(c.Port, c.Name)
		}
		sum := fmt.Sprintf("%s, %.3f MHz, BW %d kHz, SF%d, CR%d, %d dBm", c.Port, float64(c.Params.Frequency)/1e6, c.Params.Bandwidth/1000, c.Params.SF, c.Params.CR, c.Params.TXPower)
		return NewRNodeInterface(c, cb), reticulum.IfaceRNode, reticulum.MTU, sum, nil
	case DynTypeUDP:
		var c UDPInterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		c.Name = row.ID
		sum := strings.TrimSpace(fmt.Sprintf("%s listen %s forward %s", c.Device, c.ListenAddr, c.ForwardAddr))
		return NewUDPInterface(c, cb), reticulum.IfaceUDP, UDPHWMTU, sum, nil
	case DynTypeAuto:
		var c AutoInterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		c.Name = row.ID
		sum := fmt.Sprintf("group %s on %s", c.GroupID, strings.Join(c.Devices, ", "))
		return NewAutoInterface(c, cb), reticulum.IfaceAuto, AutoHWMTU, sum, nil
	case DynTypeKISS:
		var c KISSInterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		c.Name = row.ID
		if m.cfg.ExcludePort != nil && !strings.HasPrefix(strings.ToLower(c.Port), "tcp://") {
			m.cfg.ExcludePort(c.Port)
		}
		// A device this row does not open but keeps out of everyone else's
		// scan: the HF modem's control line, whose port the Meshtastic
		// auto-detect would otherwise open and reset. [MESHSAT-1902]
		if m.cfg.ExcludePort != nil && c.ReservePort != "" {
			m.cfg.ExcludePort(c.ReservePort)
		}
		sum := fmt.Sprintf("%s, %d baud", c.Port, c.Baud)
		ki := NewKISSInterface(c, cb)
		if m.cfg.ReportState != nil {
			report := m.cfg.ReportState
			id := row.ID
			ki.SetStateReporter(func(online bool, errMsg string) {
				report(id, online, errMsg)
			})
		}
		return ki, reticulum.IfaceKISS, KISSHWMTU, sum, nil
	case DynTypeTCPRNS:
		var c TCPRNSConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		if c.Coded() {
			// Frames go to the node and nowhere else (coded.go).
			coded := m.cfg.Coded
			if coded == nil {
				return nil, "", 0, "", fmt.Errorf("%s has an access code and needs the Reticulum node (MESHSAT_RNS_ENABLED)", row.ID)
			}
			e := &codedEntry{}
			client := NewTCPRNSClient(row.ID, c, m.cfg.ClientCert, func(packet []byte) { coded.deliver(row.ID, e, packet) })
			client.coded = e
			return client, reticulum.IfaceTCP, TCPRNSHWMTU, c.Summary(), nil
		}
		return NewTCPRNSClient(row.ID, c, m.cfg.ClientCert, cb), reticulum.IfaceTCP, TCPRNSHWMTU, c.Summary(), nil
	case DynTypeAX25:
		var c AX25InterfaceConfig
		if err := json.Unmarshal([]byte(row.Config), &c); err != nil {
			return nil, "", 0, "", err
		}
		c.Name = row.ID
		ax := NewAX25Interface(c, cb)
		if m.cfg.ReportState != nil {
			report := m.cfg.ReportState
			id := row.ID
			ax.SetStateReporter(func(online bool, errMsg string) {
				report(id, online, errMsg)
			})
		}
		// A row that rides the gateway's TNC link resolves the gateway on
		// every send and every reconnect: the gateway is recreated by
		// PUT /api/gateways/aprs, and a pointer captured now would outlive
		// its target. [MESHSAT-403, MESHSAT-514]
		if m.cfg.APRSGateway != nil {
			resolve := m.cfg.APRSGateway
			ax.SetKISSTXProvider(func() KISSTXFunc {
				agw := resolve()
				if agw == nil {
					return nil
				}
				return func(payload []byte) error { return agw.KISSSendFrame(payload) }
			})
			ax.SetKISSRXProvider(func() (<-chan []byte, func()) {
				agw := resolve()
				if agw == nil {
					return nil, nil
				}
				return SubscribeGatewayFrames(agw)
			})
		}
		sum := fmt.Sprintf("ax25 %s via %s", c.Callsign, c.KISSAddr)
		return ax, reticulum.IfaceAX25, AX25HWMTU, sum, nil
	}
	return nil, "", 0, "", fmt.Errorf("unknown interface type %q", row.Type)
}

func (m *IfaceManager) start(id string) error {
	m.mu.Lock()
	in, ok := m.inst[id]
	if !ok {
		m.mu.Unlock()
		return database.ErrRoutingIfaceNotFound
	}
	if in.running {
		m.mu.Unlock()
		return nil
	}
	row := in.row
	m.mu.Unlock()

	iface, itype, mtu, summary, err := m.build(row)
	if err != nil {
		m.setErr(id, err)
		return err
	}
	base := m.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	if client, ok := iface.(*TCPRNSClient); ok && client.cfg.Coded() {
		return m.startCoded(ctx, cancel, in, row, client, mtu, summary)
	}
	if err := iface.Start(ctx); err != nil {
		cancel()
		m.setErr(id, err)
		return err
	}
	if m.cfg.Sink != nil {
		m.cfg.Sink.RegisterPacketSender(id, iface.Send)
	}
	var ri *ReticulumInterface
	if m.cfg.Registry != nil {
		ri = NewReticulumInterface(id, itype, mtu, iface.Send)
		ri.SetOnlineFunc(iface.IsOnline)
		if r, ok := iface.(*RNodeInterface); ok {
			ri.SetBitrateFunc(r.Bitrate)
		}
		m.cfg.Registry.Register(ri)
	}
	if r, ok := iface.(*RNodeInterface); ok && r.NeedsSupervisor() && m.cfg.OnRNodeSupervised != nil {
		m.cfg.OnRNodeSupervised(id, r)
	}
	m.mu.Lock()
	in.iface = iface
	in.ri = ri
	in.running = true
	in.lastErr = ""
	in.summary = summary
	in.cancel = cancel
	m.mu.Unlock()
	log.Info().Str("iface", id).Str("type", row.Type).Str("summary", summary).Msg("ifacemgr: interface started")
	return nil
}

// startCoded starts an access-coded tcp_rns row: registered with the node's
// coded set before the connection starts, and never with the registry or
// the processor (coded.go).
func (m *IfaceManager) startCoded(ctx context.Context, cancel context.CancelFunc, in *dynInstance, row database.RoutingIface, client *TCPRNSClient, mtu int, summary string) error {
	id := row.ID
	f, err := reticulum.NewIFAC(client.cfg.IFACNetname, client.cfg.IFACPassphrase, reticulum.DefaultIFACSize)
	if err != nil {
		cancel()
		m.setErr(id, err)
		return err
	}
	e := client.coded
	e.ifac, e.send, e.online, e.mtu = f, client.Send, client.IsOnline, mtu
	m.cfg.Coded.add(id, e)
	client.SetOnConnect(func() { m.cfg.Coded.up(id) })
	if err := client.Start(ctx); err != nil {
		cancel()
		m.cfg.Coded.remove(id)
		m.setErr(id, err)
		return err
	}
	m.mu.Lock()
	in.iface = client
	in.ri = nil
	in.coded = true
	in.running = true
	in.lastErr = ""
	in.summary = summary
	in.cancel = cancel
	m.mu.Unlock()
	log.Info().Str("iface", id).Str("type", row.Type).Str("summary", summary).Msg("ifacemgr: interface started with an access code; it carries only this node's own traffic")
	return nil
}

func (m *IfaceManager) stop(id string) {
	m.mu.Lock()
	in, ok := m.inst[id]
	if !ok || !in.running {
		m.mu.Unlock()
		return
	}
	iface, cancel, coded := in.iface, in.cancel, in.coded
	in.running = false
	in.iface = nil
	in.ri = nil
	in.coded = false
	in.cancel = nil
	m.mu.Unlock()

	if coded {
		iface.Stop()
		if cancel != nil {
			cancel()
		}
		m.cfg.Coded.remove(id)
		log.Info().Str("iface", id).Msg("ifacemgr: interface stopped")
		return
	}

	if r, ok := iface.(*RNodeInterface); ok && r.NeedsSupervisor() && m.cfg.OnRNodeUnsupervised != nil {
		m.cfg.OnRNodeUnsupervised(id)
	}
	if m.cfg.Registry != nil {
		m.cfg.Registry.Unregister(id)
	}
	if m.cfg.Sink != nil {
		m.cfg.Sink.UnregisterPacketSender(id)
	}
	iface.Stop()
	if cancel != nil {
		cancel()
	}
	log.Info().Str("iface", id).Msg("ifacemgr: interface stopped")
}

func (m *IfaceManager) setErr(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in, ok := m.inst[id]; ok {
		in.lastErr = err.Error()
	}
}

// keepTCPRNSPassphrase returns next with the stored passphrase filled in when
// next is the same network at the same address without one: the API never
// shows the passphrase, so a config read back and saved carries it empty. A
// new host, port or TLS switch needs the passphrase again, or the row could
// be pointed at a server that collects frames tagged with the code.
func keepTCPRNSPassphrase(stored, next json.RawMessage) json.RawMessage {
	var old, nw TCPRNSConfig
	if json.Unmarshal(stored, &old) != nil || json.Unmarshal(next, &nw) != nil {
		return next
	}
	if nw.IFACPassphrase != "" || old.IFACPassphrase == "" || strings.TrimSpace(nw.IFACNetname) != old.IFACNetname ||
		strings.TrimSpace(nw.Host) != old.Host || nw.port() != old.port() || nw.TLS != old.TLS {
		return next
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(next, &m) != nil {
		return next
	}
	m["ifac_passphrase"], _ = json.Marshal(old.IFACPassphrase)
	out, err := json.Marshal(m)
	if err != nil {
		return next
	}
	return out
}

// validCallsign reports whether sig is letters and digits only, which is what a
// KISS frame's leading field can carry without a separator of its own. The
// frame is "<sender> <addressee> <text>", so a callsign containing a space
// would make the first field ambiguous. Uppercase is not required: the callsign
// is stored and matched as written. [MESHSAT-1901]
func validCallsign(sig string) bool {
	if sig == "" || len(sig) > 16 {
		return false
	}
	for _, r := range sig {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-': // tactical suffixes: KJ5FQT-7
		default:
			return false
		}
	}
	return true
}
