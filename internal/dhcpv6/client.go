// dhcpv6/client.go: the client state machine. One Client drives one
// upstream interface: Solicit→Advertise→Request→Reply, renewal at T1
// (unicast), rebind at T2 (multicast), expiry at the valid lifetime,
// and a Release on shutdown. A committed lease is handed to OnLease;
// every prefix or address change after that is renumbering and is
// reported through OnLease again so callers can converge downstream
// assignments. The lease journal is persisted atomically so a restart
// resumes with its previous identity and timers.
package dhcpv6

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

// Config bounds one client.
type Config struct {
	// Interface is the upstream interface name (diagnostics only).
	Interface string
	// MAC derives the DUID-LL; a persisted journal wins over it.
	MAC net.HardwareAddr
	// IAIDNA / IAIDPD are the identity-association ids.
	IAIDNA uint32
	IAIDPD uint32
	// WantPD requests prefix delegation alongside the address.
	WantPD bool
	// SolicitTimeout caps the whole Solicit phase (retransmits
	// included). Zero means 10s.
	SolicitTimeout time.Duration
	// StatePath persists the lease journal (empty disables).
	StatePath string
	// OnLease fires on every committed lease (including renumbering).
	// It must not block.
	OnLease func(Lease)
	// OnExpiry fires when a lease expires without renewal.
	OnExpiry func()
}

// PacketConn is the transport seam. The production conn is a UDP6
// socket bound to the upstream interface; tests run real exchanges
// over loopback.
type PacketConn interface {
	WriteTo(b []byte, to net.IP) error
	// ReadFrom blocks for one inbound datagram.
	ReadFrom() ([]byte, net.IP, error)
	// SetReadDeadline bounds the next ReadFrom; a deadline expiry is
	// reported as os.ErrDeadlineExceeded.
	SetReadDeadline(d time.Duration) error
	Close() error
}

// Client is one DHCPv6 client state machine.
type Client struct {
	cfg    Config
	conn   PacketConn
	duid   DUID
	trxID  [3]byte
	readMu sync.Mutex

	mu       sync.Mutex
	lease    Lease
	hasLease bool
}

// New wires a client over the given transport.
func New(cfg Config, conn PacketConn) *Client {
	if cfg.SolicitTimeout <= 0 {
		cfg.SolicitTimeout = 10 * time.Second
	}
	return &Client{cfg: cfg, conn: conn}
}

// ErrNoServer is returned when no server answered within the bound.
var ErrNoServer = errors.New("dhcpv6: no server answered the Solicit phase")

// ErrRefused is returned when the server explicitly refused
// (NoAddrsAvail or a non-success status in the Reply to a Request).
var ErrRefused = errors.New("dhcpv6: the server refused the exchange")

// Bound returns the current lease, if any.
func (c *Client) Bound() (Lease, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lease, c.hasLease
}

// Run performs the initial exchange and then serves the renewal
// timers until ctx is cancelled. It returns the first error of the
// initial exchange; timer failures surface through OnExpiry and a
// fresh Solicit.
func (c *Client) Run(ctx context.Context) error {
	if err := c.restore(); err != nil {
		return err
	}
	if !c.hasLease {
		if err := c.exchange(ctx, false); err != nil {
			return err
		}
	}
	return c.serveTimers(ctx)
}

// exchange drives Solicit→Advertise→Request→Reply once.
func (c *Client) exchange(ctx context.Context, rebind bool) error {
	deadline := time.Now().Add(c.cfg.SolicitTimeout)
	attempt := time.Duration(0)

	var advertise *Message
	var advertiseFrom net.IP
	for advertise == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt == 0 {
			c.nextTrx()
		}
		c.nextTrx()
		solicit := c.buildSolicit()
		to := AllDHCPRelayAgentsAndServers
		if rebind {
			// Rebind reuses the Solicit shape against the multicast
			// address with the committed IA values.
			solicit = c.buildRenew(true)
		}
		if err := c.conn.WriteTo(solicit, to); err != nil {
			return fmt.Errorf("dhcpv6: send failed: %w", err)
		}
		wait := time.Second << attempt
		if wait > 8*time.Second {
			wait = 8 * time.Second
		}
		msg, from, err := c.await(ctx, deadline, wait, c.isForMe(nil, MsgAdvertise))
		if err != nil && !errors.Is(err, errTimeout) {
			return err
		}
		if msg != nil {
			advertise, advertiseFrom = msg, from
		} else {
			attempt++
			if time.Now().After(deadline) {
				return ErrNoServer
			}
		}
	}
	if advertise.Status != StatusSuccess {
		return ErrRefused
	}
	// Request the offered association from the offering server.
	c.nextTrx()
	request := c.buildRequest(advertise)
	if err := c.conn.WriteTo(request, advertiseFrom); err != nil {
		return fmt.Errorf("dhcpv6: send failed: %w", err)
	}
	msg, _, err := c.await(ctx, time.Now().Add(c.cfg.SolicitTimeout), c.cfg.SolicitTimeout, c.isForMe(advertise.ServerID, MsgReply))
	if err != nil {
		return err
	}
	if msg.Status != StatusSuccess {
		return ErrRefused
	}
	return c.commit(msg)
}

