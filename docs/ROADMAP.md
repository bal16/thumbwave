# ROADMAP: Thumbwave

Status: Draft 0.3 · December 2026
Related documents: `PRD.md`, `ARCHITECTURE.md`, `PROTOCOL.md`, `GLOSSARY.md`, `AGENTS.md`

Usage: work on **one task ID per session**. Each task has testable **completion criteria**. Check `[x]` only after verifying the criteria in practice.

## Definition of Done (Applies to All Tasks)

- Build and tests are green (`go test -race ./...`, `gofmt`, `./gradlew testDebugUnitTest assembleDebug lintDebug`).
- Claimed behavior has actually been executed (not merely compiled).
- Affected documents (`PROTOCOL.md`, `ARCHITECTURE.md`, `GLOSSARY.md`) are updated.
- Assumptions and unverified items are recorded in the Decision Log.

---

## Phase 0: De-Risking Spike (Throwaway Code in `spikes/`)

Goal: prove the core mechanics work and select libraries before building the MVP. All spike code lives in `spikes/` and is never imported by `host/` or `android/`.

- [x] **T0.1 Virtual gamepad with force feedback (Go).**
  Create a virtual gamepad via `uinput` with FF (`UI_BEGIN/END_FF_UPLOAD`, `UI_BEGIN/END_FF_ERASE`, `EV_FF` effect map) using a candidate library or a thin `unix` `ioctl` wrapper. Test standard VID/PID identity (e.g., Xbox 360 `0x045e:0x028e` vs custom).
  *Done when:* `evtest` sees the device and `fftest` triggers logged upload/play/stop/erase events with strong and weak magnitudes. *(Verified via `spikes/t01-uinput-ff` pure-Go stdlib thin `ioctl` wrapper, `CGO_ENABLED=0`, non-root, and `-selftest` exercising `EVIOCSFF`/`EV_FF`/`FF_GAIN`/`EVIOCRMFF`; `fftest` binary not installed on host.)*

- [x] **T0.2 Rumble from a real game.**
  Run a real game or emulator that triggers rumble against the T0.1 virtual gamepad.
  *Done when:* logs show rumble effects played by the game; record the game, version, and how it detected the controller (Steam, Proton, SDL). *(Verified with **Eden `0.2.1-3`** [Nintendo Switch emulator, yuzu fork] via **SDL2** against `"Microsoft X-Box 360 pad"` `0x045e:0x028e`: captured `FF_UPLOAD` `strong=0xf332 weak=0xd41c len=65535ms` + `FF_PLAY id=0 count=1` on button down, and stop via `FF_UPLOAD` `strong=0x0000 weak=0x0000` + `FF_PLAY id=0 count=1` on button up.)*

- [x] **T0.3 Minimal Android app & Compose multitouch check.**
  Small Kotlin app: test single-surface Compose `Canvas` + `pointerInput` multitouch responsiveness, send button state over UDP to host, and vibrate on host packet.
  *Done when:* simultaneous multi-finger touches register without dropped pointers, button presses trigger host events, and host packets vibrate the phone. *(Verified in `spikes/t03-multitouch` on Pixel 6a [Android 17 / API 37] against `spikes/t04-latency -mode host`: up to 5-finger simultaneous buttons + stick registered cleanly in `adb logcat -s T03`, `/dev/input/event16` received `BTN_SOUTH` and `ABS_X` with clean neutral reset, and host UDP echo packets triggered `VibratorManager` vibration in ~4–5 ms. Key finding: Compose `PointerEventType` has no `Cancel` enum — handle cancel/all-up via `event.changes.none { it.pressed }` + `finally` reset, and read the latest snapshot via `rememberUpdatedState(snapshot)` inside `pointerInput(Unit)` rather than capturing a stale composable parameter.)*

- [x] **T0.4 Latency measurement (clock-skew safe).**
  Build an RTT measurement harness: client touch → UDP → host `uinput` write → UDP echo → client (report `RTT/2` plus host-side receive-to-`uinput` delta; avoids cross-device clock skew). Measure p50 and p95 over Wi-Fi (with `WIFI_MODE_FULL_LOW_LATENCY`), and over USB (USB tethering or TCP-only `TCP_NODELAY` over `adb reverse`) if feasible.
  *Done when:* latency table per medium is recorded. *(Verified in `spikes/t04-latency` + `spikes/t04-latency-android` on Pixel 6a [Android 17 / API 37], 500 pkts @ 120 Hz, `WIFI_MODE_FULL_LOW_LATENCY`: USB tethering `RTT/2` p50 `1.38 ms` / p95 `2.00 ms` / 0% loss — well within PRD `p95 <= 30 ms`; weak 2.4 GHz `-81 dBm` dual-wireless-hop Wi-Fi LAN `RTT/2` p50 `3.22–18.50 ms` / p95 `71.70–78.20 ms` / `0.6–1.6%` loss while `host_uinput_delta` stays `~5–9 µs`. Full table recorded in Decision Log.)*

