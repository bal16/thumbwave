# Thumbwave Host (`host/`)

Pure-Go (`CGO_ENABLED=0`) Linux host daemon (`thumbwaved`) and local CLI (`thumbwavectl`) that expose virtual gamepads over `/dev/uinput` (Xbox 360) and `/dev/uhid` (Sony DualSense) with Force Feedback rumble, Cemuhook DSU motion sidecar, and encrypted TCP/UDP transport.

## Requirements

- Linux (64-bit little-endian: `amd64`, `arm64`, `riscv64`, `loong64`)
- Go **1.26+**
- Non-root write access to `/dev/uinput` and (for DualSense mode) `/dev/uhid` (see [packaging/udev/README.md](packaging/udev/README.md))

> `thumbwaved` refuses to run as root (`geteuid() == 0`).

## Package Layout

| Path | Responsibility |
|---|---|
| `cmd/thumbwaved/` | Daemon entrypoint: TCP Noise listener, UDP demuxer, Cemuhook DSU server (`-dsu-addr`), mDNS `_thumbwave._tcp`, local Unix API, `-max-slots` (`1..4`), `--version`, live backend switching, `SIGINT`/`SIGTERM` graceful shutdown |
| `cmd/thumbwavectl/` | Thin CLI over the `0600` Unix HTTP/JSON socket (`pair`, `status`, `devices`, `revoke`, `profile` incl. `--slot 1..4`, `doctor`, `completion`, `--version`) |
| `internal/transport/` | Binary UDP codecs (`INPUT_STATE`, `MOTION`, `TOUCHPAD 0x03`, `RUMBLE`, `LIGHTBAR 0x11`, `PING`/`PONG`), UTF-8 JSON TCP control codecs, `Noise_IK` (`flynn/noise`), `HKDF-SHA256`, `ChaCha20-Poly1305`, 128-packet `ReplayWindow` |
| `internal/session/` | Player slots (up to 4 concurrent), per-slot `profileID` isolation, synchronized live backend switching (`generic`/`generic_dsu`/`dualsense`) via `Registry` fallback chains (`fallback_reason`), `LIGHTBAR` pre-bind caching/flush, `TOUCHPAD` neutral reset, superseding, 2 s watchdog, pairing tokens, `0600` trusted device store |
| `internal/backend/` | `Registry`/`ModeSpec` fallback resolution, `Backend`/`MotionSink`/`TouchpadSink` interfaces, fake backend, `generic/` (`/dev/uinput` Xbox 360 `0x045e:0x028e`), `dualsense/` (`/dev/uhid` DualSense USB `0x054c:0x0ce6`), and `dsu/` (Cemuhook DSU v1001 UDP server) |
| `internal/control/` | Local HTTP/JSON Unix socket server and client (`$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock`) |
| `internal/doctor/` | Host environment diagnostics (`/dev/uinput`, `/dev/uhid`, group membership, udev rules, kernel modules) |
| `internal/model/` | Neutral `InputState`, `Motion`, `TouchpadState`, `RumbleEffect`, `Feedback`, and `ClientCaps` types |
| `internal/profile/` | `ProfileStore` (`$XDG_CONFIG_HOME/thumbwave/profiles.json`), immutable built-in presets (`default-generic`, `eden-motion`, `cemu-motion`, `dolphin-motion`, `dualsense`), and per-slot `ProfileSync` |
| `packaging/` | `udev/` (`99-thumbwave.rules`), `systemd/` (`thumbwaved.service`), `completions/` (bash & zsh + `embed.go`), `nfpm/` (`nfpm.yaml`), and `arch/` (`PKGBUILD`) |

## Build & Test

```bash
test -z "$(gofmt -l .)"
golangci-lint run ./...
CGO_ENABLED=0 go build ./...
go vet ./...
go test -race ./...
```

Shared cross-language protocol test vectors live in `../protocol/testdata/`.

## Running

1. Verify `/dev/uinput` permissions:

```bash
go run ./cmd/thumbwavectl doctor
```

2. Start the daemon:

```bash
go run ./cmd/thumbwaved
```

Daemon flags:
- `-name` — host display name (defaults to OS hostname)
- `-tcp` — TCP control listen address (default `:47800`)
- `-udp` — UDP data listen address (default `:47801`)
- `-dsu-addr` — Cemuhook DSU UDP listen address (default `127.0.0.1:26760`, empty disables)
- `-socket` — local Unix socket path (default `$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock`)
- `-state-dir` — directory for host static key and trusted client store
- `-no-mdns` — disable `_thumbwave._tcp` mDNS advertisement (auto-refreshes on hot-plugged LAN/USB interfaces when enabled)
- `-log-level` — structured `log/slog` control-plane log level: `debug`, `info`, `warn`, `error` (default `info`)
- `-max-slots` — maximum concurrent player slots `1..4` (default `4`)
- `-version` / `--version` — print version and exit (`0`)

3. Manage pairing and active sessions from another terminal:

```bash
go run ./cmd/thumbwavectl status
go run ./cmd/thumbwavectl pair           # renders terminal QR + pairing URI
go run ./cmd/thumbwavectl devices
go run ./cmd/thumbwavectl revoke <id>
go run ./cmd/thumbwavectl profile list
go run ./cmd/thumbwavectl profile use dualsense
go run ./cmd/thumbwavectl profile use dualsense --slot 1
go run ./cmd/thumbwavectl completion bash   # or zsh
go run ./cmd/thumbwavectl --version
```

See [../docs/INSTALL.md](../docs/INSTALL.md), [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md), and [../docs/PROTOCOL.md](../docs/PROTOCOL.md) for installation, protocol, and threading details.
