# ARCHITECTURE: Thumbwave

Status: Draft 0.2 · December 2026
Related documents: `PRD.md`, `PROTOCOL.md`, `ROADMAP.md`, `AGENTS.md`

This document records technology decisions and system structure. Items marked **[VERIFY]** are unproven and must be validated in Phase 0 before being relied upon.

## 1. System Overview

```text
Host frontends (CLI / TUI / GUI)  --Local API (Unix socket)-->  thumbwaved (Go)
                                                                  |-- Generic backend (uinput + force feedback)
                                                                  |-- DSU motion server (UDP, Cemuhook)
                                                                  |-- DualSense backend (Phase 3)
Android (Kotlin)   <== Control channel (TCP, Noise) + Data channel (UDP, AEAD) ==>  thumbwaved
Web (lite mode)    <== WebSocket (later: WebTransport) ==>                          thumbwaved
```

Core principles:

1. **Single neutral internal model** for input, motion, and feedback. The client UI does not know which backend is active, and backends do not know how the UI is rendered.
2. **The daemon owns all host logic.** Host frontends (CLI/TUI/GUI) are thin clients of the local Unix socket API.
3. **UI haptics play locally on the phone**, never waiting on the network.
4. **One active virtual gamepad per player slot.**
5. **The protocol is a contract** (`PROTOCOL.md`). Any protocol change must update the specification, shared test vectors, and both implementations.

## 2. Architecture Decision Records (Summary)

| ID | Decision | Status | Rationale | Alternatives |
|---|---|---|---|---|
| ADR-001 | Host daemon written in **Go** | Proposed | Simple networking/concurrency, single static binary, approachable learning curve | Rust, C++ (easier DualSense path via `inputtino`) |
| ADR-002 | Android client written in **native Kotlin** | Proposed | Direct access to `VibrationEffect`, `SensorManager`, `NsdManager`, and low-latency touch handling | Flutter (haptic plugins exist but are less mature) |
| ADR-003 | Transport: **TCP** for control (Noise) + **UDP** for high-rate data (AEAD with derived keys) | Proposed | Stale input/motion packets should be dropped, not retransmitted; control messages must be reliable | QUIC datagrams (limited/complex Android ecosystem) |
| ADR-004 | Controller backends behind a **pluggable interface** | Accepted | Adding controller modes requires implementing a new backend without touching session or protocol logic | Monolithic uinput handler |
| ADR-005 | **Local** UI haptics, **host-driven** game haptics | Accepted | Buttons remain responsive regardless of network latency or jitter | Host-echoed button haptics |
| ADR-006 | Daemon runs as a **user service**, not root | Proposed | Access to `/dev/uinput` and `/dev/uhid` is granted cleanly via udev rules and group membership | Running as root (discouraged) |
| ADR-007 | DualSense backend path decided in Phase 3: custom Go + `/dev/uhid` vs **companion process** using `inputtino` | Open | No mature Go equivalent to `inputtino` exists | cgo bindings to C++ |

## 3. Candidate Libraries

All candidates require **[VERIFY]** (maintenance status, license, feature coverage) before adoption.

### Host (Go)

| Need | Candidates |
|---|---|
| `uinput` + force feedback (Generic) | `ThomasT75/uinput` (fork with gamepad rumble), `viamrobotics/evdev` (pure Go), `jbdemonte/virtual-device` |
| `uhid` (DualSense, Phase 3) | `psanford/uhid` (Go wrapper for `/dev/uhid`, last released 2021) |
| Noise Protocol (TCP control) | `flynn/noise` |
| UDP AEAD & key derivation | `golang.org/x/crypto/chacha20poly1305` and `golang.org/x/crypto/hkdf` (explicit nonces for out-of-order UDP) |
| QUIC / WebTransport (optional, web) | `quic-go`, `webtransport-go` |
| mDNS | Select an actively maintained Go package **[VERIFY]** |
| CLI | `cobra` or equivalent |
| TUI (optional) | Bubble Tea |

Fallback for `uinput` FF: write a thin, self-contained `ioctl` wrapper directly against Linux `linux/uinput.h` and `linux/input.h`, since the kernel interface is stable, documented, and small.

### Client (Kotlin)

