// dhcpv6/state.go: the durable lease journal. The journal keeps the
// client identity (DUID) and the last committed lease so a restart
// resumes with the same association and timers instead of re-Soliciting
// with a new identity. Writes are atomic (tmp + rename, 0600) — the
// same journal-first rule the other agent services follow.
package dhcpv6

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"
)

// journal is the on-disk shape.
type journal struct {
	SchemaVersion int       `json:"schemaVersion"`
	Interface     string    `json:"interface"`
	DUID          []byte    `json:"duid"`
	Lease         *leaseRec `json:"lease,omitempty"`
	SavedAt       time.Time `json:"savedAt"`
}

type leaseRec struct {
	TrxID            [3]byte  `json:"trxId"`
	ServerID         []byte   `json:"serverId"`
	IAID             uint32   `json:"iaid"`
	Address          string   `json:"address,omitempty"`
	Prefixes         []string `json:"prefixes,omitempty"`
	DNS              []string `json:"dns,omitempty"`
	DomainList       []string `json:"domainList,omitempty"`
	T1Seconds        float64  `json:"t1Seconds"`
	T2Seconds        float64  `json:"t2Seconds"`
	ValidSeconds     float64  `json:"validSeconds"`
	PreferredSeconds float64  `json:"preferredSeconds"`
	BoundAtUnix      int64    `json:"boundAtUnix"`
}

const journalSchema = 1

// restore loads the persisted identity and lease. A stale lease (valid
// lifetime already passed) is restored but immediately flagged as
// expired through the normal ValidAt check — no synthetic extension.
func (c *Client) restore() error {
	if c.cfg.StatePath == "" {
		if c.cfg.MAC != nil {
			c.duid = BuildLL(c.cfg.MAC)
		}
		return nil
	}
	raw, err := os.ReadFile(c.cfg.StatePath)
	if errors.Is(err, os.ErrNotExist) {
		if c.cfg.MAC != nil {
			c.duid = BuildLL(c.cfg.MAC)
		}
		return nil
	}
	if err != nil {
		return err
	}
	var j journal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != journalSchema {
		// A corrupt journal is not fatal: the client re-Solicits with a
		// fresh identity rather than failing the interface.
		if c.cfg.MAC != nil {
			c.duid = BuildLL(c.cfg.MAC)
		}
		return nil
	}
	if len(j.DUID) > 0 {
		c.duid = DUID(j.DUID)
	} else if c.cfg.MAC != nil {
		c.duid = BuildLL(c.cfg.MAC)
	}
	if j.Lease != nil {
		l, err := j.Lease.toLease()
		if err == nil {
			c.lease, c.hasLease = l, true
		}
	}
	return nil
}

func (r leaseRec) toLease() (Lease, error) {
	l := Lease{IAID: r.IAID, TrxID: r.TrxID}
	copy(l.ServerID, r.ServerID)
	if r.Address != "" {
		l.Address = net.ParseIP(r.Address)
		if l.Address == nil {
			return l, errors.New("dhcpv6: journal address is not an IP")
		}
	}
	for _, p := range r.Prefixes {
		_, ipnet, err := net.ParseCIDR(p)
		if err != nil {
			return l, err
		}
		l.Prefixes = append(l.Prefixes, *ipnet)
	}
	for _, d := range r.DNS {
		if ip := net.ParseIP(d); ip != nil {
			l.DNS = append(l.DNS, ip)
		}
	}
	l.DomainList = r.DomainList
	l.T1 = time.Duration(r.T1Seconds * float64(time.Second))
	l.T2 = time.Duration(r.T2Seconds * float64(time.Second))
	l.Valid = time.Duration(r.ValidSeconds * float64(time.Second))
	l.Preferred = time.Duration(r.PreferredSeconds * float64(time.Second))
	l.BoundAt = time.Unix(r.BoundAtUnix, 0)
	l.PreferredEnd = l.BoundAt.Add(l.Preferred)
	return l, nil
}

// persist writes the journal atomically. Failures are reported — the
// caller decides whether they are fatal for the current flow.
func (c *Client) persist() error {
	if c.cfg.StatePath == "" {
		return nil
	}
	c.mu.Lock()
	has := c.hasLease
	lease := c.lease
	duid := append(DUID(nil), c.duid...)
	c.mu.Unlock()

	j := journal{SchemaVersion: journalSchema, Interface: c.cfg.Interface, DUID: duid, SavedAt: time.Now()}
	if has {
		rec := &leaseRec{
			TrxID: lease.TrxID, IAID: lease.IAID,
			ServerID:         append([]byte(nil), lease.ServerID...),
			T1Seconds:        lease.T1.Seconds(),
			T2Seconds:        lease.T2.Seconds(),
			ValidSeconds:     lease.Valid.Seconds(),
			PreferredSeconds: lease.Preferred.Seconds(),
			BoundAtUnix:      lease.BoundAt.Unix(),
		}
		if lease.Address != nil {
			rec.Address = lease.Address.String()
		}
		for _, p := range lease.Prefixes {
			rec.Prefixes = append(rec.Prefixes, p.String())
		}
		for _, d := range lease.DNS {
			rec.DNS = append(rec.DNS, d.String())
		}
		rec.DomainList = lease.DomainList
		j.Lease = rec
	}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.cfg.StatePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dhcpv6-journal-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, c.cfg.StatePath)
}