var errTimeout = errors.New("dhcpv6: receive timeout")

// await reads datagrams until a message passes want or the window
// closes.
func (c *Client) await(ctx context.Context, hard time.Time, window time.Duration, want func(*Message) bool) (*Message, net.IP, error) {
	// The conn is shared with the renewal goroutine; reads race there
	// in production. V1 serializes everything on c.readMu.
	c.readMu.Lock()
	defer c.readMu.Unlock()
	until := time.Now().Add(window)
	if until.After(hard) {
		until = hard
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		remaining := time.Until(until)
		if remaining <= 0 {
			return nil, nil, errTimeout
		}
		if dl, ok := ctx.Deadline(); ok && dl.Before(until) {
			remaining = time.Until(dl)
		}
		c.conn.SetReadDeadline(remaining)
		raw, from, err := c.conn.ReadFrom()
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return nil, nil, errTimeout
			}
			return nil, nil, fmt.Errorf("dhcpv6: read failed: %w", err)
		}
		msg, perr := Parse(raw)
		if perr != nil || !want(msg) {
			continue
		}
		return msg, from, nil
	}
}

func (c *Client) isForMe(server DUID, msgType byte) func(*Message) bool {
	return func(m *Message) bool {
		if m.Type != msgType {
			return false
		}
		if m.TrxID != c.trxID {
			return false
		}
		if len(server) > 0 && !bytes.Equal(m.ServerID, server) {
			return false
		}
		return bytes.Equal(m.ClientID, c.duid)
	}
}

func (c *Client) nextTrx() {
	c.trxID[0] = byte(1) // deterministic V1 ids: journal-friendly
	c.trxID[1] = byte(time.Now().UnixNano() >> 8)
	c.trxID[2] = byte(time.Now().UnixNano() >> 16)
}

// buildSolicit composes the Solicit with both identity associations.
func (c *Client) buildSolicit() []byte {
	b := NewBuilder(MsgSolicit, c.trxID).ClientID(c.duid).IANA(IANA{IAID: c.cfg.IAIDNA})
	if c.cfg.WantPD {
		b.IAPD(IAPD{IAID: c.cfg.IAIDPD})
	}
	return b.Bytes()
}

// buildRenew composes Renew (multicast when rebind) or Rebind from
// the committed lease.
func (c *Client) buildRenew(rebind bool) []byte {
	msgType := byte(MsgRenew)
	b := NewBuilder(msgType, c.trxID).ClientID(c.duid)
	if !rebind {
		b.ServerID(c.lease.ServerID)
	}
	c.appendIAs(b)
	return b.Bytes()
}

func (c *Client) appendIAs(b *Builder) {
	if c.lease.Address != nil {
		b.IANA(IANA{IAID: c.lease.IAID, Addr: c.lease.Address})
	}
	for _, p := range c.lease.Prefixes {
		ones, _ := p.Mask.Size()
		b.IAPD(IAPD{IAID: c.cfg.IAIDPD, Prefix: net.IPNet{IP: p.IP, Mask: net.CIDRMask(ones, 128)}})
	}
}

// buildRequest composes the Request mirroring the Advertise offer.
func (c *Client) buildRequest(adv *Message) []byte {
	b := NewBuilder(MsgRequest, c.trxID).ClientID(c.duid).ServerID(adv.ServerID)
	for _, ia := range adv.IANA {
		b.IANA(IANA{IAID: ia.IAID})
	}
	for _, ia := range adv.IAPD {
		b.IAPD(IAPD{IAID: ia.IAID})
	}
	return b.Bytes()
}