| Need | Candidates |
|---|---|
| UI | Jetpack Compose (`Canvas` + `pointerInput` / `awaitPointerEventScope` for multitouch) **[VERIFY performance]** |
| Haptics | `VibrationEffect`, `Vibrator` / `VibratorManager` (API 31+), `hasAmplitudeControl()`, composition primitives (API 30+) |
| Sensors | `SensorManager` (gyroscope, accelerometer); sampling >200 Hz on Android 12+ requires `HIGH_SAMPLING_RATE_SENSORS` **[VERIFY]** |
| Discovery | `NsdManager` (mDNS) |
| QR scanning | Google Code Scanner (ML Kit); fallback: manual code input (or open-source CameraX + ZXing) for devices without Google Play Services |
| Noise Protocol | `java-noise` **[VERIFY Android compatibility & maintenance]** |
| UDP AEAD & HKDF | `javax.crypto.Cipher` (`ChaCha20-Poly1305`, API 28+) or Google Tink / Lazysodium **[VERIFY]** |
| Keep screen awake | `FLAG_KEEP_SCREEN_ON` (active only on controller screen) |

## 4. Repository Structure (Proposed Monorepo)

```text
thumbwave/
├── AGENTS.md
├── docs/
│   ├── PRD.md
│   ├── ARCHITECTURE.md
│   ├── PROTOCOL.md
│   └── ROADMAP.md
├── protocol/
│   ├── control.proto          # control channel messages (proposed)
│   └── testdata/              # shared test vectors (hex + JSON)
├── host/                      # Go module
│   ├── cmd/thumbwaved/
│   ├── cmd/thumbwavectl/
│   └── internal/
│       ├── session/           # connections, pairing, player slots
│       ├── transport/         # TCP control (Noise), UDP data (AEAD)
│       ├── model/             # InputState, Motion, Feedback
│       ├── backend/           # generic/, dsu/, dualsense/
│       ├── profile/           # per-game profiles
│       ├── control/           # local API (Unix socket)
│       └── doctor/            # permissions, group, and kernel module checks
├── android/                   # Gradle project
│   └── app/src/main/.../
│       ├── ui/                # Compose: screens, controller, layout editor
│       ├── input/             # button/stick state & multitouch mapping
│       ├── haptics/           # capability detection, rumble mapping, throttling
│       ├── sensors/           # gyro & accelerometer capture, calibration
│       ├── net/               # TCP/UDP transport, Noise, AEAD, mDNS discovery
│       └── session/           # session state machine, failsafe watchdog
└── web/                       # lightweight web client (P2)
```

## 5. Internal Data Model

```go
// internal/model
type InputState struct {
    Seq     uint16
    Buttons uint32 // bitmask, see PROTOCOL.md
    LX, LY, RX, RY int16 // -32768..32767 (Y: negative = up, positive = down)
    LT, RT  uint8
}

type Motion struct {
    TimestampUs uint64
    Accel       [3]float32 // m/s^2
    Gyro        [3]float32 // rad/s
    Rotation    uint8      // screen rotation 0..3
}

type RumbleEffect struct {
    ID       uint16
    Op       RumbleOp // Play, Stop, StopAll
    Strong   uint16
    Weak     uint16
    Duration time.Duration
    Delay    time.Duration
}

type Feedback struct {
    Rumble    *RumbleEffect
    Lightbar  *[3]uint8
    PlayerLED *uint8
}
```

## 6. Backend Interface

```go
// internal/backend
type Backend interface {
    Name() string
    // Create allocates a virtual device for the given player slot.
    // Returned errors must describe the root cause (e.g., permissions, missing module)
    // so the session manager can log diagnostics and fall back cleanly.
    Create(slot int, caps ClientCaps) error
    ApplyInput(s model.InputState) error
    ApplyMotion(m model.Motion) error
    // Feedback emits game-originated effects (rumble, LED) to the session manager.
    Feedback() <-chan model.Feedback
    Close() error
}
```

Rules and kernel notes:

- `session` selects the backend from the active profile. If `Create` fails for DualSense, `session` falls back to Generic and notifies the client via `ModeChanged`.
- The DSU server is a **motion sidecar**, not a virtual gamepad: it consumes `Motion` (and optional slot metadata) and can run alongside the Generic backend.
- Switching backends calls `Close` followed by `Create`. The client is notified before and after.
- **Generic `uinput` event loop:** The backend must continuously drain `EV_UINPUT` (`UI_FF_UPLOAD` / `UI_FF_ERASE`) and `EV_FF` events from the `/dev/uinput` file descriptor without blocking, otherwise games uploading force-feedback effects can stall in the kernel.
- **Virtual device identity (VID/PID):** Choose and verify a standard gamepad VID/PID and axis/button layout (e.g., Xbox 360-compatible `0x045e:0x028e` vs custom) in Phase 0 so SDL2/SDL3, Proton, and Steam Input map controls reliably without requiring manual user remapping.

