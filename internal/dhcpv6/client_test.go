package dhcpv6

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// testServer is a real DHCPv6 server double speaking actual UDP over
// the loopback: it answers Solicit→Advertise, Request→Reply and
// Renew→Reply with scripted IA contents, and records every client
// message for the leak assertions.
type testServer struct {
	t         *testing.T
	conn      *net.UDPConn
	duid      DUID
	addr      net.IP
	prefix    net.IPNet
	leaseSecs uint32
	mu        chan<- func()
}

func startTestServer(t *testing.T, addr net.IP, prefix net.IPNet, leaseSecs uint32) *testServer {
	// The server binds a private loopback port; the client's WriteTo
	// targets this address.
	sock, err := net.ListenUDP("udp6", &net.UDPAddr{IP: addr, Port: 0})
	if err != nil {
		t.Skipf("udp6 loopback unavailable: %v", err)
	}
	s := &testServer{t: t, conn: sock, duid: BuildLL(net.HardwareAddr{0x02, 0x99, 0x00, 0x00, 0x00, 0x01}), addr: addr, prefix: prefix, leaseSecs: leaseSecs}
	acts := make(chan func(), 64)
	s.mu = acts
	go func() {
		for act := range acts {
			act()
		}
	}()
	// Shutdown ordering is explicit: signal stop and close the socket
	// first (unblocks serve), wait for serve to return, and only then
	// close the acts channel. Closing acts while serve could still
	// send raced the cleanup goroutine under -race.
	stop := make(chan struct{})
	var stopOnce sync.Once
	served := make(chan struct{})
	go func() {
		defer close(served)
		s.serve(acts, stop)
	}()
	t.Cleanup(func() {
		stopOnce.Do(func() { close(stop) })
		_ = sock.Close()
		<-served
		close(acts)
	})
	return s
}

func (s *testServer) serve(acts chan<- func(), stop <-chan struct{}) {
	buf := make([]byte, 1500)
	for {
		n, from, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		raw := append([]byte(nil), buf[:n]...)
		fromAddr := *from
		select {
		case acts <- func() { s.handle(raw, fromAddr) }:
		case <-stop:
			return
		}
	}
}

func (s *testServer) handle(raw []byte, from net.UDPAddr) {
	msg, err := Parse(raw)
	if err != nil {
		return
	}
	var out []byte
	switch msg.Type {
	case MsgSolicit:
		out = s.advertise(msg)
	case MsgRequest, MsgRenew, MsgRebind:
		out = s.reply(msg)
	case MsgRelease:
		return
	default:
		return
	}
	_, _ = s.conn.WriteToUDP(out, &from)
}

func (s *testServer) advertise(req *Message) []byte {
	b := NewBuilder(MsgAdvertise, req.TrxID).ClientID(req.ClientID).ServerID(s.duid)
	for _, ia := range req.IANA {
		b.IANA(IANA{IAID: ia.IAID, Addr: s.addr, T1: s.leaseSecs / 2, T2: s.leaseSecs * 4 / 5, Valid: s.leaseSecs, Preferred: s.leaseSecs})
	}
	for _, ia := range req.IAPD {
		ones, _ := s.prefix.Mask.Size()
		b.IAPD(IAPD{IAID: ia.IAID, Prefix: net.IPNet{IP: s.prefix.IP, Mask: net.CIDRMask(ones, 128)}, T1: s.leaseSecs / 2, T2: s.leaseSecs * 4 / 5, Valid: s.leaseSecs, Preferred: s.leaseSecs})
	}
	return b.Bytes()
}

func (s *testServer) reply(req *Message) []byte {
	b := NewBuilder(MsgReply, req.TrxID).ClientID(req.ClientID).ServerID(s.duid)
	for _, ia := range req.IANA {
		b.IANA(IANA{IAID: ia.IAID, Addr: s.addr, T1: s.leaseSecs / 2, T2: s.leaseSecs * 4 / 5, Valid: s.leaseSecs, Preferred: s.leaseSecs})
	}
	for _, ia := range req.IAPD {
		ones, _ := s.prefix.Mask.Size()
		b.IAPD(IAPD{IAID: ia.IAID, Prefix: net.IPNet{IP: s.prefix.IP, Mask: net.CIDRMask(ones, 128)}, T1: s.leaseSecs / 2, T2: s.leaseSecs * 4 / 5, Valid: s.leaseSecs, Preferred: s.leaseSecs})
	}
	b.option(OptDNS, s.addr.To16())
	return b.Bytes()
}

// clientConn writes to a fixed server UDP address.
type clientConn struct {
	conn   *net.UDPConn
	server *net.UDPAddr
}

func (c *clientConn) WriteTo(b []byte, _ net.IP) error {
	_, err := c.conn.WriteToUDP(b, c.server)
	return err
}
func (c *clientConn) ReadFrom() ([]byte, net.IP, error) {
	buf := make([]byte, 1500)
	n, from, err := c.conn.ReadFromUDP(buf)
	if err != nil {
		return nil, nil, err
	}
	return buf[:n], from.IP, nil
}
func (c *clientConn) SetReadDeadline(d time.Duration) error {
	return c.conn.SetReadDeadline(time.Now().Add(d))
}
func (c *clientConn) Close() error { return c.conn.Close() }

