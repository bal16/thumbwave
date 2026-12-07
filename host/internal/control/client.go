package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/bal16/thumbwave/host/internal/session"
)

var ErrDeviceNotFound = errors.New("device not found")

// Client talks to thumbwaved over the local HTTP/JSON Unix domain socket.
type Client struct {
	sockPath string
	http     *http.Client
}

// NewClient constructs a Client bound to sockPath (or DefaultSocketPath when empty).
func NewClient(sockPath string) *Client {
	if sockPath == "" {
		sockPath = DefaultSocketPath()
	}
	return &Client{
		sockPath: sockPath,
		http: &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					var d net.Dialer
					return d.DialContext(ctx, "unix", sockPath)
				},
			},
			Timeout: 5 * time.Second,
		},
	}
}

func (c *Client) SocketPath() string { return c.sockPath }

func (c *Client) Pair(ctx context.Context) (PairResponse, error) {
	var resp PairResponse
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pair", &resp); err != nil {
		return PairResponse{}, err
	}
	return resp, nil
}

func (c *Client) Status(ctx context.Context) (StatusResponse, error) {
	var resp StatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/status", &resp); err != nil {
		return StatusResponse{}, err
	}
	return resp, nil
}

func (c *Client) ListDevices(ctx context.Context) ([]session.TrustedDevice, error) {
	var resp DevicesResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/devices", &resp); err != nil {
		return nil, err
	}
	return resp.Devices, nil
}

func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("revoke device: empty id")
	}
	err := c.doJSON(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, nil)
	if err != nil {
		return fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("connect to thumbwaved (%s): %w", c.sockPath, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%s %s: %w", method, path, ErrDeviceNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(raw, &errBody) == nil && errBody.Error != "" {
			return fmt.Errorf("%s %s: %s (HTTP %d)", method, path, errBody.Error, resp.StatusCode)
		}
		return fmt.Errorf("%s %s: unexpected HTTP %d", method, path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response %s %s: %w", method, path, err)
	}
	return nil
}
