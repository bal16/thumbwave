# Technical Spikes

This directory holds throwaway Phase 0 (`T0.1`–`T0.6`) and Phase 3 (`T3.1`) feasibility prototypes used to validate Linux virtual input/FF, Android multitouch, LAN latency, Android haptics, Noise/AEAD interop, and DualSense `/dev/uhid` before production implementation:

- `t01-uinput-ff/` — Linux `/dev/uinput` virtual gamepad + force-feedback (`FF_RUMBLE`) spike (Go)
- `t03-multitouch/` — Compose `Canvas` + `pointerInput` pointer-ID multitouch spike (Android)
- `t04-latency/`, `t04-latency-android/` — Unencrypted LAN UDP input & rumble latency measurement harness (Go + Android)
- `t05-haptics/` — Android `VibratorManager`/`Vibrator` capability probe & dual-motor mapping spike (Android)
- `t06-noise-aead/`, `t06-noise-aead-kotlin/` — `Noise_IK_25519_ChaChaPoly_SHA256` + UDP AEAD cross-language interop spike (Go + Kotlin)
- `t31-uhid-dualsense/` — Pure-Go `/dev/uhid` Sony DualSense USB (`054c:0ce6`) spike for `T3.1` / `ADR-007` (Go)

Code in `spikes/` is throwaway and must never be imported by `host/` or `android/`. See `docs/ROADMAP.md` for spike outcomes and decisions.
