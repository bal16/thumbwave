# Thumbwave Android Client (`android/`)

Native Kotlin + Jetpack Compose Android client (`minSdk 30` / Android 11+, `targetSdk`/`compileSdk 35`, `allowBackup="false"`).

## Requirements

- **JDK 17**
- **Android SDK 35** (`ANDROID_HOME` / `ANDROID_SDK_ROOT` configured)

## Build, Test & Lint

```bash
./gradlew testDebugUnitTest assembleDebug lintDebug
```

Pure-JVM unit tests cover session/transport/mDNS, `ControllerInputMapper`/`ControllerLayoutBuilder`/`InputTransmitter`, `HapticCapabilities`/`UiHapticsEngine`/`RumbleMixer`, and bit-for-bit parity against all four shared vector files in `../protocol/testdata/`:
- `udp_vectors.json`
- `control_vectors.json`
- `replay_vectors.json`
- `noise_aead_vectors.json`

## Package Structure (`dev.thumbwave.android`)

| Package | Status | Responsibility |
|---|---|---|
| `net/` | Implemented (`T1.10a`–`T1.10b`) | `UdpCodec`, `ControlCodec`, `ReplayWindow` (128-packet 4-step anti-replay), `NoiseControlChannel` (`Noise_IK_25519_ChaChaPoly_SHA256`, 2-byte BE framing), `UdpCipher` (`HKDF-SHA256` + `ChaCha20-Poly1305`), `NetSessionTransport`, `AndroidWifiLockController`, `NsdMdnsDiscovery` |
| `session/` | Implemented (`T1.10b`) | `SessionController`, `SessionViewModel`, `SessionState` state machine, 500 ms vibration failsafe, lifecycle hooks (`onPause`/`onStop`/`onResume`), auto-reconnect, `Error(not_paired)` recovery |
| `input/` | Implemented (`T1.11`) | `ControllerLayoutBuilder`, `ControllerInputMapper` (single-surface pointer-ID multitouch), `InputTransmitter` (60–120 Hz + immediate button changes) |
| `haptics/` | Implemented (`T1.12`–`T1.13`) | Startup capability detection (`HapticCapabilities`, `AndroidHapticPlatform`), local UI haptics (`UiHapticsEngine`), and `RumbleMixer` (`SPLIT_BY_CHARACTER` + `SUPPRESS_UI_OVER_THRESHOLD`) |
| `ui/` | In Progress (`T1.11` done; `T1.14`–`T1.15` planned) | Landscape Jetpack Compose `ControllerScreen` (`Canvas` + `pointerInput`), pairing, and settings screens |
| `sensors/` | Planned (Phase 2) | Gyro & accelerometer capture for DSU / DualSense |

## Key Dependencies

- **Jetpack Compose** (`androidx.compose:compose-bom:2024.10.01`, `activity-compose`, `ui`, `material3`)
- **Noise Protocol:** `org.signal.forks:noise-java:0.1.1` (pure Java, MIT, zero transitive dependencies)
- **Control JSON:** `org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3`
- **UDP AEAD & HKDF:** Android/JDK `javax.crypto.Cipher` (`ChaCha20-Poly1305`, with `ChaCha20/Poly1305/NoPadding` fallback) and `javax.crypto.Mac` (`HmacSHA256`)

See [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) and [../docs/ROADMAP.md](../docs/ROADMAP.md) for design decisions and upcoming Android milestones.
