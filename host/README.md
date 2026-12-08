# Thumbwave Host (`host/`)

Pure-Go (`CGO_ENABLED=0`) Linux host daemon (`thumbwaved`) and local CLI (`thumbwavectl`) that expose virtual gamepads over `/dev/uinput` with Force Feedback rumble and encrypted TCP/UDP transport.

## Requirements

- Linux (64-bit little-endian: `amd64`, `arm64`, `riscv64`, `loong64`)
- Go **1.26+**
- Non-root write access to `/dev/uinput` (see [packaging/udev/README.md](packaging/udev/README.md))

> `thumbwaved` refuses to run as root (`geteuid() == 0`).

## Package Layout

| Path | Responsibility |
|---|---|
| `cmd/thumbwaved/` | Daemon entrypoint: TCP Noise listener, UDP demuxer, mDNS `_thumbwave._tcp`, local Unix API, `SIGINT`/`SIGTERM` graceful shutdown |
| `cmd/thumbwavectl/` | Thin CLI over the `0600` Unix HTTP/JSON socket (`pair`, `status`, `devices`, `revoke`, `doctor`) |
| `internal/transport/` | Binary UDP codecs, UTF-8 JSON TCP control codecs, `Noise_IK` (`flynn/noise`), `HKDF-SHA256`, `ChaCha20-Poly1305`, 128-packet `ReplayWindow` |
| `internal/session/` | Player slots, session state machine, superseding, 2 s watchdog, pairing tokens, `0600` trusted device store |
| `internal/backend/` | Pluggable `Backend`/`MotionSink` interfaces, fake backend, and `generic/` pure-Go `/dev/uinput` Xbox 360 (`0x045e:0x028e`) FF backend |
| `internal/control/` | Local HTTP/JSON Unix socket server and client (`$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock`) |
| `internal/doctor/` | Host environment diagnostics (`/dev/uinput`, `/dev/uhid`, group membership, udev rules, kernel modules) |
| `internal/model/` | Neutral `InputState`, `Motion`, `RumbleEffect`, `Feedback`, and `ClientCaps` types |
| `internal/profile/` | Per-game profile types (Phase 2) |
| `packaging/udev/` | Canonical `99-thumbwave.rules` for non-root `/dev/uinput` and `/dev/uhid` access |

## Build & Test

```bash
test -z "$(gofmt -l .)"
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
- `-socket` — local Unix socket path (default `$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock`)
- `-state-dir` — directory for host static key and trusted client store
- `-no-mdns` — disable `_thumbwave._tcp` mDNS advertisement (auto-refreshes on hot-plugged LAN/USB interfaces when enabled)
- `-log-level` — structured `log/slog` control-plane log level: `debug`, `info`, `warn`, `error` (default `info`)

3. Manage pairing and active sessions from another terminal:

```bash
go run ./cmd/thumbwavectl status
go run ./cmd/thumbwavectl pair           # renders terminal QR + pairing URI
go run ./cmd/thumbwavectl devices
go run ./cmd/thumbwavectl revoke <id>
```

See [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) and [../docs/PROTOCOL.md](../docs/PROTOCOL.md) for protocol and threading details.
