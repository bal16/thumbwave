# ROADMAP: Thumbwave

Status: Draft 0.2 · December 2026
Related documents: `PRD.md`, `ARCHITECTURE.md`, `PROTOCOL.md`, `AGENTS.md`

Usage: work on **one task ID per session**. Each task has testable **completion criteria**. Check `[x]` only after verifying the criteria in practice.

## Definition of Done (Applies to All Tasks)

- Build and tests are green.
- Claimed behavior has actually been executed (not merely compiled).
- Affected documents (`PROTOCOL.md`, `ARCHITECTURE.md`) are updated.
- Assumptions and unverified items are recorded in the Decision Log.

---

## Phase 0: De-Risking Spike (Throwaway Code Allowed)

Goal: prove the core mechanics work and select libraries before building the MVP. Spike code may be discarded.

- [ ] **T0.1 Virtual gamepad with force feedback (Go).**
  Create a virtual gamepad via `uinput` with FF capabilities using a candidate library (see `ARCHITECTURE.md` Section 3) or a thin `ioctl` wrapper; log upload, play, stop, and erase cycles. Test standard VID/PID identity (e.g., Xbox 360-compatible vs custom).
  *Done when:* `evtest` sees the device and `fftest` triggers logged FF events with strong and weak magnitudes.

- [ ] **T0.2 Rumble from a real game.**
  Run a real game or emulator that triggers rumble against the T0.1 virtual gamepad.
  *Done when:* logs show rumble effects played by the game; record the game, version, and how it detected the controller (Steam, Proton, SDL).

- [ ] **T0.3 Minimal Android app.**
  Small Kotlin app: send one button over UDP to the host, and vibrate when receiving a packet from the host.
  *Done when:* pressing the button on the phone triggers an event on the host, and a host command vibrates the phone.

- [ ] **T0.4 Latency measurement.**
  Build a measurement harness: timestamp on touch (client), receive timestamp (host), and virtual device event timestamp. Measure p50 and p95 over Wi-Fi, and over USB if feasible.
  *Done when:* latency table per medium is recorded. Note: `adb reverse` forwards TCP only, so USB requires either USB tethering (for UDP) or a TCP-only `TCP_NODELAY` test over `adb reverse`.

- [ ] **T0.5 Rumble mapping experiment.**
  Test three mapping strategies (combined, split by character, dominant) on at least 2 different phones. Record `hasAmplitudeControl()` and supported composition primitives.
  *Done when:* default strategy recommendation and tested phone list are documented.

- [ ] **T0.6 Noise + UDP AEAD interop (Go ↔ Kotlin).**
  Complete a `Noise_IK_25519_ChaChaPoly_SHA256` handshake between `flynn/noise` and `java-noise` (or chosen alternative) with fixed vectors, derive directional UDP keys, and exchange encrypted messages both ways.
  *Done when:* handshake and encrypted UDP round-trip succeed on a real Android device, and library choices are recorded.

- [ ] **T0.7 Steam Input check (optional but recommended).**
  Verify whether the virtual device is double-detected or misbehaves under Steam Input.
  *Done when:* Generic mode behavior with and without Steam Input is documented.

- [ ] **T0.8 Phase 0 gate decision.**
  Update ADRs, target metrics (latency, transmit rate, timeouts), minimum Android SDK, and MVP connection medium; decide go / no-go.
  *Done when:* `ARCHITECTURE.md`, `PROTOCOL.md`, and Decision Log are updated.

---

## Phase 1: MVP (Generic Mode, Single Player)

### Foundation

- [ ] **T1.1 Repository skeleton.** Structure per `ARCHITECTURE.md` Section 4, Go module, Gradle project, basic CI (build + test). *Done when:* `go test ./...` and `./gradlew test` pass.
- [ ] **T1.2 Protocol codec and test vectors.** Encode/decode `INPUT_STATE`, `RUMBLE`, `PING`/`PONG`, datagram header, and anti-replay window in Go and Kotlin using shared test vectors. *Done when:* both sides pass identical vectors.
- [ ] **T1.3 Encryption and handshake.** Noise over TCP control channel, directional UDP key derivation, UDP AEAD datagrams, and out-of-order `RUMBLE` protection. *Done when:* packets are unreadable without keys and replayed/stale packets are rejected.

### Host

