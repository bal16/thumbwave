# Changelog

All notable changes to Thumbwave are documented in this file.
Per `ADR-011`, `host` (`host-v*`) and `android` (`android-v*`) deliverables are versioned independently.

## [Unreleased]

### Host (`host-v0.1.0` target)
- Pure-Go (`CGO_ENABLED=0`) `thumbwaved` daemon and `thumbwavectl` CLI.
- Virtual Xbox 360 backend (`/dev/uinput` with Force Feedback `FF_RUMBLE` / `FF_GAIN`).
- Virtual Sony DualSense backend (`/dev/uhid` USB with native IMU, 2-finger touchpad + `TP Click`, Lightbar RGB, 5 Player LEDs, adaptive trigger-to-rumble pulses, and automatic fallback to `generic`).
- Cemuhook DSU motion sidecar (`127.0.0.1:26760`) and `ProfileStore` (`profiles.json`) with live `ProfileSync`.
- `Noise_IK` TCP control, `ChaCha20-Poly1305` UDP with 128-packet anti-replay, mDNS discovery, `0600` Unix API, `99-thumbwave.rules`, `systemd --user` unit, bash/zsh completions, and `nfpm` / Arch `PKGBUILD` packaging.

### Android (`android-v0.1.0` target)
- Kotlin + Jetpack Compose (`minSdk 30`) wireless gamepad client with multitouch `Canvas`, local UI haptics, `RumbleMixer`, and vibration failsafe.
- QR & manual `thumbwave://pair?...` pairing, DataStore trust & settings persistence, and mDNS discovery.
- Gyro/accelerometer capture (`MotionProcessor`), bidirectional `ProfileSync`, DualSense touchpad + Lightbar/Player LEDs + adaptive trigger haptics toggle, and per-profile layout editor.
