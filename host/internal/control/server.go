package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

var ErrAlreadyRunning = errors.New("thumbwaved is already listening on unix socket")

type PairResponse struct {
	URI       string    `json:"uri"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type StatusResponse struct {
	HostName       string        `json:"host_name"`
	TCPPort        int           `json:"tcp_port"`
	UDPPort        int           `json:"udp_port"`
	ActiveSessions int           `json:"active_sessions"`
	TrustedDevices int           `json:"trusted_devices"`
	Sessions       []SessionInfo `json:"sessions"`
}

// SessionInfo is per-Player-Slot telemetry reported by GET /v1/status.
type SessionInfo struct {
	Slot           int    `json:"slot"`
	Mode           string `json:"mode"`
	ProfileID      string `json:"profile_id"`
	RxPackets      uint64 `json:"rx_packets"`
	TxPackets      uint64 `json:"tx_packets"`
	RxDropped      uint64 `json:"rx_dropped"`
	FallbackReason string `json:"fallback_reason"`
	UptimeSec      int64  `json:"uptime_sec"`
}

type DevicesResponse struct {
	Devices []session.TrustedDevice `json:"devices"`
}

type ProfilesResponse struct {
	ActiveID string            `json:"active_id"`
	Profiles []profile.Profile `json:"profiles"`
}

// API is the daemon control surface exposed over the local HTTP/JSON Unix socket.
type API interface {
	CreatePair() (PairResponse, error)
	Status() StatusResponse
	ListDevices() []session.TrustedDevice
	RevokeDevice(id string) (bool, error)
	ListProfiles() (string, []profile.Profile)
	UseProfile(id string, slot *int) (profile.Profile, error)
	CreateProfile(p profile.Profile) (profile.Profile, error)
	DeleteProfile(id string) error
}

// DefaultSocketPath returns $XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock,
// falling back to /tmp/thumbwave-$UID/thumbwaved.sock.
func DefaultSocketPath() string {
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return filepath.Join(xdg, "thumbwave", "thumbwaved.sock")
	}
	return filepath.Join(fmt.Sprintf("/tmp/thumbwave-%d", os.Getuid()), "thumbwaved.sock")
}

// Server serves the local HTTP/JSON API on a 0600 Unix domain socket.
type Server struct {
	sockPath string
	ln       net.Listener
	httpSrv  *http.Server
}

// NewServer prepares and binds the 0600 Unix socket, cleaning up stale sockets via dial-check.
func NewServer(sockPath string, api API) (*Server, error) {
	if sockPath == "" {
		sockPath = DefaultSocketPath()
	}
	dir := filepath.Dir(sockPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create socket dir: %w", err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, fmt.Errorf("chmod socket dir: %w", err)
	}

	if _, err := os.Stat(sockPath); err == nil {
		conn, dialErr := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("bind %s: %w", sockPath, ErrAlreadyRunning)
		}
		if err := os.Remove(sockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("remove stale socket %s: %w", sockPath, err)
		}
	}

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("listen unix %s: %w", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, fmt.Errorf("chmod socket %s: %w", sockPath, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		resp, err := api.CreatePair()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, api.Status())
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		devs := api.ListDevices()
		if devs == nil {
			devs = []session.TrustedDevice{}
		}
		writeJSON(w, http.StatusOK, DevicesResponse{Devices: devs})
	})
	mux.HandleFunc("DELETE /v1/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		ok, err := api.RevokeDevice(id)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeJSONError(w, http.StatusNotFound, "device not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"revoked": id})
	})
	mux.HandleFunc("GET /v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		activeID, profiles := api.ListProfiles()
		if profiles == nil {
			profiles = []profile.Profile{}
		}
		writeJSON(w, http.StatusOK, ProfilesResponse{ActiveID: activeID, Profiles: profiles})
	})
	mux.HandleFunc("POST /v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		var req profile.Profile
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		created, err := api.CreateProfile(req)
		if err != nil {
			writeProfileError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, created)
	})
	mux.HandleFunc("PUT /v1/profiles/active", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		var req struct {
			ID   string `json:"id"`
			Slot *int   `json:"slot,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
			writeJSONError(w, http.StatusBadRequest, "missing profile id")
			return
		}
		active, err := api.UseProfile(req.ID, req.Slot)
		if err != nil {
			writeProfileError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, active)
	})
	mux.HandleFunc("DELETE /v1/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := api.DeleteProfile(id); err != nil {
			writeProfileError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	return &Server{
		sockPath: sockPath,
		ln:       ln,
		httpSrv: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		},
	}, nil
}

func (s *Server) SocketPath() string { return s.sockPath }

func (s *Server) Serve() error {
	err := s.httpSrv.Serve(s.ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("serve unix api: %w", err)
}

func (s *Server) Close(ctx context.Context) error {
	err := s.httpSrv.Shutdown(ctx)
	_ = s.ln.Close()
	_ = os.Remove(s.sockPath)
	if err != nil {
		return fmt.Errorf("shutdown unix api: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeProfileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, profile.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, profile.ErrDuplicateID), errors.Is(err, profile.ErrBuiltInImmutable):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, profile.ErrInvalidProfile):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, session.ErrSlotUnavailable):
		writeJSONError(w, http.StatusConflict, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}
