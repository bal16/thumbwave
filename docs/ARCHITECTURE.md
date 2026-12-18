# ARCHITECTURE: Thumbwave

Status: Draft 0.3 · December 2026
Related documents: `PRD.md`, `PROTOCOL.md`, `ROADMAP.md`, `GLOSSARY.md`, `AGENTS.md`

This document records technology decisions and system structure. Items marked **[VERIFY]** are unproven and must be validated before being relied upon.

## 1. System Overview

```text
Host frontends (CLI / TUI / GUI)  --Local API (Unix socket)-->  thumbwaved (Go)
                                                                  |-- Generic backend (uinput + force feedback)
                                                                  |-- Motion sidecar: DSU server (UDP, Cemuhook)
                                                                  |-- DualSense backend (Phase 3)
Android (Kotlin)   <== Control channel (TCP, Noise) + Data channel (UDP, AEAD) ==>  thumbwaved
Web (lite mode)    <== WebSocket (later: WebTransport) ==>                          thumbwaved
```

Core principles:

1. **Single neutral internal model** for input, motion, touchpad, and feedback. Core gamepads share one unified model; optional mode- or capability-gated UI surfaces (such as the DualSense touchpad and Lightbar/Player LED indicators) are permitted when gated by `active_mode` or device capabilities. Backends do not know how the UI is rendered.
2. **The daemon owns all host logic.** Host frontends (CLI/TUI/GUI) are thin clients of the local Unix socket API.
3. **UI haptics play locally on the phone**, never waiting on the network.
4. **One active virtual gamepad per player slot.**
5. **The protocol is a contract** (`PROTOCOL.md`). Any protocol change must update the specification, shared test vectors, and both implementations.

## 2. Architecture Decision Records (Summary)

