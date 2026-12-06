# PRD: Thumbwave

Status: Draft 0.3 · December 2026
Related documents: `ARCHITECTURE.md`, `PROTOCOL.md`, `ROADMAP.md`, `GLOSSARY.md`, `AGENTS.md`

## 1. Summary

Thumbwave turns an Android phone into a wireless game controller for Linux PCs with **bidirectional haptics**: in-game rumble is delivered back to the phone, every on-screen button provides immediate tactile feedback, and motion data (gyro/accelerometer) is streamed to the host. Users can choose how the virtual controller appears to games (Generic/Xbox-style, DualSense, or Generic + a DSU motion server for emulators).

Component names:

| Component | Name |
|---|---|
| Android app | Thumbwave |
| Linux host daemon (Go) | `thumbwaved` |
| Host CLI | `thumbwavectl` |

## 2. Problem and Opportunity

- A physical controller is not always available, whereas a phone is always on hand.
- Existing phone gamepad apps typically focus on on-screen buttons and occasionally gyro. Touchscreens feel flat without local button feedback and without in-game rumble returning to the device.
- Differentiating hypothesis: **in-game rumble forwarded to the phone** plus **local per-button UI haptics** and selectable per-game controller modes. This hypothesis has not yet been verified against all competitors (see Section 11).

## 3. Target Users

| Persona | Needs |
|---|---|
| P1: Linux PC gamer (Steam/Proton, native games) | A backup controller without buying extra hardware, with rumble support |
| P2: Emulator user (e.g., Nintendo systems) | Gyro aiming via DSU, plus standard buttons and rumble |

For early versions, users are assumed to be comfortable following a Linux installation and permissions setup guide (not purely non-technical users).

## 4. Goals and Success Metrics

The following numbers are **initial targets** to be validated in Phase 0 and adjusted based on measurements.

| Metric | Target |
|---|---|
| Touch-to-host-event latency (healthy local Wi-Fi), p95 | ≤ 30 ms |
| In-game rumble delivered to phone | Works in at least 3 distinct games or emulators |
| Time from host + app install to playing | ≤ 10 minutes (via QR pairing) |
| Phone stuck vibrating after disconnect | 0 occurrences in testing (failsafe) |
| Crash-free sessions | ≥ 99% |

## 5. Scope

### In MVP (Phase 1)

Single player, Generic mode (Xbox 360 identity `0x045e:0x028e`), **Wi-Fi LAN and USB tethering** transport, QR/manual pairing with encryption, basic controller layout (`minSdk 30` / Android 11+), local UI haptics, in-game rumble forwarded to the phone, vibration failsafe, and a host readiness check (`thumbwavectl doctor`).

### Post-MVP

Gyro via DSU (Phase 2), DualSense mode (Phase 3), per-game profiles (Phase 2), layout editor (Phase 4), multiplayer (Phase 4), lightweight web client (Phase 4), host TUI/GUI (Phase 4).

### Out of Scope

- Non-Linux hosts, non-Android native clients.
- Video or audio game streaming to the phone.
- Physical adaptive trigger resistance (approximated only via vibration patterns).
- Mouse and keyboard emulation (future candidate).

## 6. Feature List and Priorities

P0 = MVP (Phase 1), P1 = Post-MVP core (Phases 2–3), P2 = Polish / optional (Phase 4).

| ID | Feature | Priority | Target Phase |
|---|---|---|---|
| F01 | QR code or manual code pairing with encryption | P0 | Phase 1 |
| F02 | Controller layout: buttons, d-pad, dual sticks, dual triggers, multitouch | P0 | Phase 1 |
| F03 | Local UI haptics for every on-screen button | P0 | Phase 1 |
| F04 | In-game rumble forwarded from host to phone | P0 | Phase 1 |
| F05 | Phone haptic capability detection and fallback | P0 | Phase 1 |
| F06 | Vibration failsafe on connection loss or app backgrounding | P0 | Phase 1 |
| F07 | `thumbwavectl doctor`: check permissions, group membership, and kernel modules | P0 | Phase 1 |
| F08 | Gyro and accelerometer streaming, bias calibration, sensitivity | P1 | Phase 2 |
| F09 | DSU (Cemuhook) motion server for emulators | P1 | Phase 2 |
| F10 | Per-game profiles and mode presets | P1 | Phase 2 |
| F11 | DualSense mode (gyro, touchpad, lightbar, player LEDs) | P1 | Phase 3 |
| F12 | Custom layout editor | P2 | Phase 4 |
| F13 | Multiplayer (multiple phones, multiple virtual slots) | P2 | Phase 4 |
| F14 | Lightweight web client | P2 | Phase 4 |
| F15 | Host TUI and/or local web GUI | P2 | Phase 4 |

## 7. User Stories and Acceptance Criteria

**US-1 Pairing.** As a player, I want to pair my phone with my PC via QR code so I don't have to type network addresses manually.
- Given the host daemon is running, when I run `thumbwavectl pair`, the terminal displays a short-lived QR code and a fallback manual code.
- When I scan it in the app, the phone connects and is assigned Player 1.
- Expired or already-used tokens are rejected with a clear error message.

**US-2 Playing.** As a player, I want on-screen buttons and sticks to be recognized by games as a real controller.
- When I press button A, the game receives button A within the target latency.
- Multiple fingers can operate multiple controls simultaneously without interference.

