// tclaunch/client.go: the Agent-side transport to the scoped tc
// launcher. One framed round trip per operation with hard deadlines,
// mirroring the nft/route launcher clients.
package tclaunch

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
	DialTimeout = 3 * time.Second
	ExecTimeout = 20 * time.Second
)

// Client talks to one launcher socket. Safe for concurrent use.
type Client struct {
	// Socket overrides the production path (tests).
	Socket string
	// Dial is a test seam. Nil uses the real socket.
	Dial func(ctx context.Context) (net.Conn, error)
}

// NewClient wires the production transport.
func NewClient() *Client { return &Client{} }

// Available probes the launcher without touching shaping.
func (c *Client) Available() bool {
	resp, err := c.roundTrip(context.Background(), Request{Op: OpPing})
	return err == nil && resp.OK
}

// Observe lists qdisc/class/filter state of one link (read-only).
func (c *Client) Observe(ctx context.Context, link string) (string, error) {
	if !linkPattern.MatchString(link) {
		return "", errors.New("tclaunch: link name is not canonical")
	}
	resp, err := c.roundTrip(ctx, Request{Op: OpObserve, Link: link})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// LinkCheck verifies an interface exists.
func (c *Client) LinkCheck(ctx context.Context, link string) error {
	resp, err := c.roundTrip(ctx, Request{Op: OpLinkCheck, Link: link})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("tclaunch: %s", resp.Error)
	}
	return nil
}

// Mutate executes one allow-listed tc mutation.
func (c *Client) Mutate(ctx context.Context, args ...string) error {
	resp, err := c.roundTrip(ctx, Request{Op: OpMutate, Args: args})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("tclaunch: %s", resp.Error)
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
			return nil, errors.New("tclaunch: launcher socket is absent")
		}
		return nil, fmt.Errorf("tclaunch: dial: %w", err)
	}
	return conn, nil
}
