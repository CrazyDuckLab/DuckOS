// Package dhcpv6 implements the client-side DHCPv6 / Prefix Delegation
// core (RFC 8415): wire codec, the Solicit→Advertise→Request→Reply
// exchange, T1/T2 renewal, rebind, lifetime expiry and renumbering.
// The package is transport-agnostic: the runtime plugs a PacketConn
// bound to the upstream interface; tests run real UDP exchanges.
//
// Secrets rule: DHCPv6 carries no shared secrets in V1 — everything
// on the wire is identity + lease data, and the lease journal is
// persisted 0600 in the agent state directory.
package dhcpv6

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

// Message types (RFC 8415 §7.3).
const (
	MsgSolicit   = 1
	MsgAdvertise = 2
	MsgRequest   = 3
	MsgRenew     = 5
	MsgRebind    = 6
	MsgReply     = 7
	MsgRelease   = 8
)

// Option codes (RFC 8415 §7.4 + RFC 3646/3898).
const (
	OptClientID    = 1
	OptServerID    = 2
	OptIANA        = 3
	OptIAAddr      = 5
	OptElapsed     = 8
	OptStatus      = 13
	OptRapidCommit = 14
	OptDNS         = 23
	OptDomainList  = 24
	OptIAPD        = 25
	OptIAPrefix    = 26
)

// Status codes (RFC 8415 §7.5).
const (
	StatusSuccess      = 0
	StatusNoAddrsAvail = 2
)

// AllDHCPRelayAgentsAndServers is the site-local multicast address
// every Solicit/Rebind/Release targets (ff02::1:2).
var AllDHCPRelayAgentsAndServers = net.ParseIP("ff02::1:2")

// ClientPort and ServerPort are the fixed DHCPv6 UDP ports.
const (
	ClientPort = 546
	ServerPort = 547
)

// DUID is the client identifier. V1 uses DUID-LL (type 3) derived
// from the upstream interface MAC, stable across restarts.
type DUID []byte

// BuildLL composes a DUID-LL for the given hardware address.
func BuildLL(mac net.HardwareAddr) DUID {
	duid := make(DUID, 2+2+2+len(mac))
	binary.BigEndian.PutUint16(duid[0:], 3) // DUID-LL
	binary.BigEndian.PutUint16(duid[2:], 1) // hardware type ethernet
	binary.BigEndian.PutUint16(duid[4:], uint16(len(mac)))
	copy(duid[6:], mac)
	return duid
}

// Message is one decoded DHCPv6 message.
type Message struct {
	Type       byte
	TrxID      [3]byte
	ClientID   DUID
	ServerID   DUID
	IANA       []IANA
	IAPD       []IAPD
	DNS        []net.IP
	DomainList []string
	Status     uint16
	StatusMsg  string
	Preference int
}

// IANA is an Identity Association for Non-temporary Addresses.
type IANA struct {
	IAID      uint32
	T1        uint32 // seconds
	T2        uint32 // seconds
	Addr      net.IP
	Valid     uint32 // seconds
	Preferred uint32 // seconds
}

// IAPD is an Identity Association for Prefix Delegation.
type IAPD struct {
	IAID      uint32
	T1        uint32
	T2        uint32
	Prefix    net.IPNet
	Valid     uint32
	Preferred uint32
}

var errTruncated = errors.New("dhcpv6: packet is truncated")

