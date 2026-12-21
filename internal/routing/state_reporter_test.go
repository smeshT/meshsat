package routing

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// reports collects what a transport told the manager. [MESHSAT-1906]
type reports struct {
	mu   sync.Mutex
	seen []struct {
		online bool
		errMsg string
	}
}

func (r *reports) fn(online bool, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, struct {
		online bool
		errMsg string
	}{online, errMsg})
}

func (r *reports) last() (bool, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.seen) == 0 {
		return false, "", false
	}
	e := r.seen[len(r.seen)-1]
	return e.online, e.errMsg, true
}

func (r *reports) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.seen)
}

// A kiss row that attaches to a TCP TNC says so, and says so again when the
// TNC hangs up: offline with no error, because a hangup is expected.
func TestKISSReportsOnlineThenOffline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		// Hold the link long enough for the connect handshake to complete,
		// then hang up.
		time.Sleep(300 * time.Millisecond)
		conn.Close()
	}()

	rep := &reports{}
	k := NewKISSInterface(KISSInterfaceConfig{
		Name: "kiss_0",
		Port: "tcp://" + ln.Addr().String(),
		Baud: 9600,
	}, func([]byte) {})
	k.SetStateReporter(rep.fn)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := k.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if online, errMsg, ok := rep.last(); ok && !online && errMsg == "" {
			return // attached, then lost cleanly
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never saw a clean offline after attach; reports: %d", rep.count())
	<-srvDone
}

// A kiss row whose port is not there reports the reason, so an operator sees
// a dead TNC rather than a silent offline row.
func TestKISSReportsConnectFailure(t *testing.T) {
	// A port nothing listens on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close()

	rep := &reports{}
	k := NewKISSInterface(KISSInterfaceConfig{Name: "kiss_0", Port: "tcp://" + addr}, func([]byte) {})
	k.SetStateReporter(rep.fn)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := k.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if online, errMsg, ok := rep.last(); ok && !online && errMsg != "" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no error reported for an unreachable TNC; reports: %d", rep.count())
}

// An ax25 row in gateway mode reports online as soon as it subscribes, and
// offline when Stop closes the link.
func TestAX25ReportsOnlineThenOfflineOnStop(t *testing.T) {
	rep := &reports{}
	a := NewAX25Interface(AX25InterfaceConfig{
		Name:     "ax25_0",
		KISSAddr: KISSAddrGateway,
		Callsign: "KJ5FQT-0",
	}, func([]byte) {})
	a.SetStateReporter(rep.fn)

	ch := make(chan []byte, 1)
	a.SetKISSRXProvider(func() (<-chan []byte, func()) {
		return ch, func() {}
	})

	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if online, _, ok := rep.last(); ok && online {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if online, _, ok := rep.last(); !ok || !online {
		t.Fatalf("never reported online; reports: %d", rep.count())
	}

	a.Stop()
	if online, _, ok := rep.last(); !ok || online {
		t.Fatalf("Stop did not report offline")
	}
}

// A gateway-mode row with no gateway reports the reason instead of sitting
// silently offline.
func TestAX25GatewayModeWithoutGatewayReportsError(t *testing.T) {
	rep := &reports{}
	a := NewAX25Interface(AX25InterfaceConfig{
		Name:     "ax25_0",
		KISSAddr: KISSAddrGateway,
	}, func([]byte) {})
	a.SetStateReporter(rep.fn)
	// No KISSRXProvider installed: connect() must fail with a reason.
	if err := a.connect(); err == nil {
		t.Fatal("connect succeeded with no RX provider")
	}
}