- [ ] **T1.4 Internal model and backend interface.** `model`, `Backend`, and a fake backend for unit tests. *Done when:* session tests run cleanly against the fake backend.
- [ ] **T1.5 Generic backend.** Virtual gamepad + non-blocking FF event loop, emitting effects via `Feedback()`. *Done when:* passes T0.1 criteria through the `Backend` interface.
- [ ] **T1.6 Session and player slots.** State machine, `watchdog`, slot allocation, neutral input reset, and effect cancellation on disconnect. *Done when:* disconnecting a client cancels active effects, resets inputs, and frees the slot.
- [ ] **T1.7 Pairing and device store.** Single-use expiring tokens, trusted client public key storage, device listing and revocation. *Done when:* expired or reused tokens are rejected.
- [ ] **T1.8 `thumbwavectl pair` and `doctor`.** Render QR + manual code in terminal; check `/dev/uinput` permissions, active session group membership (`id -Gn`), udev rules, and kernel modules with actionable fixes. *Done when:* `doctor` accurately diagnoses missing permissions and shows fix steps.
- [ ] **T1.9 Local control API.** Unix socket (`0600` in `$XDG_RUNTIME_DIR/thumbwave/`) for status and commands. *Done when:* `thumbwavectl status` displays active sessions.

### Android Client

- [ ] **T1.10 Session and networking.** State machine, TCP control + UDP data, auto-reconnect, lifecycle hooks (`onPause`/`onStop`), and vibration failsafe. *Done when:* connection loss or app backgrounding stops vibration within the failsafe timeout.
- [ ] **T1.11 Controller screen.** Buttons, d-pad, dual sticks, dual triggers, pointer-ID multitouch, periodic full-state sends + immediate button-change sends. *Done when:* simultaneous multi-finger inputs register accurately on the host.
- [ ] **T1.12 Haptic capability detection and UI haptics.** Startup detection, fallback strategies, local per-button haptics. *Done when:* buttons vibrate locally even when disconnected from the host.
- [ ] **T1.13 Game haptics.** Map `RUMBLE` to phone vibration per selected strategy, with update throttling to prevent vibrator stutter. *Done when:* a real game (from T0.2) vibrates the phone reliably.
- [ ] **T1.14 In-app pairing.** QR scanner (with manual code fallback), host public key persistence, paired host list. *Done when:* PRD US-1 acceptance criteria pass end-to-end.
- [ ] **T1.15 Basic settings.** Toggles for UI haptics and game haptics, intensity slider, rumble mapping strategy selector. *Done when:* changes take effect immediately.

### Phase 1 Sign-Off

- [ ] **T1.16 MVP acceptance test.** Run all P0 user stories (US-1 through US-5) on real hardware and measure PRD Section 4 metrics. *Done when:* results are recorded in the Decision Log.

---

## Phase 2: Motion for Emulators

- [ ] **T2.1 Client gyro & accelerometer.** Capture sensors, transmit `MOTION`, bias calibration, orientation reset, sensitivity, and conditional activation (e.g., hold-to-aim). *Done when:* sensor data appears accurately in host logs.
- [ ] **T2.2 DSU motion server.** Cemuhook-compatible UDP server with Android-to-DSU axis conversion. *Done when:* a target emulator reads phone motion accurately.
- [ ] **T2.3 Generic + DSU mode and emulator presets.** *Done when:* per-game presets can be selected and persisted.
- [ ] **T2.4 Per-game profiles.** Host storage and synchronization to client via `ProfileSync`. *Done when:* switching profiles updates mode and settings.

---

## Phase 3: DualSense

- [ ] **T3.1 DualSense backend decision** (custom Go + `/dev/uhid` vs `inputtino` companion process). *Done when:* ADR-007 is closed with rationale.
- [ ] **T3.2 DualSense backend: input and rumble.** *Done when:* games recognize the virtual DualSense and rumble reaches the phone.
- [ ] **T3.3 Gyro, touchpad, lightbar, player LEDs.** *Done when:* each feature is verified in at least one game or emulator.
- [ ] **T3.4 Adaptive trigger-to-vibration mapping** (optional, toggleable).
- [ ] **T3.5 Technical fallback to Generic** when DualSense device creation fails, reporting the root cause to the client.

---

## Phase 4: Polish

- [ ] **T4.1 Layout editor** with per-profile persistence.
- [ ] **T4.2 Multiplayer** (multiple phones, multiple virtual slots).
- [ ] **T4.3 Diagnostics and telemetry** (RTT, packet loss, fallback reasons).
- [ ] **T4.4 Host TUI or local web UI** (optional).
- [ ] **T4.5 Lightweight web client** (optional): WebSocket first, buttons and sticks only.
- [ ] **T4.6 Additional transport mediums** (USB tethering or TCP-over-`adb reverse`).
- [ ] **T4.7 Packaging** (binaries, systemd user unit, udev rules, installation guide).

---

## Decision Log

| Date | Decision | Rationale | Verified? |
|---|---|---|---|
| Dec 2026 | Application name: Thumbwave | Project owner choice | Store/trademark availability not yet fully checked |
| Dec 2026 | Go host, native Kotlin client | See ADR-001 and ADR-002 | Libraries not yet verified (Phase 0) |
| | | | |

## Blocking Open Questions

1. First target game and emulator.
2. MVP connection medium (Wi-Fi vs USB).
3. Available test phones (at least 2 models).
4. Minimum Android SDK version.
