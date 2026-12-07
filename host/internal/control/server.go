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

	"github.com/bal16/thumbwave/host/internal/session"
)

var ErrAlreadyRunning = errors.New("thumbwaved is already listening on unix socket")

type PairResponse struct {
	URI       string    `json:"uri"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type StatusResponse struct {
	HostName       string `json:"host_name"`
	TCPPort        int    `json:"tcp_port"`
	UDPPort        int    `json:"udp_port"`
	ActiveSessions int    `json:"active_sessions"`
	TrustedDevices int    `json:"trusted_devices"`
}

type DevicesResponse struct {
	Devices []session.TrustedDevice `json:"devices"`
}

// API is the daemon control surface exposed over the local HTTP/JSON Unix socket.
type API interface {
	CreatePair() (PairResponse, error)
	Status() StatusResponse
	ListDevices() []session.TrustedDevice
	RevokeDevice(id string) (bool, error)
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