| ID | Decision | Status | Rationale | Alternatives |
|---|---|---|---|---|
| ADR-001 | Host daemon written in **Go** | Accepted | Simple networking/concurrency, single static binary (`CGO_ENABLED=0`), approachable learning curve; proven in Phase 0 (`T0.1`–`T0.7`) | Rust, C++ (easier DualSense path via `inputtino`) |
| ADR-002 | Android client written in **native Kotlin** (`minSdk 30` / Android 11) | Accepted | Direct access to `VibrationEffect.Composition` (API 30+), `WIFI_MODE_FULL_LOW_LATENCY` (API 29+), `ChaCha20-Poly1305` (API 28+), `SensorManager`, `NsdManager` | Flutter; `minSdk 28` (no composition primitives) |
| ADR-003 | Transport: **TCP** for control (Noise) + **UDP** for high-rate data (AEAD with derived keys) over **Wi-Fi LAN & USB tethering** | Accepted | Stale input/motion packets dropped; control reliable; USB tethering exposes a standard IP interface so TCP+UDP works identically on Wi-Fi and USB with zero protocol divergence | QUIC datagrams; custom TCP-only framing over `adb reverse` |
| ADR-004 | Controller backends behind a **pluggable interface** | Accepted | Adding controller modes requires implementing a new backend without touching session or protocol logic | Monolithic uinput handler |
| ADR-005 | **Local** UI haptics, **host-driven** game haptics | Accepted | Buttons remain responsive regardless of network latency or jitter | Host-echoed button haptics |
| ADR-006 | Daemon runs as a **user service**, not root | Accepted | Access to `/dev/uinput` and `/dev/uhid` is granted cleanly via udev rules (`uaccess` or `input` group); verified non-root in `T0.1`/`T0.2`/`T0.7` | Running as root (discouraged) |
| ADR-007 | DualSense backend written in **pure Go directly against `/dev/uhid`** (`CGO_ENABLED=0`, zero external deps) emulating Sony DualSense USB (`BUS_USB 0x054c:0x0ce6`) | Accepted | Proven in `spikes/t31-uhid-dualsense` (non-root `/dev/uhid`, Linux `hid-playstation` binds with zero `dmesg` calibration/CRC errors and exposes gamepad, IMU, touchpad, lightbar, and Player LEDs; verified controller detection, lightbar, and output report `0x02` rumble in both Steam Input and Eden `0.2.1-3`); preserves single static `CGO_ENABLED=0` binary without companion-process lifecycle complexity | Companion process using C++ `inputtino`; cgo bindings to C++ |
| ADR-008 | Control channel (TCP) uses **UTF-8 JSON** inside Noise frames | Accepted | Low-frequency control messages (~12 types); avoids `protoc` + Gradle codegen overhead; easy to debug; high-rate data stays custom binary over UDP | Protobuf, CBOR |
| ADR-009 | Local host API uses **HTTP/JSON over Unix domain socket** | Accepted | Built into Go `net/http` (zero extra deps), testable via `curl --unix-socket`, reusable for future local web UI (`T4.4`) | JSON-RPC, NDJSON |
| ADR-010 | Host Go core libraries: thin stdlib/unix `ioctl` for `uinput` FF, `flynn/noise v1.1.0`, `x/crypto`, `grandcat/zeroconf` | Accepted | Zero CGO (`CGO_ENABLED=0`), verified in `T0.1`/`T0.2`/`T0.6`/`T0.7`; `grandcat/zeroconf` supports LAN/USB interface filtering for `_thumbwave._tcp` | Third-party Go `uinput` forks; `hashicorp/mdns` |
| ADR-011 | Release versioning: **SemVer per deliverable**, independent of the wire protocol version integer; stay in `0.y.z` until the protocol is frozen and external users depend on it; Android `versionCode = major*10000 + minor*100 + patch`, never reused; no tags, changelogs, `--version` flags, or release CI before MVP (`T4.7`) | Accepted | SemVer §4 states `0.y.z` is initial development where anything may change, so an MVP is `0.1.0`, not `1.0.0`; protocol compatibility is already its own integer in `PROTOCOL.md` and must not be encoded in a product version; a monotonic `versionCode` (baseline `100` for `0.1.0`) keeps sideloaded dev builds distinguishable and Play Console rejects reused codes; release machinery before MVP is release-only work that buys nothing yet | Single lockstep repo-wide tag; starting at `0.0.z` (no MINOR bandwidth to separate features from fixes); git-SHA-only build identity |
| ADR-012 | Controller modes are described by a central `backend.Registry` of pure `ModeSpec` metadata (`Name`, `BackendName`, `UsesDSU`, `NativeMotion`, `MotionEnabled`, `HasLightbar`, `HasTouchpad`, `FallbackMode`), with backend constructors registered separately by backend name (`thumbwaved` wires `generic`/`dualsense`) | Accepted | One registry drives clamping (`generic_dsu` without a motion sink degrades to `generic`), creation-failure fallback (`dualsense`/`generic_dsu` -> `generic` with `FallbackReason`), `ServerHello.SupportedModes`, profile mode validation, and `thumbwavectl` help/validation, so adding a mode needs one `ModeSpec` plus one constructor instead of editing `if/else` chains across `profile`, `session`, `daemon`, and `thumbwavectl`. Metadata stays import-free of concrete backend packages (no cycles; `profile.OpenStore` and `thumbwavectl` work standalone), and existing `BackendFactory` overrides remain supported | Scattered mode string checks per package; registry importing concrete backends (import cycle) |
| ADR-013 | Each Player Slot owns its selected profile (`Session.profileID`); profile selection is per-slot, not global | Accepted | Fresh attaches initialize from the global active profile, superseding reconnects preserve the slot's `profileID`, client `ProfileSync` selects and `thumbwavectl profile use --slot 1..4` (0-based `slot` on `PUT /v1/profiles/active`) switch only the target slot via `Session.SelectProfile` (profileID + mode + payload applied atomically), no-slot `profile use` updates only the default for newly attaching slots, and create/delete refresh each session's own list with deleted-profile sessions falling back to `default-generic`. One phone switching profiles therefore never recreates or interrupts another player's virtual gamepad (`T4.2`) | Single global active profile broadcast to all sessions (pre-`T4.2` behavior) |
| ADR-014 | Headless Compose UI tests run on the JVM with **Robolectric 4.15.1 + `ui-test-junit4`** (test-only; `ui-test-manifest` debug-only), `@Config(sdk = [35])`, `@GraphicsMode(NATIVE)`, `isIncludeAndroidResources = true` | Accepted | All screens and shared components (`ConnectScreen`, `SettingsScreen`, `DiagnosticsScreen`, `ControllerScreen`, `ui/components/*`) get fast, emulator-free characterization tests in `src/test` (semantics queries, callback wiring, and Controller `Canvas` touch-to-snapshot wiring) that gate refactors in `just check` alongside the existing pure-JVM logic tests. Test-only dependencies never ship in the APK; the GMS QR scanner camera flow remains instrumented/device-only | Instrumented-only UI tests (emulator required, slow); pure-logic tests only (state-hoisting and UI wiring regressions stay invisible) |