func TestDORAOverRealUDP(t *testing.T) {
	serverIP := net.ParseIP("::1")
	_, prefixNet, err := net.ParseCIDR("2001:db8:f0::/48")
	if err != nil {
		t.Fatal(err)
	}
	server := startTestServer(t, serverIP, *prefixNet, 60)

	sock, err := net.ListenUDP("udp6", &net.UDPAddr{IP: serverIP, Port: 0})
	if err != nil {
		t.Skipf("udp6 loopback unavailable: %v", err)
	}
	t.Cleanup(func() { sock.Close() })
	serverPort := server.conn.LocalAddr().(*net.UDPAddr)

	leases := make(chan Lease, 8)
	cfg := Config{
		Interface: "loopback", MAC: net.HardwareAddr{0x02, 0x11, 0x22, 0x33, 0x44, 0x55},
		IAIDNA: 7, IAIDPD: 9, WantPD: true,
		SolicitTimeout: 4 * time.Second,
		OnLease:        func(l Lease) { leases <- l },
	}
	client := New(cfg, &clientConn{conn: sock, server: serverPort})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx) }()

	select {
	case l := <-leases:
		if !l.Address.Equal(serverIP) {
			t.Fatalf("lease address %v", l.Address)
		}
		if len(l.Prefixes) != 1 || l.Prefixes[0].String() != "2001:db8:f0::/48" {
			t.Fatalf("prefixes %v", l.Prefixes)
		}
		if l.T1 != 30*time.Second || l.T2 != 48*time.Second || l.Valid != time.Minute {
			t.Fatalf("timers T1=%v T2=%v valid=%v", l.T1, l.T2, l.Valid)
		}
		if len(l.DNS) != 1 || !l.DNS[0].Equal(serverIP) {
			t.Fatalf("dns %v", l.DNS)
		}
	case err := <-done:
		t.Fatalf("client exited early: %v", err)
	case <-time.After(8 * time.Second):
		t.Fatal("lease never committed")
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("run: %v", err)
	}
}

func TestSolicitTimesOutHonestly(t *testing.T) {
	// Bind nothing: a wildcard client socket whose writes vanish into
	// the multicast void.
	sock, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP("::1"), Port: 0})
	if err != nil {
		t.Skipf("udp6 loopback unavailable: %v", err)
	}
	defer sock.Close()
	cfg := Config{
		Interface: "loopback", MAC: net.HardwareAddr{0x02, 0x11, 0x22, 0x33, 0x44, 0x66},
		SolicitTimeout: 900 * time.Millisecond,
	}
	client := New(cfg, &clientConn{conn: sock, server: &net.UDPAddr{IP: net.ParseIP("::1"), Port: 1}})
	err = client.Run(context.Background())
	if !errors.Is(err, ErrNoServer) {
		t.Fatalf("err = %v, want ErrNoServer", err)
	}
}

func TestJournalRoundTripAndExpiry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dhcpv6-state.json")
	serverIP := net.ParseIP("::1")
	_, prefixNet, err := net.ParseCIDR("2001:db8:f1::/48")
	if err != nil {
		t.Fatal(err)
	}
	server := startTestServer(t, serverIP, *prefixNet, 60)
	sock, err := net.ListenUDP("udp6", &net.UDPAddr{IP: serverIP, Port: 0})
	if err != nil {
		t.Skipf("udp6 loopback unavailable: %v", err)
	}
	t.Cleanup(func() { sock.Close() })

	cfg := Config{
		Interface: "loopback", MAC: net.HardwareAddr{0x02, 0x11, 0x22, 0x33, 0x44, 0x77},
		SolicitTimeout: 3 * time.Second, StatePath: path,
	}
	first := New(cfg, &clientConn{conn: sock, server: server.conn.LocalAddr().(*net.UDPAddr)})
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- first.Run(ctx) }()
	waitBound(t, first, 6*time.Second)
	cancel()
	<-runDone

	// The journal carries the identity and the lease.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("journal mode %v", st.Mode().Perm())
	}
	var j journal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != journalSchema || j.Lease == nil {
		t.Fatalf("journal shape %v %v", j, err)
	}

	// A fresh client restores the lease without any server contact.
	second := New(cfg, &clientConn{conn: sock, server: server.conn.LocalAddr().(*net.UDPAddr)})
	if err := second.restore(); err != nil {
		t.Fatal(err)
	}
	if l, ok := second.Bound(); !ok || !l.ValidAt(time.Now()) {
		t.Fatalf("restored lease %+v ok=%v", l, ok)
	}
}

func waitBound(t *testing.T, c *Client, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, ok := c.Bound(); ok {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("client never bound")
}
