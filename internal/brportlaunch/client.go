// brportlaunch/client.go: the Agent-side transport to the scoped
// bridge-port launcher. One framed round trip per operation, dial
// and exec bounded by hard deadlines.
package brportlaunch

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

// Client talks to one launcher socket. Safe for concurrent use; each
// call opens its own connection like the route launcher client.
type Client struct {
	// Socket overrides the production path (tests).
	Socket string
	// Dial seam for tests. Nil uses the real socket.
	Dial func(ctx context.Context) (net.Conn, error)
}

// NewClient wires the production transport.
func NewClient() *Client { return &Client{} }

// Available probes the launcher without touching bridge state.
func (c *Client) Available() bool {
	resp, err := c.roundTrip(context.Background(), Request{Op: OpPing})
	return err == nil && resp.OK
}

// BrportShow returns the detailed per-port bridge JSON
// (locked/mab/learning/flood/isolated/guard evidence).
func (c *Client) BrportShow(ctx context.Context) (string, error) {
	resp, err := c.roundTrip(ctx, Request{Op: OpBrportShow})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// FDBShow returns the bridge FDB JSON (learned + static entries).
func (c *Client) FDBShow(ctx context.Context) (string, error) {
	resp, err := c.roundTrip(ctx, Request{Op: OpFDBShow})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}

// BrportSet applies one flag change. Server-side scoping refuses
// non-bridge interfaces.
func (c *Client) BrportSet(ctx context.Context, port, flag, value string) error {
	return c.command(ctx, Request{Op: OpBrportSet, Port: port, Flag: flag, Value: value})
}

// FDBAdd installs one static allowed-MAC entry on a bridge port.
func (c *Client) FDBAdd(ctx context.Context, port, mac string) error {
	return c.command(ctx, Request{Op: OpFDBAdd, Port: port, MAC: mac})
}

// FDBDel removes one static entry from a bridge port.
func (c *Client) FDBDel(ctx context.Context, port, mac string) error {
	return c.command(ctx, Request{Op: OpFDBDel, Port: port, MAC: mac})
}

func (c *Client) command(ctx context.Context, req Request) error {
	resp, err := c.roundTrip(ctx, req)
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("brportlaunch: %s", resp.Error)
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
			return nil, errors.New("brportlaunch: launcher socket is absent")
		}
		return nil, fmt.Errorf("brportlaunch: dial: %w", err)
	}
	return conn, nil
}

// VxlanAdd creates the VXLAN device through the launcher.
func (c *Client) VxlanAdd(ctx context.Context, name string, vni int, local, remote string, dstPort int, dev string, mtu int) error {
	return c.command(ctx, Request{Op: OpVxlanAdd, VxlanName: name, VNI: vni, Local: local, Remote: remote, DstPort: dstPort, Dev: dev, MTU: mtu})
}

// VxlanDel removes a launcher-owned VXLAN device.
func (c *Client) VxlanDel(ctx context.Context, name string) error {
	return c.command(ctx, Request{Op: OpVxlanDel, VxlanName: name})
}

// VxlanAttach enslaves a launcher-owned VXLAN device to a bridge.
func (c *Client) VxlanAttach(ctx context.Context, name, bridge string) error {
	return c.command(ctx, Request{Op: OpVxlanAttach, VxlanName: name, Bridge: bridge})
}

// VxlanDetach releases a launcher-owned VXLAN device from its bridge.
func (c *Client) VxlanDetach(ctx context.Context, name string) error {
	return c.command(ctx, Request{Op: OpVxlanDetach, VxlanName: name})
}

// VxlanFDB installs a static remote destination on the device.
func (c *Client) VxlanFDB(ctx context.Context, name, mac, remote string) error {
	return c.command(ctx, Request{Op: OpVxlanFDB, VxlanName: name, MAC: mac, Remote: remote})
}

// readOp runs a read request and returns the output text.
func (c *Client) readOp(ctx context.Context, req Request) (string, error) {
	resp, err := c.roundTrip(ctx, req)
	if err != nil {
		return "", err
	}
	// A failed read carries the kernel's refusal in Error with the
	// combined output in Output. Returning Output with a nil error
	// made the callers read the refusal TEXT as a successful readback:
	// probeDevice then classified an absent device as present and the
	// recovery looped on "still present after delete" (two-VM
	// witness). Honor the failure and keep the output for message
	// classification (deviceAbsentMessage).
	if !resp.OK {
		return resp.Output, fmt.Errorf("brportlaunch: %s", resp.Error)
	}
	return resp.Output, nil
}

// VxlanShow returns the kernel readback (`ip -d -j link show`).
func (c *Client) VxlanShow(ctx context.Context, name string) (string, error) {
	return c.readOp(ctx, Request{Op: OpVxlanShow, VxlanName: name})
}
