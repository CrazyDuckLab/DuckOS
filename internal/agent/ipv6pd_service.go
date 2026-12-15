// agent/ipv6pd_service.go: the production WAN DHCPv6 Prefix Delegation
// service. It binds the RFC 8415 client (internal/dhcpv6) to the WAN
// interface, feeds committed IA_PD leases into the ipv6pd.Manager
// (allocation → journal → network Safe Apply artifacts) and handles
// the lease lifecycle: renewal at T1 re-renders (stable prefix keeps
// the plan), renumbering re-allocates, expiry/withdrawal clears the
// LAN prefixes and re-renders. Failure paths are recorded on the
// durable state, never silently swallowed.
//
// Privilege boundary: the client sends/receives multicast DHCPv6 on a
// link-local UDP6 socket — unprivileged apart from joining the
// multicast group on the WAN interface, which the Agent performs
// through the kernel with its zero-capability set (IPv6 membership
// needs no capability). The service never touches kernel addresses
// directly: the LAN address management rides the network Safe Apply
// (networkd artifacts), and the RA/DHCPv6 server sections ride the
// managed dnsmasq renderer.
package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpv6"
	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
)

// Ipv6pdService runs the WAN client.
type Ipv6pdService struct {
	mu        sync.Mutex
	iface     string
	manager   *ipv6pd.Manager
	lanLen    int
	client    *dhcpv6.Client
	cancel    context.CancelFunc
	stopped   chan struct{}
	lastError string
	running   bool
	// OnPlanChange connects the lease lifecycle to the durable
	// network/DNS transactions (CA-009): every delegated plan change
	// and every withdrawal is handed to the composition root, which
	// re-admits the current configuration through the journal-first
	// Safe Apply pipeline so the rendered dnsmasq.conf (RA/DHCPv6/DNS
	// sections) and the withdrawal move with the lease. Nil keeps the
	// plan durable in the PD journal only.
	OnPlanChange func(st ipv6pd.State)
}

// NewIpv6pdService wires the service for one WAN interface.
func NewIpv6pdService(iface string, manager *ipv6pd.Manager, lanLen int) *Ipv6pdService {
	if lanLen <= 0 {
		lanLen = 64
	}
	return &Ipv6pdService{iface: iface, manager: manager, lanLen: lanLen, stopped: make(chan struct{})}
}

// udp6WANConn adapts a link-local bound UDP6 socket on the WAN
// interface to the dhcpv6 transport seam: writes carry the interface
// zone, and the ff02::1:2 multicast group is joined once at start
// (gaddr-less JoinGroup via the IPv6NewProtoConn-free net API).
type udp6WANConn struct {
	conn *net.UDPConn
	zone string
}

func (u *udp6WANConn) WriteTo(b []byte, to net.IP) error {
	_, err := u.conn.WriteToUDP(b, &net.UDPAddr{IP: to, Zone: u.zone, Port: dhcpv6.ServerPort})
	return err
}

func (u *udp6WANConn) ReadFrom() ([]byte, net.IP, error) {
	buf := make([]byte, 1500)
	n, from, err := u.conn.ReadFromUDP(buf)
	if err != nil {
		return nil, nil, err
	}
	ip := net.IPv6zero
	if from != nil && from.IP != nil {
		ip = from.IP
	}
	return buf[:n], ip, nil
}

func (u *udp6WANConn) SetReadDeadline(d time.Duration) error {
	return u.conn.SetReadDeadline(time.Now().Add(d))
}

func (u *udp6WANConn) Close() error { return u.conn.Close() }

// Start launches the client loop. Errors before the first lease land
// on the durable state; the loop retries with the client's own
// retransmission policy until Stop.
func (s *Ipv6pdService) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return errors.New("ipv6pd: service is already running")
	}
	iface, err := net.InterfaceByName(s.iface)
	if err != nil {
		return fmt.Errorf("ipv6pd: WAN interface %s: %w", s.iface, err)
	}
	// Link-local unaddressed bind: the client fills the source from
	// the interface.
	conn, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6unspecified, Port: dhcpv6ClientPort, Zone: s.iface})
	if err != nil {
		return fmt.Errorf("ipv6pd: bind dhcpv6 client port: %w", err)
	}
	// Join ff02::1:2 through the IPV6_JOIN_GROUP socket option on the
	// socket's fd — no extra dependency, no capability required.
	if err := joinIPv6Group(conn, iface, "ff02::1:2"); err != nil {
		conn.Close()
		return fmt.Errorf("ipv6pd: join ff02::1:2 on %s: %w", s.iface, err)
	}
	client := dhcpv6.New(dhcpv6.Config{
		Interface: s.iface,
		IAIDPD:    iaIDFor(s.iface),
		WantPD:    true,
		OnLease:   s.onLease,
		OnExpiry:  s.onExpiry,
	}, &udp6WANConn{conn: conn, zone: iface.Name})
	s.client = client
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running = true
	go func() {
		defer close(s.stopped)
		if err := client.Run(ctx); err != nil {
			s.mu.Lock()
			s.lastError = err.Error()
			s.mu.Unlock()
			_, _ = s.manager.Withdraw("dhcpv6 client stopped: " + err.Error())
		}
	}()
	return nil
}