// Parse decodes a DHCPv6 UDP payload. Unknown options are skipped —
// the client never refuses a Reply over an option it does not own.
func Parse(b []byte) (*Message, error) {
	if len(b) < 4 {
		return nil, errTruncated
	}
	m := &Message{Type: b[0], Status: StatusSuccess}
	copy(m.TrxID[:], b[1:4])
	for pos := 4; pos+4 <= len(b); {
		code := binary.BigEndian.Uint16(b[pos:])
		size := int(binary.BigEndian.Uint16(b[pos+2:]))
		pos += 4
		if size < 0 || pos+size > len(b) {
			return nil, errTruncated
		}
		body := b[pos : pos+size]
		pos += size
		if err := m.decodeOption(code, body); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Message) decodeOption(code uint16, body []byte) error {
	switch code {
	case OptClientID:
		m.ClientID = DUID(append([]byte(nil), body...))
	case OptServerID:
		m.ServerID = DUID(append([]byte(nil), body...))
	case OptDNS:
		for i := 0; i+16 <= len(body); i += 16 {
			m.DNS = append(m.DNS, net.IP(append([]byte(nil), body[i:i+16]...)))
		}
	case OptDomainList:
		for _, s := range splitLabels(body) {
			m.DomainList = append(m.DomainList, s)
		}
	case OptStatus:
		if len(body) < 2 {
			return errTruncated
		}
		m.Status = binary.BigEndian.Uint16(body)
		m.StatusMsg = string(body[2:])
	case OptIANA:
		ia, err := decodeIANA(body)
		if err != nil {
			return err
		}
		m.IANA = append(m.IANA, ia)
	case OptIAPD:
		ia, err := decodeIAPD(body)
		if err != nil {
			return err
		}
		m.IAPD = append(m.IAPD, ia)
	}
	return nil
}

func decodeIANA(body []byte) (IANA, error) {
	if len(body) < 12 {
		return IANA{}, errTruncated
	}
	ia := IANA{
		IAID: binary.BigEndian.Uint32(body),
		T1:   binary.BigEndian.Uint32(body[4:]),
		T2:   binary.BigEndian.Uint32(body[8:]),
	}
	for pos := 12; pos+4 <= len(body); {
		code := binary.BigEndian.Uint16(body[pos:])
		size := int(binary.BigEndian.Uint16(body[pos+2:]))
		pos += 4
		if size < 0 || pos+size > len(body) {
			return ia, errTruncated
		}
		if code == OptIAAddr && size >= 24 {
			ia.Addr = net.IP(append([]byte(nil), body[pos:pos+16]...))
			ia.Preferred = binary.BigEndian.Uint32(body[pos+16:])
			ia.Valid = binary.BigEndian.Uint32(body[pos+20:])
		}
		pos += size
	}
	return ia, nil
}

func decodeIAPD(body []byte) (IAPD, error) {
	if len(body) < 12 {
		return IAPD{}, errTruncated
	}
	ia := IAPD{
		IAID: binary.BigEndian.Uint32(body),
		T1:   binary.BigEndian.Uint32(body[4:]),
		T2:   binary.BigEndian.Uint32(body[8:]),
	}
	for pos := 12; pos+4 <= len(body); {
		code := binary.BigEndian.Uint16(body[pos:])
		size := int(binary.BigEndian.Uint16(body[pos+2:]))
		pos += 4
		if size < 0 || pos+size > len(body) {
			return ia, errTruncated
		}
		if code == OptIAPrefix && size >= 17 {
			prefixLen := int(body[pos])
			prefix := net.IP(append([]byte(nil), body[pos+1:pos+17]...))
			ia.Preferred = binary.BigEndian.Uint32(body[pos+17:])
			ia.Valid = binary.BigEndian.Uint32(body[pos+21:])
			ia.Prefix = net.IPNet{IP: prefix.Mask(net.CIDRMask(prefixLen, 128)), Mask: net.CIDRMask(prefixLen, 128)}
		}
		pos += size
	}
	return ia, nil
}

// splitLabels decodes the RFC 1035 label sequence used by
// OPTION_DOMAIN_LIST.
func splitLabels(body []byte) []string {
	out := []string{}
	for pos := 0; pos < len(body); {
		n := int(body[pos])
		pos++
		if n == 0 {
			break
		}
		if pos+n > len(body) {
			break
		}
		out = append(out, string(body[pos:pos+n]))
		pos += n
	}
	return out
}

// Builder composes client messages option by option.
type Builder struct {
	buf []byte
}

// NewBuilder starts a message of the given type and transaction id.
func NewBuilder(msgType byte, trxID [3]byte) *Builder {
	b := &Builder{buf: make([]byte, 0, 256)}
	b.buf = append(b.buf, msgType)
	b.buf = append(b.buf, trxID[:]...)
	return b
}

func (b *Builder) option(code uint16, body []byte) {
	var hdr [4]byte
	binary.BigEndian.PutUint16(hdr[0:], code)
	binary.BigEndian.PutUint16(hdr[2:], uint16(len(body)))
	b.buf = append(b.buf, hdr[:]...)
	b.buf = append(b.buf, body...)
}

// ClientID appends OPTION_CLIENTID.
func (b *Builder) ClientID(d DUID) *Builder { b.option(OptClientID, d); return b }

// ServerID appends OPTION_SERVERID.
func (b *Builder) ServerID(d DUID) *Builder { b.option(OptServerID, d); return b }

// RapidCommit appends the zero-length rapid-commit option.
func (b *Builder) RapidCommit() *Builder { b.option(OptRapidCommit, nil); return b }

// IANA appends an IA_NA with (optionally) one IA address. IAAddr is
// an embedded option: its own 4-byte header precedes the canonical
// 24 bytes (address, preferred, valid — RFC 8415 §21.5).
func (b *Builder) IANA(ia IANA) *Builder {
	body := make([]byte, 12)
	binary.BigEndian.PutUint32(body[0:], ia.IAID)
	binary.BigEndian.PutUint32(body[4:], ia.T1)
	binary.BigEndian.PutUint32(body[8:], ia.T2)
	if ia.Addr != nil {
		addr := make([]byte, 24)
		copy(addr[0:16], ia.Addr.To16())
		binary.BigEndian.PutUint32(addr[16:], ia.Preferred)
		binary.BigEndian.PutUint32(addr[20:], ia.Valid)
		body = b.embed(body, OptIAAddr, addr)
	}
	b.option(OptIANA, body)
	return b
}

// IAPD appends an IA_PD with (optionally) one prefix. IAPrefix is an
// embedded option: 4-byte header + 25 bytes (plen, prefix, preferred,
// valid — RFC 8415 §21.22).
func (b *Builder) IAPD(ia IAPD) *Builder {
	body := make([]byte, 12)
	binary.BigEndian.PutUint32(body[0:], ia.IAID)
	binary.BigEndian.PutUint32(body[4:], ia.T1)
	binary.BigEndian.PutUint32(body[8:], ia.T2)
	ones, _ := ia.Prefix.Mask.Size()
	if ia.Prefix.IP != nil && ones >= 0 {
		pref := make([]byte, 25)
		pref[0] = byte(ones)
		copy(pref[1:17], ia.Prefix.IP.To16())
		binary.BigEndian.PutUint32(pref[17:], ia.Preferred)
		binary.BigEndian.PutUint32(pref[21:], ia.Valid)
		body = b.embed(body, OptIAPrefix, pref)
	}
	b.option(OptIAPD, body)
	return b
}

// embed appends an option header + body to an enclosing option body.
func (b *Builder) embed(dst []byte, code uint16, body []byte) []byte {
	var hdr [4]byte
	binary.BigEndian.PutUint16(hdr[0:], code)
	binary.BigEndian.PutUint16(hdr[2:], uint16(len(body)))
	dst = append(dst, hdr[:]...)
	return append(dst, body...)
}

// Elapsed appends the elapsed-time option in centiseconds.
func (b *Builder) Elapsed(cs uint16) *Builder {
	var v [2]byte
	binary.BigEndian.PutUint16(v[:], cs)
	b.option(OptElapsed, v[:])
	return b
}

// Bytes returns the encoded message.
func (b *Builder) Bytes() []byte { return b.buf }

// Lease is the client's accepted state from one successful exchange.
type Lease struct {
	BoundAt      time.Time
	TrxID        [3]byte
	ServerID     DUID
	IAID         uint32
	Address      net.IP
	Prefixes     []net.IPNet
	DNS          []net.IP
	DomainList   []string
	T1           time.Duration
	T2           time.Duration
	Valid        time.Duration
	Preferred    time.Duration
	PreferredEnd time.Time
}

// ValidAt reports whether the lease is still usable at t.
func (l Lease) ValidAt(t time.Time) bool {
	return t.Before(l.BoundAt.Add(l.Valid))
}

// String renders a bounded, secret-free summary (leases carry no
// secrets, but diagnostics stay bounded anyway).
func (l Lease) String() string {
	parts := []string{}
	if l.Address != nil {
		parts = append(parts, "addr="+l.Address.String())
	}
	for _, p := range l.Prefixes {
		parts = append(parts, "pd="+p.String())
	}
	return fmt.Sprintf("dhcpv6 lease {%s}", parts)
}