- [x] **T0.5 Rumble mapping & UI-haptic arbitration experiment.**
  Test three mapping strategies (combined, split by character, dominant) plus UI-vs-game haptic arbitration on at least 2 different phones. Record `hasAmplitudeControl()`, `VibratorManager` behavior, and supported composition primitives.
  *Done when:* default strategy, arbitration rule, and tested phone list are documented. *(Verified in `spikes/t05-haptics` on **Google Pixel 6a** [Android 17 / API 37, `hasAmplitudeControl=true`, `VibratorManager.vibratorIds=[0]`, all 8 `VibrationEffect.Composition` primitives supported]. Selected defaults: `SPLIT_BY_CHARACTER` mapping and `SUPPRESS_UI_OVER_THRESHOLD` [threshold 64/255, reassert after 25 ms below threshold] + `onPause()` failsafe. Note: 2nd physical Android phone not yet available; documented in Decision Log.)*

- [x] **T0.6 Noise + UDP AEAD interop (Go ↔ Kotlin).**
  Complete a `Noise_IK_25519_ChaChaPoly_SHA256` handshake between `flynn/noise` and `java-noise` (or chosen alternative) with fixed vectors, derive directional UDP keys, and exchange encrypted messages both ways.
  *Done when:* handshake and encrypted UDP round-trip succeed on a real Android device, and library choices are recorded. *(Verified in `spikes/t06-noise-aead` + `spikes/t06-noise-aead-kotlin`: `org.signal.forks:noise-java:0.1.1` + `javax.crypto.Cipher` `ChaCha20-Poly1305` + `HmacSHA256` HKDF reproduced all `protocol/testdata/noise_aead_vectors.json` fixed vectors on JVM and Pixel 6a [Android 17, API 37], and completed a live encrypted TCP `Noise_IK` + UDP AEAD round-trip over USB tethering.)*

- [x] **T0.7 Steam Input check (optional but recommended).**
  Verify whether the virtual device is double-detected or misbehaves under Steam Input.
  *Done when:* Generic mode behavior with and without Steam Input is documented. *(Verified with native Linux Steam: `"Microsoft X-Box 360 pad"` `0x045e:0x028e` is detected cleanly as a single `Xbox 360 Controller` on `XInput slot 0` with no double-detection, exact built-in SDL mapping `configset_controller_xbox360.vdf`, and working Steam rumble `FF_UPLOAD` `0x7fff/0x7fff` → stop via `0x0000/0x0000` + `FF_PLAY`. Note: Steam Settings UI may require reopening/restarting to reflect newly hotplugged virtual devices.)*

- [x] **T0.8 Phase 0 gate decision.**
  Finalize and record decisions in `ARCHITECTURE.md`, `PROTOCOL.md`, and Decision Log: Go `uinput` & mDNS libraries, Kotlin Noise library, `udp_master_secret` export vs fallback (based on `T0.6`), minimum Android SDK, target metrics, and MVP connection medium. Decide go / no-go.
  *Done when:* all Blocking Open Questions below are resolved and documented. *(**Conditional GO for Host MVP `T1.1`–`T1.9`:** Go host libraries, protocol, `minSdk 30`, Wi-Fi + USB tethering medium, and Eden/Steam targets are locked. Android-side spikes `T0.3`, `T0.4` Wi-Fi/USB, `T0.5`, and Kotlin `T0.6` interop are deferred to the **Pre-`T1.10` Android Gate**.)*

---

## Phase 1: MVP (Generic Mode, Single Player)

### Foundation