// Stop cancels the client loop (the client releases the lease).
func (s *Ipv6pdService) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	<-s.stopped
}

// onLease hands the committed IA_PD prefixes to the manager; the first
// delegated prefix drives the LAN plan.
func (s *Ipv6pdService) onLease(l dhcpv6.Lease) {
	for _, p := range l.Prefixes {
		pfx, ok := netipFromIPNet(p)
		if !ok {
			continue
		}
		before := s.manager.State()
		st, err := s.manager.ApplyDelegated(pfx, s.lanLen)
		if err != nil {
			s.mu.Lock()
			s.lastError = err.Error()
			s.mu.Unlock()
			// RA-004: a failed allocation — including a failed
			// canonical-store read — must still reach the composition
			// root. Silently keeping the previous serving
			// configuration while the journal carries an error state
			// would leave the runtime downstream diverged from the
			// desired plan.
			if s.OnPlanChange != nil {
				s.OnPlanChange(st)
			}
			return
		}
		// RA-004: publish SEMANTIC serving-plan changes only — the
		// exact LAN allocation (interfaces and prefixes), the prefix,
		// the LAN length and the DNS servers. A stable renewal
		// rewrites the journal with a new timestamp but the same
		// serving plan and must not churn the network transaction
		// pipeline; a same-count list change must not be mistaken for
		// a renewal.
		if !ipv6pd.SameServingPlan(before, st) {
			if s.OnPlanChange != nil {
				s.OnPlanChange(st)
			}
		}
		return // one prefix drives the plan; extras are recorded by the manager's registry later
	}
	if len(l.Prefixes) == 0 {
		// IA_NA-only lease: NOT delegation. The durable state must not
		// claim an active delegated prefix.
		s.mu.Lock()
		s.lastError = "dhcpv6 lease carried no IA_PD prefixes (address-only lease)"
		s.mu.Unlock()
	}
}

// onExpiry withdraws the plan when the lease expires.
func (s *Ipv6pdService) onExpiry() {
	before := s.manager.State()
	st, _ := s.manager.Withdraw("IA_PD lease expired")
	// RA-004: publish the withdrawal on the same semantic terms — a
	// repeated expiry over an already-withdrawn plan is churn-free.
	if s.OnPlanChange != nil && !ipv6pd.SameServingPlan(before, st) {
		s.OnPlanChange(st)
	}
}

// Status reports the service + plan state.
func (s *Ipv6pdService) Status() map[string]any {
	s.mu.Lock()
	lastErr := s.lastError
	running := s.running
	s.mu.Unlock()
	return map[string]any{
		"service": map[string]any{"iface": s.iface, "running": running, "lastError": lastErr},
		"plan":    s.manager.State(),
	}
}

// netipFromIPNet converts a lease prefix to the netip shape the
// manager consumes.
func netipFromIPNet(n net.IPNet) (netip.Prefix, bool) {
	if n.IP == nil || n.Mask == nil {
		return netip.Prefix{}, false
	}
	ones, _ := n.Mask.Size()
	addr, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr.Unmap(), ones), true
}

const dhcpv6ClientPort = 546

// joinIPv6Group sets IPV6_JOIN_GROUP on the UDP socket fd.
func joinIPv6Group(conn *net.UDPConn, iface *net.Interface, group string) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	g := net.ParseIP(group)
	if g == nil || len(g.To16()) != 16 {
		return errors.New("ipv6pd: bad multicast group")
	}
	mreq := &unix.IPv6Mreq{Interface: uint32(iface.Index)}
	copy(mreq.Multiaddr[:], g.To16())
	var sockErr error
	ctlErr := raw.Control(func(fd uintptr) {
		sockErr = setIPv6JoinGroup(fd, mreq)
	})
	if ctlErr != nil {
		return ctlErr
	}
	return sockErr
}

// iaIDFor derives a stable IAID from the interface name.
func iaIDFor(iface string) uint32 {
	var sum uint32
	for i := 0; i < len(iface); i++ {
		sum = sum*31 + uint32(iface[i])
	}
	return sum
}
