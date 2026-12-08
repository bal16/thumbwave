# Phase 0 Technical Spikes

This directory holds throwaway Phase 0 feasibility prototypes (`T0.1`–`T0.6`) used to validate Linux virtual input/FF, Android multitouch, LAN latency, Android haptics, and Noise/AEAD interop before Phase 1 implementation:

- `t01-uinput-ff/` — Linux `/dev/uinput` virtual gamepad + force-feedback (`FF_RUMBLE`) spike (Go)
- `t03-multitouch/` — Compose `Canvas` + `pointerInput` pointer-ID multitouch spike (Android)
- `t04-latency/`, `t04-latency-android/` — Unencrypted LAN UDP input & rumble latency measurement harness (Go + Android)
- `t05-haptics/` — Android `VibratorManager`/`Vibrator` capability probe & dual-motor mapping spike (Android)
- `t06-noise-aead/`, `t06-noise-aead-kotlin/` — `Noise_IK_25519_ChaChaPoly_SHA256` + UDP AEAD cross-language interop spike (Go + Kotlin)

Code in `spikes/` is throwaway and must never be imported by `host/` or `android/`. See `docs/ROADMAP.md` for spike outcomes and decisions.