## 3. Candidate Libraries

All candidates require **[VERIFY]** (maintenance status, license, feature coverage) before adoption.

### Host (Go) — Locked at `T0.8`

| Need | Selected Library / Approach |
|---|---|
| `uinput` + force feedback (Generic) | Thin pure-Go `ioctl` wrapper (`CGO_ENABLED=0`, zero external deps; proven in `T0.1`/`T0.2`/`T0.7`) |
| `uhid` (DualSense, Phase 3) | Thin pure-Go `/dev/uhid` driver (`CGO_ENABLED=0`, zero external deps; proven in `T3.1` / `ADR-007`) |
| Noise Protocol (TCP control) | `github.com/flynn/noise v1.1.0` (verified in `T0.6`) |
| Control & local API JSON | Go stdlib `encoding/json` (v1, `go 1.26.0` compatible; low-frequency control plane only — option post-MVP to bump `host/go.mod` to Go `1.27+` and migrate to stdlib `encoding/json/v2`) |
| UDP AEAD & key derivation | `golang.org/x/crypto/chacha20poly1305` and `golang.org/x/crypto/hkdf` (verified in `T0.6`) |
| QUIC / WebTransport (optional, web) | `quic-go`, `webtransport-go` |
| mDNS | `github.com/grandcat/zeroconf` (pure Go, interface filtering for LAN + USB tethering) |
| CLI | Go stdlib `flag` |
| Terminal QR code | `github.com/skip2/go-qrcode` (pure Go, `CGO_ENABLED=0`, zero transitive deps, built-in UTF-8 half-block `ToSmallString`; alternatives: `rsc.io/qr`, custom QR encoder) |
| TUI (optional) | Bubble Tea |

### Client (Kotlin)

