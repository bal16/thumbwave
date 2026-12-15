package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

var (
	ErrDeviceNotFound  = errors.New("device not found")
	ErrProfileNotFound = errors.New("profile not found")
	ErrProfileExists   = errors.New("profile already exists")
	ErrBuiltInProfile  = errors.New("built-in profile is immutable")
	ErrSlotUnavailable = errors.New("no active session at slot")
)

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

func (c *Client) Pair(ctx context.Context) (PairResponse, error) {
	var resp PairResponse
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pair", nil, &resp); err != nil {
		return PairResponse{}, err
	}
	return resp, nil
}

func (c *Client) Status(ctx context.Context) (StatusResponse, error) {
	var resp StatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/status", nil, &resp); err != nil {
		return StatusResponse{}, err
	}
	return resp, nil
}

func (c *Client) ListDevices(ctx context.Context) ([]session.TrustedDevice, error) {
	var resp DevicesResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/devices", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Devices, nil
}

func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("revoke device: empty id")
	}
	return c.doJSON(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(id), nil, nil)
}

func (c *Client) ListProfiles(ctx context.Context) (ProfilesResponse, error) {
	var resp ProfilesResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/profiles", nil, &resp); err != nil {
		return ProfilesResponse{}, err
	}
	return resp, nil
}

// UseProfile activates id globally (slot nil: default for newly
// attaching slots only) or on one Player Slot (slot 0-based).
func (c *Client) UseProfile(ctx context.Context, id string, slot *int) (profile.Profile, error) {
	if id == "" {
		return profile.Profile{}, fmt.Errorf("use profile: empty id")
	}
	body := map[string]any{"id": id}
	if slot != nil {
		body["slot"] = *slot
	}
	var resp profile.Profile
	if err := c.doJSON(ctx, http.MethodPut, "/v1/profiles/active", body, &resp); err != nil {
		return profile.Profile{}, err
	}
	return resp, nil
}

func (c *Client) CreateProfile(ctx context.Context, p profile.Profile) (profile.Profile, error) {
	var resp profile.Profile
	if err := c.doJSON(ctx, http.MethodPost, "/v1/profiles", p, &resp); err != nil {
		return profile.Profile{}, err
	}
	return resp, nil
}

func (c *Client) DeleteProfile(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("delete profile: empty id")
	}
	return c.doJSON(ctx, http.MethodDelete, "/v1/profiles/"+url.PathEscape(id), nil, nil)
}

func (c *Client) doJSON(ctx context.Context, method, path string, body, out any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request %s %s: %w", method, path, err)
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, bodyReader)
	if err != nil {
		return fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("connect to thumbwaved (%s): %w", c.sockPath, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		if method == http.MethodDelete && len(path) >= len("/v1/devices/") && path[:len("/v1/devices/")] == "/v1/devices/" {
			return fmt.Errorf("%s %s: %w", method, path, ErrDeviceNotFound)
		}
		return fmt.Errorf("%s %s: %w", method, path, ErrProfileNotFound)
	}
	if resp.StatusCode == http.StatusConflict {
		if method == http.MethodDelete {
			return fmt.Errorf("%s %s: %w", method, path, ErrBuiltInProfile)
		}
		if method == http.MethodPut && path == "/v1/profiles/active" {
			return fmt.Errorf("%s %s: %w", method, path, ErrSlotUnavailable)
		}
		return fmt.Errorf("%s %s: %w", method, path, ErrProfileExists)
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
