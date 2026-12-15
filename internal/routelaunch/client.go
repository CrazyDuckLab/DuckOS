// routelaunch/client.go: the Agent-side transport to the scoped
// route launcher. One framed round trip per operation, dial and exec
// bounded by hard deadlines.
package routelaunch

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Client bounds.
const (
	DialTimeout  = 3 * time.Second
	ExecTimeout  = 20 * time.Second
	MaxRuleShow  = 256 << 10
	MaxTableShow = 64 << 10
)

// Client talks to one launcher socket. Safe for concurrent use; each
// call opens its own connection like the nft launcher client.
type Client struct {
	// Socket overrides the production path (tests).
	Socket string
	// Dialer and RoundTripper seams for tests. Nil uses the real
	// socket.
	Dial func(ctx context.Context) (net.Conn, error)
}

// NewClient wires the production transport.
func NewClient() *Client { return &Client{} }

// Available probes the launcher without touching routing state.
func (c *Client) Available() bool {
	resp, err := c.roundTrip(context.Background(), Request{Op: OpPing})
	return err == nil && resp.OK
}

// RouteShow lists one owned private table.
func (c *Client) RouteShow(ctx context.Context, table int) (string, error) {
	if err := validateTable(table); err != nil {
		return "", err
	}
	resp, err := c.roundTrip(ctx, Request{Op: OpRouteShow, Table: table})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// RouteReplace installs one route line into an owned table.
func (c *Client) RouteReplace(ctx context.Context, table int, tail ...string) error {
	if err := validateTable(table); err != nil {
		return err
	}
	return c.command(ctx, Request{Op: OpRouteRepl, Table: table, Args: tail})
}

// RouteDel removes one route line from an owned table.
func (c *Client) RouteDel(ctx context.Context, table int, tail ...string) error {
	if err := validateTable(table); err != nil {
		return err
	}
	return c.command(ctx, Request{Op: OpRouteDel, Table: table, Args: tail})
}

// RulesShow lists the live policy rules (readback).
func (c *Client) RulesShow(ctx context.Context) (string, error) {
	resp, err := c.roundTrip(ctx, Request{Op: OpRuleShow})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// RuleAdd installs one selector rule into the managed band.
func (c *Client) RuleAdd(ctx context.Context, table, priority int, from string) error {
	if err := validateTable(table); err != nil {
		return err
	}
	return c.command(ctx, Request{Op: OpRuleAdd, Table: table, Priority: priority, From: from})
}

// RuleDel removes one selector rule from the managed band.
func (c *Client) RuleDel(ctx context.Context, table, priority int, from string) error {
	if err := validateTable(table); err != nil {
		return err
	}
	return c.command(ctx, Request{Op: OpRuleDel, Table: table, Priority: priority, From: from})
}

// TProxyUp installs the fixed fwmark/local-route pair for the UDP
// TPROXY data plane. Idempotent at the kernel level (replace).
func (c *Client) TProxyUp(ctx context.Context) error {
	return c.command(ctx, Request{Op: OpTPRoxyUp})
}

// TProxyDown removes the fixed pair.
func (c *Client) TProxyDown(ctx context.Context) error {
	return c.command(ctx, Request{Op: OpTPRoxyDown})
}

// AddrShow observes one interface's addresses (readback).
func (c *Client) AddrShow(ctx context.Context, iface string) (string, error) {
	resp, err := c.roundTrip(ctx, Request{Op: OpAddrShow, Args: []string{iface}})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// RouteGlobal observes the main routing table read-only. The
// launcher restricts this to listing: it is evidence, never a write.
func (c *Client) RouteGlobal(ctx context.Context, family string) (string, error) {
	resp, err := c.roundTrip(ctx, Request{Op: OpRouteGlobal, Args: []string{family}})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

func (c *Client) command(ctx context.Context, req Request) error {
	resp, err := c.roundTrip(ctx, req)
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("routelaunch: %s", resp.Error)
	}
	return nil
}

func (c *Client) roundTrip(ctx context.Context, req Request) (Response, error) {
	ctx2, cancel := context.WithTimeout(ctx, ExecTimeout)
	defer cancel()
	conn, err := c.dial(ctx2)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()
	if err := EncodeFrame(conn, req); err != nil {
		return Response{}, err
	}
	var resp Response
	if err := DecodeFrame(conn, &resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	if c.Dial != nil {
		return c.Dial(ctx)
	}
	path := c.Socket
	if path == "" {
		path = DefaultSocket
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		if strings.Contains(err.Error(), "connect: no such file or directory") {
			return nil, errors.New("routelaunch: launcher socket is absent")
		}
		return nil, fmt.Errorf("routelaunch: dial: %w", err)
	}
	return conn, nil
}