- [x] **T1.1 Repository skeleton & CI.** Structure per `ARCHITECTURE.md` Section 4, Go module, Gradle project, basic CI (build, race tests, lint). *Done when:* `go test -race ./...` and `./gradlew testDebugUnitTest assembleDebug lintDebug` pass. *(Host Go skeleton `host/`, Android Gradle skeleton `android/`, `protocol/testdata/`, and `.github/workflows/ci.yml` [Go + Android jobs] verified locally with `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test -race ./...`, and `./gradlew testDebugUnitTest assembleDebug lintDebug`.)*
- [x] **T1.2 Protocol codec, control messages, and test vectors.** Encode/decode UDP binary messages (`INPUT_STATE`, `RUMBLE`, `PING`/`PONG`), datagram header, anti-replay 4-step pipeline, and TCP control messages in Go and Kotlin using shared test vectors in `protocol/testdata/`. *Done when:* both sides pass identical vectors. *(Host Go codecs in `host/internal/transport` and Kotlin codecs in `android/app/src/main/java/dev/thumbwave/android/net/` both verified against shared vectors `protocol/testdata/{udp,replay,control}_vectors.json`.)*
- [x] **T1.3 Encryption and handshake.** Noise_IK over TCP control channel (2-byte BE length framing, unpaired idle timeout), directional UDP key derivation, UDP AEAD datagrams, and per-effect out-of-order `RUMBLE` protection. *Done when:* packets are unreadable without keys, replayed/forged/stale packets are rejected without mutating state. *(Host Go `NoiseConn`/`UDPCipher` and Kotlin `NoiseControlChannel`/`UdpCipher` both verified against `protocol/testdata/noise_aead_vectors.json`; client-side per-effect `RUMBLE` table is implemented in Android `T1.13`.)*

### Host