| Need | Candidates |
|---|---|
| UI | Jetpack Compose (`Canvas` + single-surface `pointerInput` / `awaitPointerEventScope`, verified on Pixel 6a in `T0.3`) |
| Haptics | `VibrationEffect`, `Vibrator` / `VibratorManager` (API 31+), `VibrationAttributes` (API 33+), `hasAmplitudeControl()`, composition primitives (API 30+) |
| Sensors | `SensorManager` (`TYPE_GYROSCOPE`, `TYPE_ACCELEROMETER`); >200 Hz on Android 12+ requires `HIGH_SAMPLING_RATE_SENSORS` **[VERIFY Phase 2]** |
| Discovery | `NsdManager` (mDNS; use `registerServiceInfoCallback` on API 34+, serialized `resolveService` on API <34) |
| QR scanning | `com.google.android.gms:play-services-code-scanner:16.1.0` (Google Code Scanner / ML Kit: zero-permission QR scanning via Play Services; fallback: manual `thumbwave://pair?...` URI paste for devices without Google Play Services; alternatives: CameraX + ZXing requiring `CAMERA` permission) |
| App-private storage | `androidx.datastore:datastore-preferences:1.1.1` (coroutine-native Jetpack DataStore for client static X25519 keypair and paired Host list under `allowBackup="false"`, pure-JVM testable via `PreferenceDataStoreFactory`; alternatives: `SharedPreferences`, raw JSON file) |
| Noise Protocol | `org.signal.forks:noise-java:0.1.1` (Signal's Maven Central fork of `rweather/noise-java`, pure Java, zero transitive deps, MIT; verified Go ↔ Kotlin interop in `T0.6`; alternatives: vendored `rweather/noise-java`, custom Noise over Tink/Lazysodium) |
| Control JSON | `org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3` (official JetBrains Kotlin-first compile-time serializer, Apache-2.0, zero reflection; alternatives: Moshi, Gson, `org.json`) |
| UDP AEAD & HKDF | `javax.crypto.Cipher` (`ChaCha20-Poly1305`, native API 30+, fallback `"ChaCha20/Poly1305/NoPadding"`) + RFC 5869 `HKDF-SHA256` via `javax.crypto.Mac` (`HmacSHA256`, zero extra deps; verified in `T0.6`) |
| Keep screen awake & Wi-Fi | `FLAG_KEEP_SCREEN_ON` (controller screen only), `WifiManager.WifiLock` (`WIFI_MODE_FULL_LOW_LATENCY`, API 29+) |
| Kotlin style (build-only) | Gradle plugin `org.jlleitschuh.gradle.ktlint:14.2.0` pinned to ktlint `1.5.0` (`ktlintCheck` in CI, `ktlintFormat` locally; `android_studio` style + trailing commas + 120 cols in `android/.editorconfig`; not shipped in the APK; alternatives: Spotless + ktfmt, kotlinter) |
| Unit test coroutines | `org.jetbrains.kotlinx:kotlinx-coroutines-test:1.7.3` (test-only `TestDispatcher` for deterministic `SessionController` / `RumbleMixer` virtual-clock tests, matching transitive `kotlinx-coroutines-core:1.7.3`; alternatives: real-clock `Thread.sleep` tests, custom scheduler) |

## 4. Repository Structure (Proposed Monorepo)

```text
thumbwave/
├── AGENTS.md
├── GLOSSARY.md
├── docs/
│   ├── PRD.md
│   ├── ARCHITECTURE.md
│   ├── PROTOCOL.md
│   └── ROADMAP.md
├── spikes/                    # Phase 0 throwaway experiments (never imported by host/ or android/)
├── protocol/
│   └── testdata/              # shared test vectors (hex + JSON) + control schema
├── host/                      # Go module
│   ├── cmd/thumbwaved/
│   ├── cmd/thumbwavectl/
│   └── internal/
│       ├── session/           # connections, pairing, player slots, superseding
│       ├── transport/         # TCP control (Noise), UDP demuxer & AEAD
│       ├── model/             # InputState, Motion, Feedback, ClientCaps
│       ├── backend/           # generic/, dsu/, dualsense/
│       ├── profile/           # per-game profiles
│       ├── control/           # local API (Unix socket)
│       └── doctor/            # permissions, group, udev, and kernel module checks
├── android/                   # Gradle project
│   └── app/src/main/.../
│       ├── ui/                # Compose: screens, controller, layout editor
│       ├── input/             # button/stick state & multitouch mapping
│       ├── haptics/           # capability detection, RumbleMixer, UI/game arbitration
│       ├── sensors/           # gyro & accelerometer capture, calibration
│       ├── net/               # TCP/UDP transport, Noise, AEAD, mDNS discovery
│       └── session/           # session state machine, failsafe watchdog
└── web/                       # lightweight web client (P2)
```

## 5. Internal Data Model

```go
// internal/model
type ClientCaps struct {
    HasVibrator         bool
    HasAmplitudeControl bool
    Primitives          uint32
    Sensors             uint32 // bit 0 = gyro, bit 1 = accel
    MaxSensorHz         uint16
    AndroidSDK          uint16
}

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
    Seq      uint16 // logical rumble sequence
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

*(Phase 3 DualSense uses the optional `backend.TouchpadSink` interface for 2-finger touchpad contacts and maps active DualSense trigger effects on the host to finite `RUMBLE` pulses rather than adding trigger/touchpad fields to `InputState`/`Feedback`.)*

## 6. Backend & Motion Sidecar Interfaces

```go
// internal/backend
type Backend interface {
    Name() string
    // Create allocates a virtual device for the given player slot.
    // Returned errors must describe the root cause (e.g., permissions, missing module).
    Create(slot int, caps model.ClientCaps) error
    ApplyInput(s model.InputState) error
    ApplyMotion(m model.Motion) error
    // Feedback emits game-originated effects. Closed by the backend when Close() completes.
    Feedback() <-chan model.Feedback
    Close() error
}

// MotionSink is implemented by the DSU sidecar server (runs alongside Generic).
type MotionSink interface {
    ApplyMotion(slot int, m model.Motion) error
    ApplyInput(slot int, s model.InputState) error // optional button/slot state for Cemuhook
}

// TouchpadSink is optionally implemented by backends that expose a 2-finger touchpad (e.g., DualSense).
type TouchpadSink interface {
    ApplyTouchpad(t model.TouchpadState) error
}
```

Rules and kernel notes:

- `session` selects the backend from the Player Slot's selected profile (`Session.profileID`, initialized from the global active profile on fresh attach and preserved across superseding reconnects; a slot-targeted select switches only that slot, while `thumbwavectl profile use` without `--slot` changes only the default for newly attaching slots). If `Create` fails for DualSense, `session` falls back to Generic and notifies the client via `ModeChanged`. If fallback also fails, `session` emits `Error(backend_unavailable)`.
- Switching backends: send `StopAll`, emit `ModeChanged(switching=true)`, call `Close()` (waiting for `Feedback()` to close so `feedbackWriter` drains cleanly), call `Create()`, and emit `ModeChanged(switching=false)`.
- **Generic `uinput` FF kernel handshake:** Configure `ff_effects_max` (e.g., 16) at device creation and open `/dev/uinput` with `O_NONBLOCK` (using Go's netpoller/`epoll` so `Close()` cleanly unblocks reads). Continuously handle:
  - `EV_UINPUT` / `UI_FF_UPLOAD`: execute `UI_BEGIN_FF_UPLOAD`, store `ff_effect` parameters in an in-memory map keyed by `effect.id`, set `retval = 0`, execute `UI_END_FF_UPLOAD`.
  - `EV_UINPUT` / `UI_FF_ERASE`: execute `UI_BEGIN_FF_ERASE`, remove `effect.id` from the map, set `retval = 0`, execute `UI_END_FF_ERASE`.
  - `EV_FF`: resolve `effect_id` against the effect map (applying `FF_GAIN` scaling if received) and emit `Play` (`value > 0`) or `Stop` (`value == 0`) on `Feedback()`. Note: Linux `ff-core` automatically emits an extra `EV_FF` stop (`value == 0`) immediately before `UI_FF_ERASE` even if the effect is already idle (so `Stop` must be idempotent), and SDL2/Eden stops rumble by re-uploading `id=0` with `strong=0, weak=0` + `FF_PLAY` (so `FF_PLAY` with zero magnitudes must emit `Stop`).
- **Virtual device identity (VID/PID):** Verify a standard gamepad VID/PID and axis/button layout (e.g., Xbox 360-compatible `0x045e:0x028e` vs custom) in Phase 0 so SDL2/SDL3, Proton, and Steam Input map controls reliably.

## 7. Host Concurrency & Daemon Lifecycle (Go)

### Shared Daemon Goroutines
- `udpDemuxer`: single goroutine reading the shared UDP port (`47801`), looking up active sessions by `session_id`, and dispatching datagrams to the session's `dataHandler`.
- `tcpListener`: accepts Noise control connections and enforces unpaired idle timeouts.
- `localAPI`: serves CLI/TUI/GUI requests via **HTTP/JSON** over the Unix socket (`$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock`, mode `0600`; fallback `/tmp/thumbwave-$UID/` if unset; cleans up stale sockets on startup via dial-check). MVP endpoints: `POST /v1/pair`, `GET /v1/status`, `GET /v1/devices`, `DELETE /v1/devices/{id}`.

### Per-Session Goroutines
- `controlReader`: reads and dispatches TCP control messages.
- `inputApplier`: applies the latest `InputState` to the backend (and optional `MotionSink`), coalescing/dropping stale states.
- `feedbackWriter`: reads from `Backend.Feedback()` (caching last RGB/LED for `LIGHTBAR`) and sends UDP `RUMBLE` / `LIGHTBAR` updates.
- `watchdog`: monitors TCP and UDP liveness; on timeout, resets virtual input to neutral, cancels active effects, and frees the slot.

### Graceful Shutdown (`SIGINT` / `SIGTERM`)
1. Stop accepting new connections and stop mDNS advertisement.
2. Send `StopAll` and `Disconnect` to all active sessions.
3. Close all active `Backend`s (destroying `/dev/uinput` devices).
4. Close and unlink the Unix socket.

Principle: the fast data path must never block on the control path; use small buffered channels and drop stale updates rather than queuing latency.

## 8. Session State Machine

```text
Disconnected -> Handshaking -> Pairing (first time only) -> Connected -> Active
Active -> Reconnecting -> Active   (fresh TCP + Noise_IK + new UDP keys/session_id)
Active / Reconnecting -> Disconnected (timeout or Disconnect)
```

- In `Active`: player slot is assigned, virtual backend is created, and data streams are running.
- **Session superseding:** If an already-active trusted client reconnects before the host's 2 s watchdog fires, the host closes the stale session and rebinds the existing player slot and virtual gamepad to the new session without disconnecting the game.
- Transitioning to `Reconnecting` or `Disconnected`: host sends `StopAll` (if reachable) and resets virtual input to neutral; client triggers the vibration failsafe immediately.

## 9. Android Client Architecture

- **`session` (ViewModel / ForegroundService scope):** Survives configuration changes; owns the state machine, failsafe timer, and reconnect loop.
  - `onPause`: immediately stops vibration and sends neutral `InputState` (safe against transient overlays).
  - `onStop`: pauses/disconnects session cleanly and releases `WifiLock`.
- **`net` (`Dispatchers.IO`):** TCP control (Noise), UDP data (AEAD), and `NsdManager` discovery (API 34+ `registerServiceInfoCallback`, serialized `resolveService` on API <34). Acquires `WIFI_MODE_FULL_LOW_LATENCY` lock (API 29+) while active.
- **`input` (Main thread → lock-free/conflated state):** Single full-screen controller-surface `pointerInput` (`awaitPointerEventScope`) tracking pointers by `pointerId`, resetting pointers on `PointerEventType.Cancel`, applying `Modifier.systemGestureExclusion()` on edges, and updating `Canvas` without per-move Compose recomposition.
- **`haptics`:**
  - Startup capability detection (`VibratorManager` on API 31+, `Vibrator` fallback, `VibrationAttributes` on API 33+).
  - **`RumbleMixer`:** Maintains active `RumbleEffect` map by `effect_id`, handles `delay_ms` scheduling and `duration_ms` expiry, mixes overlapping effects via `max(strong)/max(weak)`, and throttles rapid motor updates (e.g., max 20–30 Hz) to prevent LRA stutter.
  - **UI-vs-game haptic arbitration:** Suppresses local UI button clicks while game rumble exceeds a configurable threshold (or re-asserts active rumble immediately after a short primitive) so button presses never silently kill ongoing game rumble.
- **`sensors` (dedicated `HandlerThread`):** Captures `TYPE_GYROSCOPE` + `TYPE_ACCELEROMETER`, converts `SensorEvent.timestamp` (ns → µs), applies bias calibration.
- **`ui`:** Jetpack Compose screens; never accesses networking directly, only observes state and emits events to `session`.
- **Required Android Manifest Permissions:** `INTERNET`, `ACCESS_NETWORK_STATE`, `VIBRATE`, `CHANGE_WIFI_MULTICAST_STATE` (mDNS), `WAKE_LOCK` (`WifiLock`), `HIGH_SAMPLING_RATE_SENSORS` (Phase 2, API 31+).

## 10. Security

- Pairing is mandatory before any input is accepted. Release builds must never include a pairing bypass.
- Control channel uses `Noise_IK_25519_ChaChaPoly_SHA256` with unpaired idle timeout and rate-limited `PairRequest`.
- UDP session keys are derived from secret key material (never solely from the public `handshake_hash`) with separate directional keys (`k_c2h`, `k_h2c`) and fresh keys on every reconnect.
- Daemon runs as an unprivileged user; `/dev/uinput` and `/dev/uhid` access is granted via documented udev rules (shipped in `T1.9`).
- Local control API listens only on a `0600` Unix domain socket.

## 11. Testing Strategy

- **Unit tests:** protocol codec (shared test vectors), `RumbleMixer`, state machine, anti-replay 4-step pipeline, out-of-order `RUMBLE` rejection, and `uinput` ioctl struct ABI sizes.
- **Host integration:** `evtest` device check + `fftest` upload/play/stop/erase verification.
- **Real devices:** 2–3 Android phones and 2–3 games/emulators.
- **Latency:** RTT/2 + host receive-to-`uinput` delta harness (avoids cross-device clock skew; see `ROADMAP.md`, `T0.4`).
- **Crypto interop:** Go ↔ Kotlin Noise handshake + derived UDP AEAD test vectors.

## 12. Open Technical Questions (Pre-`T1.10` Android Gate & Phase 3)

1. ~~`java-noise` compatibility on Android (`minSdk 30`) and Go ↔ Kotlin interop against the `T0.6` fixed test vectors~~ — **Verified in `T0.6`**: `org.signal.forks:noise-java:0.1.1` + `javax.crypto.Cipher` (`ChaCha20-Poly1305`) + `HmacSHA256` HKDF reproduced all Go fixed vectors and completed a live encrypted TCP+UDP round-trip on Pixel 6a (Android 17, API 37).
2. ~~Compose single-surface multitouch performance (`T0.3`), Wi-Fi/USB RTT table (`T0.4`), and rumble mapping + UI-vs-game arbitration (`T0.5`)~~ — **Verified in `T0.3`, `T0.4`, and `T0.5`** on Google Pixel 6a (Android 17, API 37); 2nd API 30+ phone & healthy 5 GHz Wi-Fi re-check deferred to `T1.16` MVP acceptance.
3. DualSense backend path: custom Go + `/dev/uhid` vs `inputtino` companion process (Phase 3, `T3.1`).
