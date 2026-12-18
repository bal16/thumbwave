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

Pure-JVM unit tests cover session/transport/mDNS/pairing/DataStore (`DataStoreClientStore`, `DataStoreSettingsStore`, `DataStoreLayoutStore`), `ProfileSyncCodec`, `LayoutEditController`, `ControllerInputMapper`/`ControllerLayoutBuilder`/`LayoutOverrides`/`InputTransmitter`, `HapticCapabilities`/`UiHapticsEngine`/`RumbleMixer`, `MotionProcessor`, `TOUCHPAD (0x03)`/`LIGHTBAR (0x11)`, and bit-for-bit parity against all four shared vector files in `../protocol/testdata/`.

Headless Compose UI tests (`Robolectric` + `ui-test-junit4`, no emulator) characterize every screen and shared component in `src/test/.../ui/`: `ConnectScreen`, `SettingsScreen`, `DiagnosticsScreen`, `ControllerScreen` (including `Canvas` touch-to-snapshot wiring), and all `ui/components/*`.

The four shared vector files:
- `udp_vectors.json`
- `control_vectors.json`
- `replay_vectors.json`
- `noise_aead_vectors.json`

> Signed release APKs use optional `THUMBWAVE_KEYSTORE_*` environment variables in `app/build.gradle.kts`; local debug builds require no keystore.

## Package Structure (`dev.thumbwave.android`)

| Package | Status | Responsibility |
|---|---|---|
| `net/` | Implemented (`T1.10a`–`T1.10b`, `T3.3`) | `UdpCodec` (incl. `TOUCHPAD 0x03` & `LIGHTBAR 0x11`), `ControlCodec`, `ReplayWindow` (128-packet 4-step anti-replay), `NoiseControlChannel` (`Noise_IK_25519_ChaChaPoly_SHA256`, 2-byte BE framing), `UdpCipher` (`HKDF-SHA256` + `ChaCha20-Poly1305`), `NetSessionTransport`, `AndroidWifiLockController`, `NsdMdnsDiscovery` |
| `session/` | Implemented (`T1.10b`, `T1.14`–`T1.15`, `T2.4`, `T3.3`–`T3.5`, `T4.1`) | `SessionController`, `SessionViewModel`, `PairingUriParser`, `DataStoreClientStore` (`TrustStore`), `DataStoreSettingsStore`, `DataStoreLayoutStore`, `LayoutEditController` (Edit Mode + `ProfileSync` deferral), `ProfileSyncCodec`, `ConnectUiMapper`, `ControllerHudMapper`, live 1 Hz RTT, `LIGHTBAR` state, `switching`/`fallbackReason` handling (`SlotAssigned`/`ModeChanged` as sole source of truth), 500 ms vibration failsafe, neutral `TOUCHPAD` failsafe, lifecycle hooks, auto-reconnect |
| `input/` | Implemented (`T1.11`, `T3.3`, `T3.6`, `T4.1`) | `ControllerLayoutBuilder` (with per-group `LayoutOverrides` & `SafeInsets` clamping), `LayoutOverrides` / `ControlGroup`, `ControllerInputMapper` (single-surface pointer-ID multitouch + DualSense-only 2-finger touchpad zone, `TP Click` `0x8000u`, `SHARE` `0x10000u`), `InputTransmitter` (60–120 Hz + immediate button changes + 2× 10 ms all-up touchpad retransmit) |
| `haptics/` | Implemented (`T1.12`–`T1.13`, `T3.4`) | Startup capability detection (`HapticCapabilities`, `AndroidHapticPlatform`), local UI haptics (`UiHapticsEngine`), and `RumbleMixer` (`SPLIT_BY_CHARACTER`, `SUPPRESS_UI_OVER_THRESHOLD`, and `adaptiveTriggerHapticsEnabled` gating for `0xFF01`/`0xFF02` trigger pulses) |
| `motion/` | Implemented (`T2.1`, `T2.4`) | `MotionConfig`, `MotionProcessor` (1 s bias calibration, deadzone, sensitivity, Always-On/Hold-LT/Off activation), and `AndroidMotionCapturer` (`HandlerThread`) |
| `ui/` | Implemented (`T1.11`, `T1.14`–`T1.15`, `T2.4`, `T3.3`–`T3.6`, `T4.1`) | Landscape `ControllerScreen` (`Canvas` + `pointerInput`, RTT HUD pill with long-press Edit Mode entry, draggable auto-dimming Edit Mode card with `0.7x–1.4x` scale slider + Save/Discard/Reset, DualSense touchpad/RGB accent bar/5 Player LEDs, switching gating, fallback banner), `ConnectScreen` (QR + manual pairing, mDNS/paired hosts, live profile selector, fallback banner), `SettingsScreen` (haptics, adaptive trigger haptics, motion activation/sensitivity/1 s calibration, profile selector, `Customize Layout`), and shared `ui/components/*`. Each screen is split into a stateful `<Feature>Screen` entry point and a stateless `<Feature>Content` (§7 Compose conventions) |
| `core/scanner/` | Implemented (`T1.14`) | `QrPairingScanner`: zero-permission Google Code Scanner wrapper; UI only receives parsed results or error strings |

## Key Dependencies

- **Jetpack Compose** (`androidx.compose:compose-bom:2024.10.01`, `activity-compose`, `ui`, `material3`)
- **Noise Protocol:** `org.signal.forks:noise-java:0.1.1` (pure Java, MIT, zero transitive dependencies)
- **Control JSON:** `org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3`
- **Persistence:** `androidx.datastore:datastore-preferences:1.1.1` (app-private X25519 keypair & paired Host list)
- **QR Scanner:** `com.google.android.gms:play-services-code-scanner:16.1.0` (zero-permission ML Kit scanner + manual URI paste fallback)
- **UDP AEAD & HKDF:** Android/JDK `javax.crypto.Cipher` (`ChaCha20-Poly1305`, with `ChaCha20/Poly1305/NoPadding` fallback) and `javax.crypto.Mac` (`HmacSHA256`)
- **Test-only (never shipped):** `org.robolectric:robolectric:4.15.1`, `androidx.compose.ui:ui-test-junit4` (Compose BOM), and debug-only `androidx.compose.ui:ui-test-manifest` for headless Compose UI tests (`ADR-014`)

See [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) and [../docs/ROADMAP.md](../docs/ROADMAP.md) for design decisions and upcoming Android milestones.