**US-3 Rumble.** As a player, I want to feel in-game rumble on my phone.
- When a game plays a rumble effect, the phone vibrates according to the selected mapping strategy.
- When the game stops the effect, vibration stops promptly.

**US-4 Disconnect safety.** As a player, I never want my phone stuck vibrating if the connection drops or I leave the app.
- When no message arrives from the host within the failsafe timeout, or the app moves to the background, all vibration stops immediately.
- On disconnect or backgrounding, neutral input (no buttons pressed, sticks centered) is applied on the host.

**US-5 Ready to use.** As a new user, I want to know what is missing on my Linux setup.
- When `/dev/uinput` permissions, udev rules, or active session group membership are misconfigured, `thumbwavectl doctor` explains what is wrong and how to fix it.

**US-6 Gyro for emulators (Phase 2).** As an emulator user, I want my phone to provide motion input.
- When the emulator is configured to use Thumbwave's DSU server, phone movement is read accurately as gyro/accelerometer input.

## 8. Core Flows

1. **Host setup:** Install `thumbwaved` and `thumbwavectl`, run `thumbwavectl doctor`, follow permission setup instructions if needed, and start the user service.
2. **Pairing:** Run `thumbwavectl pair` to display a QR code (and manual code). The app scans it, completes the encrypted handshake, and stores the host's public key.
3. **Playing:** Open Thumbwave, select a paired host, and enter the controller screen. Select mode and profile.
4. **Disconnect and reconnect:** The app stops vibration, shows connection status, and attempts automatic reconnection.
5. **Mode switching:** Recommended before launching a game, as switching backends recreates the virtual gamepad device.

## 9. App Screens & Host CLI

| Screen | Contents |
|---|---|
| Connect | Paired host list, LAN-discovered hosts, Scan QR button, manual code entry, connection status |
| Controller | Active layout, latency and mode indicator, quick settings button |
| Settings | UI haptics toggle, game haptics toggle, rumble mapping strategy, intensity scale, gyro settings |
| Profiles & Layouts | Profile list, layout editor (Phase 4) |
| Diagnostics | Detected phone haptic capabilities, available sensors, vibration test bench, packet loss/RTT |

Host CLI (`thumbwavectl`): `doctor`, `pair`, `devices`, `status`, `profiles`, `logs`.

## 10. Non-Functional Requirements

- **Latency:** Touch-to-host-event p95 ≤ 30 ms on healthy local Wi-Fi (validated in Phase 0).
- **Input rate:** Periodic full-state updates at 60–120 Hz plus immediate transmission on button state changes.
- **Responsiveness:** Local UI haptics must never block on or wait for the network.
- **Failsafe:** Client stops all vibration within 500 ms of losing host contact; host cancels active effects and resets input to neutral within 2 s of losing client contact.
- **Resilience:** Graceful handling of packet loss, jitter, and Wi-Fi roaming without crashing or leaving stuck buttons/rumble.
- **Security:** Mandatory pairing; all non-handshake traffic must be encrypted and authenticated; no pairing bypass in release builds.
- **Setup repeatability:** Documented, non-root installation via udev rules and a systemd user service.
- **Battery:** Keep screen awake only on the active controller screen; avoid unnecessary sensor polling when gyro is disabled.

## 11. Competitors (Initial Research — Needs Verification)

| Product | Notes |
|---|---|
| PocketPad | Android phone as a Bluetooth HID gamepad |
| VeloPad | PC gamepad with gyro, virtual DualShock 4 (per Play Store listing) |
| VirtualGamePad Mobile | Open source, supports Windows and Linux PCs, free |
| DroidJoy | Paid commercial app with similar functionality |
| Remote Gamepad, GamePad Controller | Generic virtual gamepad apps |

It has not yet been verified whether competitors forward in-game rumble back to the phone. Test directly before making comparative claims.

## 12. Assumptions and Risks

| Risk | Mitigation |
|---|---|
| Most phones have a single vibration motor; rumble will not match a physical controller | Selectable mapping strategies; test across multiple phone models |
| Wi-Fi latency and jitter | Measure in Phase 0; prepare USB option (USB tethering or TCP-over-`adb reverse`) |
| Go uinput force-feedback libraries are small community projects | Pin versions, verify in Phase 0, fall back to a thin custom `ioctl` wrapper if needed |
| No mature Go library for DualSense `uhid` emulation | Decide in Phase 3: custom Go + `uhid` vs companion process based on `inputtino` |
| Steam Input and SDL controller mapping quirks | Test virtual device VID/PID and mapping with and without Steam Input in Phase 0 |
| `/dev/uinput` and `/dev/uhid` permissions | `thumbwavectl doctor`, clear udev/group setup guide, automatic fallback to Generic |

## 13. Open Decisions

Resolved at `T0.8`:
- Target emulator/game #1: **Eden `0.2.1-3`** + **Steam** (verified).
- MVP connection medium: **Wi-Fi LAN + USB tethering** (same TCP+UDP protocol).
- Minimum Android SDK: **API 30 (Android 11)**.

Remaining open:
1. Default rumble mapping strategy and UI-vs-game haptic arbitration rule (resolved in `T0.5` before `T1.10`).
2. Behavior when switching controller mode while a game is running (Phase 2/3).
3. Priority of the lightweight web client and any future iOS client (Phase 4).