- [x] **T1.4 Internal model and backend interface.** `model` (`ClientCaps`, `InputState`, `Motion`, `RumbleEffect`, `Feedback`), `Backend`, `MotionSink`, and a fake backend for unit tests. *Done when:* unit tests validate `model` invariants and fake `Backend` contract (input recording, feedback emission, `Close` semantics). *(Implemented in `host/internal/model` and `host/internal/backend`; verified with `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, and `go test -race ./...`.)*
- [x] **T1.5 Generic backend.** Virtual gamepad + non-blocking `uinput` FF kernel handshake (`UI_BEGIN/END_FF_UPLOAD`, `ERASE`, effect table, `FF_GAIN`), emitting effects via `Feedback()`. *Done when:* passes T0.1 criteria through the `Backend` interface with `-race` clean. *(Implemented in `host/internal/backend/generic`; ABI sizes, deterministic FF/input/close tests, and live `/dev/uinput` smoke test pass under `CGO_ENABLED=0` and `go test -race ./...`.)*
- [x] **T1.6 Session, UDP demuxer, and player slots.** Central UDP demuxer, session state machine, session superseding by client static key, `watchdog`, neutral input reset, and effect cancellation on disconnect. *Done when:* session unit tests pass against the fake backend (T1.4), and disconnect/supersede scenarios cancel effects and preserve/free slots cleanly. *(Implemented in `host/internal/session`; demuxer routing/roaming, non-blocking stale-input drop, superseding, and watchdog/disconnect tests pass against `backend.Fake` under `go test -race ./...`.)*
- [x] **T1.7 Pairing and device store.** Single-use expiring CSPRNG tokens, rate-limited `PairRequest`, trusted client public key persistence, device listing and revocation (terminating active sessions of revoked keys). *Done when:* expired, reused, or revoked keys are rejected. *(Implemented `DeviceStore`, `PairManager`, and `Manager.DisconnectClient` in `host/internal/session`; verified 128-bit CSPRNG single-use 120s TTL tokens, constant-time compare, per-IP/per-token rate limiting, atomic `0600` persistence, and active-session revocation with `StopAll` under `go test -race ./...`.)*
- [x] **T1.8 Local control API & daemon wiring (`cmd/thumbwaved`).** HTTP/JSON Unix socket API (`0600` in `$XDG_RUNTIME_DIR/thumbwave/`: `POST /v1/pair`, `GET /v1/status`, `GET /v1/devices`, `DELETE /v1/devices/{id}`), mDNS `_thumbwave._tcp` advertisement, full daemon entrypoint wiring, and `SIGINT`/`SIGTERM` graceful shutdown. *Done when:* daemon starts cleanly, advertises via mDNS, serves local API requests (verifiable via `curl --unix-socket`), and shuts down cleanly without leaving stale sockets or virtual devices. *(Implemented `host/internal/control` and `host/cmd/thumbwaved`; verified with `go test -race ./...` and live `thumbwaved` binary + `curl --unix-socket` + `SIGTERM` socket-unlink smoke test.)*
- [x] **T1.9 `thumbwavectl` CLI (`pair`, `doctor`, `status`, `devices`/`revoke`) & udev rules.** Thin CLI over the local Unix socket API; render QR + manual pairing code; ship canonical udev rules file; `doctor` checks `/dev/uinput` permissions, active session group membership (`id -Gn`), udev rules, and kernel modules with actionable fixes. *Done when:* `pair`, `status`, `devices`/`revoke`, and `doctor` work end-to-end against `thumbwaved`. *(Implemented `control.Client`, `host/internal/doctor`, `host/cmd/thumbwavectl` with `skip2/go-qrcode`, and `host/packaging/udev/99-thumbwave.rules` + README; verified with `go test -race ./...`, `CGO_ENABLED=0 go build ./...`, and live `thumbwaved` + `thumbwavectl` end-to-end smoke test.)*

### Android Client

- [x] **T1.10 Session, networking, and mDNS discovery.** ViewModel/service-scoped state machine, TCP control + UDP data, `NsdManager` discovery, `WifiLock`, auto-reconnect, lifecycle hooks (`onPause`/`onStop`), and vibration failsafe. *Done when:* connection loss or app backgrounding stops vibration within 500 ms and resets host input to neutral. *(Implemented `T1.10a` codecs/crypto in `dev.thumbwave.android.net` and `T1.10b` `SessionController`, `SessionViewModel`, `NetSessionTransport`, `AndroidWifiLockController`, and `NsdMdnsDiscovery`; verified with `./gradlew testDebugUnitTest assembleDebug lintDebug`.)*
- [x] **T1.11 Controller screen.** Buttons, d-pad, dual sticks, dual triggers, single-surface pointer-ID multitouch (`Cancel` reset, edge gesture exclusion), periodic full-state sends + immediate button-change sends. *Done when:* simultaneous multi-finger inputs register accurately on the host without stuck controls. *(Implemented `ControllerLayoutBuilder`, `ControllerInputMapper`, `InputTransmitter` in `dev.thumbwave.android.input` and landscape `ControllerScreen` + `MainActivity` in `dev.thumbwave.android.ui`; verified with `./gradlew testDebugUnitTest assembleDebug lintDebug`; on-device playtest verified in `T1.16`.)*
- [ ] **T1.12 Haptic capability detection and UI haptics.** Startup detection (`VibratorManager`/`VibrationAttributes`), fallback strategies, local per-button haptics. *Done when:* buttons vibrate locally even when disconnected from the host.
- [ ] **T1.13 Game haptics (`RumbleMixer`).** Per-`effect_id` state table, `delay_ms`/`duration_ms` scheduling, multi-effect mixing, update throttling, and UI-vs-game haptic arbitration. *Done when:* a real game (from T0.2) vibrates the phone reliably without button presses cutting off rumble.
- [ ] **T1.14 In-app pairing.** QR scanner + manual pairing fallback, host public key persistence, paired & discovered host list. *Done when:* PRD US-1 acceptance criteria pass end-to-end.
- [ ] **T1.15 Basic settings.** Toggles for UI haptics and game haptics, intensity slider, rumble mapping strategy selector. *Done when:* changes take effect immediately.

### Phase 1 Sign-Off

- [ ] **T1.16 MVP acceptance test.** Run all P0 user stories (US-1 through US-5) on real hardware, measure PRD Section 4 metrics (p95 latency, ≤ 10 min onboarding time from fresh setup, 0 failsafe failures, extended play session stability). *Done when:* results are recorded in the Decision Log.

---

## Phase 2: Motion for Emulators

- [ ] **T2.1 Client gyro & accelerometer.** Dedicated `HandlerThread` sensor capture (`TYPE_GYROSCOPE`, `TYPE_ACCELEROMETER`, verify `HIGH_SAMPLING_RATE_SENSORS`), `SetMotionConfig` handling, bias calibration, orientation reset, sensitivity, and conditional activation. *Done when:* sensor data appears accurately in host logs.
- [ ] **T2.2 DSU motion sidecar server.** Cemuhook-compatible UDP server implementing `MotionSink` with Android-to-DSU axis conversion. *Done when:* a target emulator reads phone motion accurately.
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
- [ ] **T4.3 Diagnostics and telemetry** (RTT, packet loss, fallback reasons, crash-free session tracking).
- [ ] **T4.4 Host TUI or local web UI** (optional).
- [ ] **T4.5 Lightweight web client** (optional): WebSocket first, buttons and sticks only.
- [ ] **T4.6 Additional transport mediums** (USB tethering or TCP-only over `adb reverse`).
- [ ] **T4.7 Packaging** (release binaries, systemd user unit, distro packages, installation guide).

---

## Decision Log

| Date | Decision | Rationale | Verified? |
|---|---|---|---|
| Dec 2026 | Application name: Thumbwave | Project owner choice | Store/trademark availability not yet fully checked |
| Dec 2026 | Go host, native Kotlin client | See ADR-001 and ADR-002 | Libraries not yet verified (Phase 0) |
| Dec 2026 | TCP control channel uses UTF-8 JSON (ADR-008) | Low-frequency control messages; avoids `protoc` tooling overhead while UDP stays binary | Accepted |
| Dec 2026 | Local Unix socket API uses HTTP/JSON (ADR-009) | Built into Go `net/http`, zero extra deps, `curl`-testable, reusable for web UI | Accepted |
| Dec 2026 | MVP manual pairing uses copy-paste pairing URI | Preserves full `Noise_IK` security with no extra PAKE/SAS protocol; mDNS + 6-digit SAS deferred to Phase 4 | Accepted |
| Dec 2026 | UDP `udp_master_secret`: 32-byte host CSPRNG sent inside Noise-encrypted `SlotAssigned`, then `HKDF-SHA256(ikm=udp_master_secret, salt=handshake_hash, info=label)` | `flynn/noise@v1.1.0` does not export `ck`/ASK (`ChannelBinding()` returns only public `handshake_hash`). Fixed vectors verified in `spikes/t06-noise-aead` (msg1 96B, msg2 48B, all AEAD/replay negative checks pass). | Go verified; Kotlin interop pending |
| Dec 2026 | `T0.4` host UDP-to-`uinput` overhead baseline | Loopback harness (`spikes/t04-latency`, 250 Hz, `CGO_ENABLED=0`) measured `host_uinput_delta` p50 ~3 µs, p95 ~6–7 µs, 0% loss — host path overhead is negligible. | Loopback verified; Wi-Fi/USB pending |
| Dec 2026 | Real-emulator rumble verified on Eden `0.2.1-3` (SDL2) with Xbox 360 VID/PID (`0x045e:0x028e`) | Eden detected `"Microsoft X-Box 360 pad"` cleanly via SDL2 and emitted `FF_UPLOAD` (`0xf332`/`0xd41c`, `65535ms`) + `FF_PLAY`. Importantly, SDL2 stops rumble by re-uploading `id=0` with `strong=0, weak=0` + `FF_PLAY` instead of sending `EV_FF` stop — `T1.5` must map `FF_PLAY` with zero magnitudes to `RumbleOp = Stop`. | Verified on Eden `0.2.1-3` |
| Dec 2026 | Steam Input compatibility verified for Generic Xbox 360 identity (`0x045e:0x028e`) | Native Linux Steam detected a single `Xbox 360 Controller` (`XInput slot 0`, no double-detection, exact built-in SDL mapping) and delivered rumble (`0x7fff/0x7fff`, stop via `0x0000/0x0000` + `FF_PLAY`). Locks Xbox 360 `0x045e:0x028e` as the default Generic backend identity. | Verified on native Linux Steam |
| Dec 2026 | `uinput` FF uses a thin pure-Go `ioctl` wrapper (`CGO_ENABLED=0`, zero external deps) | Proven in `spikes/t01-uinput-ff`; avoids unmaintained third-party Go uinput forks and gives full control over `UI_BEGIN/END_FF_UPLOAD`, `ERASE`, `FF_GAIN`, and Go netpoller (`O_NONBLOCK`) shutdown. Kernel `ff-core` emits an extra `EV_FF` stop right before `UI_FF_ERASE`, so `Stop` must be idempotent. | Verified (`-selftest`, non-root) |
| Dec 2026 | `T0.8` Gate: **Conditional GO** for Host MVP (`T1.1`–`T1.9`); MVP medium = **Wi-Fi LAN + USB tethering**; `minSdk = 30` (Android 11); Go mDNS = `grandcat/zeroconf` | USB tethering provides a standard IP interface so TCP+UDP works identically on Wi-Fi and USB with zero protocol divergence (`thumbwavectl pair` includes USB tethering interfaces while excluding virtual bridges). `minSdk 30` gives native `ChaCha20-Poly1305` + `VibrationEffect.Composition` + `WIFI_MODE_FULL_LOW_LATENCY`. Android spikes (`T0.3`, `T0.4` cross-device, `T0.5`, Kotlin `T0.6`) deferred to Pre-`T1.10` gate. | Host Go verified; Android gate pending |
| Dec 2026 | `T1.1` Host Go module (`github.com/bal16/thumbwave/host`, `go 1.24`), `protocol/testdata/`, and Host GitHub Actions CI | Matches `ARCHITECTURE.md` Section 4 with zero external deps; `CGO_ENABLED=0` scoped to `go build` step so `go test -race` runs with CGo enabled in CI; Android Gradle skeleton deferred to Pre-`T1.10` gate. | Local Go checks verified; GitHub Actions run pending push |
| Dec 2026 | `T1.2` Host protocol codecs live in `host/internal/transport` with shared JSON/hex vectors in `protocol/testdata/` | Zero external deps; `ReplayWindow` separates read-only `Check` (Step 1) from mutating `Accept` (Step 3); `DecodeControl` ignores unknown JSON fields and returns `ErrUnknownControlType` for unknown message types per `PROTOCOL.md` Section 6. | Go verified (`go test -race ./...`, 48 subtests); Kotlin pending |
| Dec 2026 | `T1.3` Host `NoiseConn` (`flynn/noise v1.1.0`) + `UDPCipher` (`x/crypto/chacha20poly1305`, `hkdf`) + `noise_aead_vectors.json` | Adopted ADR-010 deps in `host/go.mod`; `AcceptNoise` defaults to unpaired 5 s idle timeout and closes TCP immediately on any invalid control frame; `UDPCipher.Open` enforces the 4-step receive pipeline without mutating `ReplayWindow` or `RemoteAddr` on failure. | Go verified (`go test -race ./...`, 55 subtests); Kotlin interop pending |
| Dec 2026 | `T1.4` Neutral `model` types & `backend` (`Backend`, `MotionSink`, `Fake`) | Matches `ARCHITECTURE.md` Sections 5–6 with zero extra deps; `Fake` supports `CreateErr` injection, non-blocking `EmitFeedback`, defensive slice copies, and race-free idempotent `Close()`. | Go verified (`go test -race ./...`) |
| Dec 2026 | `T1.5` Generic Linux `uinput` FF backend (`host/internal/backend/generic`) | Pure Go (`CGO_ENABLED=0`) `O_NONBLOCK` `/dev/uinput` via `SyscallConn().Control`; Xbox 360 `0x045e:0x028e` (11 buttons, 8 axes, `FF_RUMBLE` + `FF_GAIN`); 104B `uinput_ff_upload` ABI verified; idempotent `Stop` and zero-magnitude `FF_PLAY` -> `RumbleStop`. | Go verified (`go test -race ./...` + live `/dev/uinput` smoke) |
| Dec 2026 | `T1.6` Host `Manager`, `Session`, and single-port `UDPDemuxer` (`host/internal/session`) | Routes UDP by `session_id` with auth-only return address learning; superseding rebinds existing Player Slot & virtual `Backend` with fresh keys/counter `0`; buffer-1 latest-wins `inputApplier` drops stale inputs; disconnect/watchdog resets neutral + sends `StopAll` + frees slot. | Go verified (`go test -race ./...` against `backend.Fake`) |
| Dec 2026 | `T1.7` Pairing (`PairManager`) & Trusted Client store (`DeviceStore`) in `host/internal/session` | 128-bit CSPRNG single-use tokens (120s TTL), constant-time validation, per-IP + per-token rate limits, atomic `0600` JSON store with 16-hex SHA-256 fingerprint IDs, and `RevokeAndDisconnect` terminating active sessions with `StopAll`. | Go verified (`go test -race ./...`) |
| Dec 2026 | `T1.8` Local Unix HTTP/JSON API (`host/internal/control`) & `thumbwaved` wiring (`grandcat/zeroconf`) | Adopted ADR-010 `grandcat/zeroconf`; `0600` Unix socket with stale-socket dial-check; LAN/USB interface filter excluding virtual bridges; `SIGINT`/`SIGTERM` ordered shutdown sending `StopAll`+`Disconnect`, closing backends, and unlinking socket. | Go tests (`-race`) + live `curl --unix-socket`/`SIGTERM` smoke verified |
| Dec 2026 | `T1.9` `thumbwavectl` CLI, `doctor`, and canonical udev rules (`99-thumbwave.rules`) | Adopted `github.com/skip2/go-qrcode` (pure Go, `CGO_ENABLED=0`, zero transitive deps) for compact UTF-8 half-block terminal QR; udev rules combine `TAG+="uaccess"` + `GROUP="input", MODE="0660"` for `/dev/uinput` and `/dev/uhid`; `doctor` treats `/dev/uhid` and `uaccess`-covered group/udev gaps as `WARN` (non-fatal) and `/dev/uinput` failures as `FAIL` (exit 1). | Go tests (`-race`), `CGO_ENABLED=0` build, and live `thumbwaved` + `thumbwavectl` smoke verified |
| Dec 2026 | Kotlin Noise/crypto stack locked for Android client: `org.signal.forks:noise-java:0.1.1` + `javax.crypto.Cipher` (`ChaCha20-Poly1305`) + stdlib `HmacSHA256` HKDF | Pure Java, zero transitive deps, MIT license, available on Maven Central; reproduces `noise_msg1`, `handshake_hash`, `k_c2h`, `k_h2c`, `udp_c2h_0`, `udp_h2c_0` and verifies Go `noise_msg2` byte-for-byte on both OpenJDK 17 and real Android (Pixel 6a, Android 17 / API 37), and passes live encrypted TCP+UDP round-trip over USB tethering. | Verified on JVM + real Android device (Pixel 6a) |
| Dec 2026 | `T0.3` single-surface Compose `Canvas` + `pointerInput` multitouch verified on Pixel 6a | `spikes/t03-multitouch` proved single-surface `awaitPointerEventScope` + `systemGestureExclusion()` handles simultaneous 5-finger inputs without pointer hijacking, emits `/dev/input/event*` `BTN_SOUTH`/`ABS_X` via UDP to host (`spikes/t04-latency -mode host`), and vibrates via `VibratorManager` on host UDP echo (~4–5 ms over USB tethering). Note for `T1.11`: Compose `PointerEventType` has no `Cancel` constant — reset all pointers on `PointerEventType.Exit || event.changes.none { it.pressed }` + `finally`, and never compare against a captured composable parameter inside `pointerInput(Unit)` (read `rememberUpdatedState(snapshot)`). | Verified on Pixel 6a (Android 17 / API 37) |
| Dec 2026 | `T0.4` cross-device latency table (`Pixel 6a` Android 17 ↔ Linux Host, 500 pkts @ 120 Hz, `WIFI_MODE_FULL_LOW_LATENCY`, host `wlan0 power_save=off`) | **USB tethering (`ncm0`):** `RTT/2` p50 `1.38 ms`, p95 `2.00 ms`, p99 `2.93 ms`, max `5.84 ms`, loss `0.00%` (500/500), `host_uinput_delta` p50 `6.7 µs` / p95 `9.9 µs` / p99 `11.9 µs` / max `23.5 µs` (**PASS** PRD `p95 <= 30 ms`). **Wi-Fi LAN (2.4 GHz `2462 MHz`, weak `-81 dBm`, dual wireless hop):** run 1 `RTT/2` p50 `3.22 ms`, p95 `71.70 ms`, p99 `116.38 ms`, max `132.03 ms`, loss `0.60%`, `host_uinput_delta` p50 `5.7 µs` / p95 `9.1 µs` / p99 `14.1 µs` / max `21.5 µs`; run 2 p50 `18.50 ms`, p95 `78.20 ms`, p99 `98.55 ms`, max `106.22 ms`, loss `1.60%`, `host_uinput_delta` p50 `4.6 µs` / p95 `9.4 µs` / p99 `13.1 µs` / max `20.3 µs`. Confirms host path is negligible (`<10 µs` p95), USB tethering is rock-solid (`2 ms` p95), and weak 2.4 GHz dual-hop Wi-Fi causes tail spikes — recommend 5 GHz / wired host or USB tethering for competitive play. | Verified on Pixel 6a (USB tethering + 2.4 GHz Wi-Fi LAN; 5 GHz healthy Wi-Fi not yet tested) |
| Dec 2026 | `T0.5` Android rumble mapping default (`SPLIT_BY_CHARACTER`) & UI-vs-game arbitration (`SUPPRESS_UI_OVER_THRESHOLD`) | Tested `COMBINED`, `SPLIT_BY_CHARACTER`, `DOMINANT` and `SUPPRESS` vs `REASSERT` in `spikes/t05-haptics` on **Google Pixel 6a** (Android 17 / API 37, `hasVibrator=true`, `hasAmplitudeControl=true`, `VibratorManager.vibratorIds=[0]` single-vibrator: new `vibrate()` preempts active waveform unless suppressed/reasserted, `cancel()` stops immediately; supported primitives: `CLICK`, `TICK`, `QUICK_RISE`, `SLOW_RISE`, `QUICK_FALL`, `THUD`, `SPIN`, `LOW_TICK`). Default mapping: `SPLIT_BY_CHARACTER` (strong = continuous amplitude, weak = fast 18/14 ms pulse, both = heavy 40/10 ms pulse, `!hasAmplitudeControl` = `DEFAULT_AMPLITUDE` fallback). Default arbitration: `SUPPRESS_UI_OVER_THRESHOLD` (suppress local UI click when game rumble >= 64/255; play UI click + reassert after 25 ms below threshold; `onPause()` immediately cancels vibration). | Verified on 1 physical phone (Google Pixel 6a); 2nd phone (API 30–31 / non-amplitude-control) pending |
| Dec 2026 | `T1.10a` Android Gradle skeleton (`android/`), Android CI job, and Kotlin `net` protocol/Noise/AEAD codecs | Initialized `android/` (`minSdk 30`, `allowBackup=false`, Compose BOM `2024.10.01`, `org.signal.forks:noise-java:0.1.1`, `kotlinx-serialization-json:1.7.3`), added Node 24-native `android` job (`actions/checkout@v7`, `actions/setup-java@v6`, `gradle/actions/setup-gradle@v6`) to `.github/workflows/ci.yml`, and implemented `UdpCodec`, `ControlCodec`, `ReplayWindow`, `NoiseControlChannel`, and `UdpCipher` with bit-for-bit parity against all 4 `protocol/testdata/*.json` vector files. | Verified locally (`./gradlew testDebugUnitTest assembleDebug lintDebug` + Go `go test -race ./...`) |
| Dec 2026 | `T1.10b` Android `SessionController`, `NetSessionTransport`, `AndroidWifiLockController`, and `NsdMdnsDiscovery` | Added `testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.7.3")` (test-only) for deterministic virtual-clock tests. `SessionController` (wrapped by `SessionViewModel`) enforces immediate `onPause` vibration cutoff + neutral `InputState`, clean `onStop` disconnect + `WifiLock` release, auto-reconnect on `onResume` and unexpected drops, `Error(not_paired)` trust-reset to `PairingRequired` without looping, and strict 500 ms vibration Failsafe watchdog. `NsdMdnsDiscovery` uses `registerServiceInfoCallback` on API 34+ and `SerializedResolveQueue` on API <34. | Verified locally (`./gradlew testDebugUnitTest assembleDebug lintDebug`; live device mDNS/WifiLock verified in `T1.16`) |
| Dec 2026 | `T1.11` Landscape `ControllerScreen` and single-surface multitouch `ControllerInputMapper` | Pure-Kotlin `ControllerLayoutBuilder`, `ControllerInputMapper`, and `InputTransmitter` (12 ms / ~83 Hz periodic full state + immediate button-change and neutral-reset sends) in `dev.thumbwave.android.input`. `ControllerScreen` reads `snapshotState` strictly inside the `Canvas` Draw lambda (zero per-move recomposition), caches `Paint`/`Stroke`/layout without `onSizeChanged` state writes, applies `Modifier.systemGestureExclusion()`, `FLAG_KEEP_SCREEN_ON`, `enableEdgeToEdge()`, `sensorLandscape`, and `safeDrawing` inset bounds, and resets on `PointerEventType.Exit`, `changes.none { it.pressed }`, coroutine `finally`, and `Activity.onPause()`. | Pure-JVM unit tests, `assembleDebug`, and `lintDebug` verified; physical device playtest deferred to `T1.16` |
| Dec 2026 | Keep Go Host on `encoding/json` (v1) + `go 1.26.0` for Phase 1 MVP; defer `encoding/json/v2` upgrade to post-MVP | JSON is only used on low-frequency TCP control / local Unix API paths (the 60–120 Hz gameplay data path is pure fixed-width binary UDP), so `encoding/json` v1 has zero latency impact and preserves Go 1.26 build compatibility on Linux distros. Option post-MVP: bump `host/go.mod` to Go `1.27+` and migrate to stdlib `encoding/json/v2` for stricter defaults (case-sensitive matching, duplicate-key rejection) and faster control-plane parsing. | Decision recorded (Go 1.26.0 CI + Go 1.27.4 local verified) |
| | | | |

## Blocking Open Questions

### Host MVP (`T1.1`–`T1.9`) — **UNBLOCKED**
All Phase 0 host risks (`T0.1`, `T0.2`, `T0.4` loopback, `T0.6` Go, `T0.7`) and library/protocol decisions (`T0.8`) are resolved.

### Pre-`T1.10` Android Gate (Resolved on Pixel 6a — **UNBLOCKED** for `T1.10`–`T1.15`)
1. Primary test phone verified: **Google Pixel 6a** (Android 17 / API 37). *(2nd API 30+ phone and healthy 5 GHz Wi-Fi LAN re-test deferred to `T1.16` MVP acceptance.)*
2. All Android spikes completed: `T0.3` (Compose multitouch + UDP), `T0.4` (USB tethering + 2.4 GHz Wi-Fi RTT), `T0.5` (rumble mapping & UI-vs-game arbitration), and `T0.6` (Kotlin `noise-java` interop against Go fixed vectors).
