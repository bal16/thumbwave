# Thumbwave Android Client (`android/`)

Native Kotlin + Jetpack Compose Android client (`minSdk 30` / Android 11+, `targetSdk`/`compileSdk 35`, `allowBackup="false"`).

## Requirements

- **JDK 17**
- **Android SDK 35** (`ANDROID_HOME` / `ANDROID_SDK_ROOT` configured)

## Build, Test & Lint

```bash
./gradlew ktlintCheck testDebugUnitTest assembleDebug lintDebug
./gradlew ktlintFormat   # auto-fix Kotlin style (rules in .editorconfig)
```

Pure-JVM unit tests cover session/transport/mDNS/pairing/DataStore, `ControllerInputMapper`/`ControllerLayoutBuilder`/`InputTransmitter`, `HapticCapabilities`/`UiHapticsEngine`/`RumbleMixer`, and bit-for-bit parity against all four shared vector files in `../protocol/testdata/`:
- `udp_vectors.json`
- `control_vectors.json`
- `replay_vectors.json`
- `noise_aead_vectors.json`

## Package Structure (`dev.thumbwave.android`)

| Package | Status | Responsibility |
|---|---|---|
| `net/` | Implemented (`T1.10a`–`T1.10b`) | `UdpCodec`, `ControlCodec`, `ReplayWindow` (128-packet 4-step anti-replay), `NoiseControlChannel` (`Noise_IK_25519_ChaChaPoly_SHA256`, 2-byte BE framing), `UdpCipher` (`HKDF-SHA256` + `ChaCha20-Poly1305`), `NetSessionTransport`, `AndroidWifiLockController`, `NsdMdnsDiscovery` |
| `session/` | Implemented (`T1.10b`, `T1.14`) | `SessionController`, `SessionViewModel`, `PairingUriParser`, `DataStoreClientStore` (`TrustStore`), `ConnectUiMapper`, 500 ms vibration failsafe, lifecycle hooks, auto-reconnect |
| `input/` | Implemented (`T1.11`) | `ControllerLayoutBuilder`, `ControllerInputMapper` (single-surface pointer-ID multitouch), `InputTransmitter` (60–120 Hz + immediate button changes) |
| `haptics/` | Implemented (`T1.12`–`T1.13`) | Startup capability detection (`HapticCapabilities`, `AndroidHapticPlatform`), local UI haptics (`UiHapticsEngine`), and `RumbleMixer` (`SPLIT_BY_CHARACTER` + `SUPPRESS_UI_OVER_THRESHOLD`) |
| `ui/` | In Progress (`T1.11`, `T1.14` done; `T1.15` planned) | Landscape `ControllerScreen` (`Canvas` + `pointerInput`), `ConnectScreen` (QR + manual pairing, paired & mDNS Hosts), and upcoming settings screen |
| `sensors/` | Planned (Phase 2) | Gyro & accelerometer capture for DSU / DualSense |

## Key Dependencies

- **Jetpack Compose** (`androidx.compose:compose-bom:2024.10.01`, `activity-compose`, `ui`, `material3`)
- **Noise Protocol:** `org.signal.forks:noise-java:0.1.1` (pure Java, MIT, zero transitive dependencies)
- **Control JSON:** `org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3`
- **Persistence:** `androidx.datastore:datastore-preferences:1.1.1` (app-private X25519 keypair & paired Host list)
- **QR Scanner:** `com.google.android.gms:play-services-code-scanner:16.1.0` (zero-permission ML Kit scanner + manual URI paste fallback)
- **UDP AEAD & HKDF:** Android/JDK `javax.crypto.Cipher` (`ChaCha20-Poly1305`, with `ChaCha20/Poly1305/NoPadding` fallback) and `javax.crypto.Mac` (`HmacSHA256`)

See [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) and [../docs/ROADMAP.md](../docs/ROADMAP.md) for design decisions and upcoming Android milestones.