## 7. Host Concurrency Model (Go)

Per client session:

- `controlReader`: reads and dispatches TCP control messages.
- `dataReader`: reads UDP datagrams, authenticates/decrypts them, enforces the anti-replay window, updates the client's UDP return address on valid packets, and routes payloads.
- `inputApplier`: applies the latest `InputState` to the backend (coalescing/dropping stale states).
- `feedbackWriter`: reads from `Backend.Feedback()` and sends `RUMBLE` / `LIGHTBAR` updates to the client.
- `watchdog`: monitors client liveness; on timeout, resets virtual controller input to neutral, cancels active effects, and frees the slot.

Principle: the fast data path must never block on the control path; use small buffered channels and drop stale updates rather than queuing latency.

## 8. Session State Machine

```text
Disconnected -> Handshaking -> Pairing (first time only) -> Connected -> Active
Active -> Reconnecting -> Active
Active / Reconnecting -> Disconnected (timeout or Disconnect)
```

- In `Active`: player slot is assigned, virtual backend is created, and data streams are running.
- Transitioning to `Reconnecting` or `Disconnected`: host sends `StopAll` (if reachable) and resets virtual input to neutral; client triggers the vibration failsafe immediately.

## 9. Android Client Architecture

- `session`: mirrors the session state machine; owns the failsafe timer, lifecycle hooks (`onPause`/`onStop` immediately stop vibration and send neutral state), and reconnect loop.
- `net`: TCP control (Noise), UDP data (AEAD), and mDNS discovery.
- `input`: tracks multitouch pointers by pointer ID, maps gestures to `InputState`, sends periodic full state plus immediate updates on button changes.
- `haptics`: detects device capabilities at startup, maps `RUMBLE` using the active strategy, throttles/coalesces rapid rumble updates to avoid Android vibrator stutter, and plays local UI haptics.
- `sensors`: captures gyro/accelerometer data and applies bias calibration.
- `ui`: Jetpack Compose screens; never accesses networking directly, only observes state and emits events to `session`.

## 10. Security

- Pairing is mandatory before any input is accepted. Release builds must never include a pairing bypass.
- Control channel uses Noise (`Noise_IK_25519_ChaChaPoly_SHA256` **[VERIFY]** support in both libraries). The QR code carries the host's static public key and a short-lived single-use token.
- UDP session keys are derived from the Noise **transport secret** (never solely from the public handshake hash) with separate keys per direction (see `PROTOCOL.md` Section 2.2).
- Daemon runs as an unprivileged user; `/dev/uinput` and `/dev/uhid` access is granted via documented udev rules and group membership.
- Local control API listens only on a Unix domain socket with restrictive file permissions (`0600` inside `$XDG_RUNTIME_DIR/thumbwave/`).

## 11. Testing Strategy

- **Unit tests:** protocol codec (using shared test vectors), rumble mapping, state machine, anti-replay window, and out-of-order rumble rejection.
- **Host integration:** verify virtual gamepad appears in `evtest`, and verify force-feedback upload/play/stop/erase cycles with `fftest` (from `linuxconsole` / `joystick` tools).
- **Real devices:** test matrix across 2–3 Android phones and 2–3 games or emulators.
- **Latency:** end-to-end measurement harness from touch timestamp to virtual device event (see `ROADMAP.md`, T0.4).
- **Crypto interop:** Go ↔ Kotlin Noise handshake + derived UDP AEAD test vectors.

## 12. Open Technical Questions

1. Maturity and FF coverage of Go `uinput` libraries vs writing a thin custom `ioctl` wrapper (Phase 0).
2. `java-noise` compatibility across target Android versions (Phase 0).
3. DualSense backend path: custom Go + `uhid` vs `inputtino` companion process (Phase 3).
4. MVP connection medium (Wi-Fi vs USB). Note: `adb reverse` forwards TCP only, not UDP — USB support therefore requires either USB tethering (for UDP) or a TCP-only transport mode with `TCP_NODELAY` over `adb reverse` **[VERIFY]**.
5. Whether and when to build the lightweight web client.