// commit turns a Reply into the durable lease and reports it.
func (c *Client) commit(reply *Message) error {
	now := time.Now()
	l := Lease{BoundAt: now, TrxID: c.trxID, ServerID: reply.ServerID, DNS: reply.DNS, DomainList: reply.DomainList}
	for _, ia := range reply.IANA {
		if ia.Addr == nil {
			continue
		}
		l.IAID = ia.IAID
		l.Address = ia.Addr
		l.Valid = secs(ia.Valid)
		l.Preferred = secs(ia.Preferred)
		l.T1 = secs(ia.T1)
		l.T2 = secs(ia.T2)
		break
	}
	for _, ia := range reply.IAPD {
		if ia.Prefix.IP == nil {
			continue
		}
		l.Prefixes = append(l.Prefixes, ia.Prefix)
		if l.Valid == 0 {
			l.Valid = secs(ia.Valid)
			l.Preferred = secs(ia.Preferred)
			l.T1 = secs(ia.T1)
			l.T2 = secs(ia.T2)
		}
	}
	// RFC 8415 defaults when the server sent zero timers.
	if l.Valid == 0 {
		l.Valid = 2 * time.Hour
	}
	if l.T1 <= 0 {
		l.T1 = l.Valid / 2
	}
	if l.T2 <= 0 {
		l.T2 = l.Valid * 4 / 5
	}
	l.PreferredEnd = now.Add(l.Preferred)

	c.mu.Lock()
	c.lease, c.hasLease = l, true
	c.mu.Unlock()
	if err := c.persist(); err != nil {
		return err
	}
	if c.cfg.OnLease != nil {
		c.cfg.OnLease(l)
	}
	return nil
}

func secs(s uint32) time.Duration { return time.Duration(s) * time.Second }

func sameLease(a, b Lease) bool {
	if !a.Address.Equal(b.Address) || len(a.Prefixes) != len(b.Prefixes) {
		return false
	}
	for i := range a.Prefixes {
		if a.Prefixes[i].String() != b.Prefixes[i].String() {
			return false
		}
	}
	return true
}

// serveTimers runs renewal/rebind/expiry until ctx ends.
func (c *Client) serveTimers(ctx context.Context) error {
	for {
		c.mu.Lock()
		l := c.lease
		has := c.hasLease
		c.mu.Unlock()
		if !has {
			return nil
		}
		now := time.Now()
		switch {
		case !l.ValidAt(now):
			c.expire()
			// Fresh Solicit after expiry.
			if err := c.exchange(ctx, false); err != nil {
				return err
			}
		case now.After(l.BoundAt.Add(l.T2)):
			if err := c.exchange(ctx, true); err != nil {
				return err
			}
		case now.After(l.BoundAt.Add(l.T1)):
			if err := c.renewOnce(ctx); err != nil {
				return err
			}
		default:
			delay := l.BoundAt.Add(l.T1).Sub(now)
			if delay > time.Second {
				// Wake at most once per second so tests with short
				// timers stay responsive.
				delay = time.Second
			}
			if delay < 20*time.Millisecond {
				delay = 20 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
		}
	}
}

// renewOnce renews against the known server; a failure falls through
// to the rebind branch on the next loop iteration.
func (c *Client) renewOnce(ctx context.Context) error {
	c.mu.Lock()
	server := append(DUID(nil), c.lease.ServerID...)
	c.mu.Unlock()
	c.nextTrx()
	renew := c.buildRenew(false)
	if err := c.conn.WriteTo(renew, AllDHCPRelayAgentsAndServers); err != nil {
		return fmt.Errorf("dhcpv6: send failed: %w", err)
	}
	msg, _, err := c.await(ctx, time.Now().Add(c.cfg.SolicitTimeout), c.cfg.SolicitTimeout, c.isForMe(server, MsgReply))
	if err != nil {
		return nil // rebind takes over at T2
	}
	if msg.Status != StatusSuccess {
		return nil
	}
	return c.commit(msg)
}

// Release informs the server and drops the lease.
func (c *Client) Release(ctx context.Context) {
	c.mu.Lock()
	has := c.hasLease
	server := append(DUID(nil), c.lease.ServerID...)
	c.mu.Unlock()
	if !has {
		return
	}
	c.nextTrx()
	b := NewBuilder(MsgRelease, c.trxID).ClientID(c.duid).ServerID(server)
	c.mu.Lock()
	c.appendIAs(b)
	c.mu.Unlock()
	_ = c.conn.WriteTo(b.Bytes(), AllDHCPRelayAgentsAndServers)
	c.expire()
}

func (c *Client) expire() {
	c.mu.Lock()
	c.hasLease = false
	c.lease = Lease{}
	c.mu.Unlock()
	_ = c.persist()
	if c.cfg.OnExpiry != nil {
		c.cfg.OnExpiry()
	}
}

// Close releases the transport.
func (c *Client) Close() error { return c.conn.Close() }
