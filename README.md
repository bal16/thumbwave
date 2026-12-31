<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://shieldcn.dev/header/grid.svg?title=Thumbwave&subtitle=Turn+your+Android+phone+into+a+wireless+Linux+game+controller+with+bidirectional+haptics&logo=lu:Gamepad2&align=center&theme=cyan&mode=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://shieldcn.dev/header/grid.svg?title=Thumbwave&subtitle=Turn+your+Android+phone+into+a+wireless+Linux+game+controller+with+bidirectional+haptics&logo=lu:Gamepad2&align=center&theme=cyan&mode=light" />
    <img src="https://shieldcn.dev/header/grid.svg?title=Thumbwave&subtitle=Turn+your+Android+phone+into+a+wireless+Linux+game+controller+with+bidirectional+haptics&logo=lu:Gamepad2&align=center&theme=cyan&mode=dark" alt="Thumbwave" />
  </picture>
</p>

<p align="center">
  <a href="https://github.com/bal16/thumbwave/actions/workflows/ci.yml">
    <img src="https://shieldcn.dev/github/ci/bal16/thumbwave.svg?workflow=ci.yml&branch=main&variant=outline&animate=pulse&font=geist-mono" alt="Host CI" />
  </a>
  <!-- Updated by `just release-host <version>` / `just release-android <version>` -->
  <a href="https://github.com/bal16/thumbwave/releases/tag/host-v0.1.2">
    <img src="https://shieldcn.dev/badge/host%20release-v0.1.2-06B6D4.svg?logo=linux&variant=outline&font=geist-mono" alt="Host Release v0.1.2" />
  </a>
  <a href="https://github.com/bal16/thumbwave/releases/tag/android-v0.1.2">
    <img src="https://shieldcn.dev/badge/android%20release-v0.1.2-3DDC84.svg?logo=android&variant=outline&font=geist-mono" alt="Android Release v0.1.2" />
  </a>
  <a href="LICENSE">
    <img src="https://shieldcn.dev/github/license/bal16/thumbwave.svg?variant=outline&font=geist-mono" alt="License" />
  </a>
  <img src="https://shieldcn.dev/badge/go-1.26%2B-00ADD8.svg?logo=go&variant=outline&font=geist-mono" alt="Go 1.26+" />
  <img src="https://shieldcn.dev/badge/host-Linux%20uinput-FCC624.svg?logo=linux&variant=outline&font=geist-mono" alt="Linux Host" />
  <img src="https://shieldcn.dev/badge/client-Android%2011%2B-3DDC84.svg?logo=android&variant=outline&font=geist-mono" alt="Android 11+ Client" />
</p>

<p align="center">
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://app/%7B%22id%22%3A%22dev.thumbwave.android%22%2C%22url%22%3A%22https%3A%2F%2Fgithub.com%2Fbal16%2Fthumbwave%22%2C%22author%22%3A%22bal16%22%2C%22name%22%3A%22Thumbwave%22%2C%22additionalSettings%22%3A%22%7B%5C%22filterReleaseTitlesByRegEx%5C%22%3A%5C%22%5EThumbwave%20Android%20v%5C%22%2C%5C%22apkFilterRegEx%5C%22%3A%5C%22%5Ethumbwave-android-%5B0-9%5D%2B%5C%5C%5C%5C.%5B0-9%5D%2B%5C%5C%5C%5C.%5B0-9%5D%2B%5C%5C%5C%5C.apk%24%5C%22%2C%5C%22versionExtractionRegEx%5C%22%3A%5C%22%5Eandroid-v%28.%2B%29%24%5C%22%2C%5C%22matchGroupToUse%5C%22%3A%5C%221%5C%22%2C%5C%22fallbackToOlderReleases%5C%22%3Atrue%7D%22%7D">
    <img src="docs/assets/obtainium-badge.png" alt="Get it on Obtainium" width="161" height="48" />
  </a>
</p>

<p align="center">
  <a href="#why-thumbwave">Why Thumbwave</a> •
  <a href="#features">Features</a> •
  <a href="#architecture">Architecture</a> •
  <a href="#security-model">Security</a> •
  <a href="#quick-start">Quick Start</a> •
  <a href="#documentation">Docs</a>
</p>

---

> [!NOTE]
> **Status:** Phases 0–3 and Phase 4 milestones `T4.1` (Android per-profile layout editor), `T4.2` (up to 4-player per-slot profile isolation), `T4.2a` (backend Registry/ModeSpec refactor), `T4.3` (local diagnostics, vibration test bench, and host session telemetry), and `T4.7` (MIT license, `systemd --user`, bash/zsh completions, `nfpm`/Arch `PKGBUILD` packaging, and `git-cliff` release CI) are complete, and the `0.1.0` host/Android releases are published, followed by patch releases (Host `0.1.1`; Android `0.1.1` and `0.1.2` with the D5 icon and R8 optimization). Remaining: `T4.8` end-to-end verification and release sign-off on hardware; `T4.4`–`T4.6` are optional post-`0.1.0` backlog. See the [roadmap](docs/ROADMAP.md).

## Why Thumbwave

Most phone gamepad apps only send button presses one way—touchscreens feel flat, in-game rumble never reaches your hands, and Linux setups often require root privileges or leave input unencrypted on the LAN.

**Thumbwave** is built around three ideas:

1. **Bidirectional haptics** — Linux kernel Force Feedback (`uinput` rumble) from games is streamed back to your phone, while on-screen button presses trigger instant local tactile feedback.
2. **Non-root, single-binary Linux host** — `thumbwaved` is a pure-Go (`CGO_ENABLED=0`) user-space daemon that talks directly to `/dev/uinput` (Xbox 360) and `/dev/uhid` (Sony DualSense) via udev rules—no root daemon, no CGo, no kernel module compilation.
3. **Encrypted by default** — Pairing and control traffic run over `Noise_IK` TCP, and high-rate input/rumble packets run over `ChaCha20-Poly1305` UDP with replay protection.

## Features

| Capability | Details | Status |
|---|---|---|
| **Virtual Xbox 360 gamepad** | Pure-Go `/dev/uinput` backend (`0x045e:0x028e`) with Force Feedback (`FF_RUMBLE`, `FF_GAIN`) | Available |
| **Virtual Sony DualSense gamepad** | Pure-Go `/dev/uhid` USB backend (`0x054c:0x0ce6`) with native IMU, 2-finger `TOUCHPAD (0x03)` + `TP Click`, `LIGHTBAR (0x11)` RGB + 5 Player LEDs, toggleable adaptive trigger haptics, and live switch / automatic fallback to Generic | Available |
| **Motion & per-game profiles** | Cemuhook DSU (`127.0.0.1:26760`) gyro/accel sidecar, `ProfileStore` (`profiles.json`) with built-in presets, and live `ProfileSync` without reconnecting | Available |
| **Android client** | Kotlin + Jetpack Compose (`minSdk 30`), `net` protocol/Noise/AEAD codecs, multitouch UI, `RumbleMixer`, live settings, RTT HUD, `DiagnosticsScreen` with vibration test bench and crash-free session counters, QR/manual pairing, `motion/` capture, and per-profile layout editor | Available |
| **Multiplayer** | Up to 4 concurrent Player Slots (`-max-slots 1..4`) with independent virtual controllers, rumble routing, and per-slot profile/mode isolation | Available |
| **Encrypted transport** | `Noise_IK` TCP control + `HKDF-SHA256` keys + `ChaCha20-Poly1305` UDP + 128-packet anti-replay | Available |
| **Pairing & device trust** | Single-use 120s CSPRNG tokens, rate-limited pairing, `0600` key store, instant revocation | Available |
| **Discovery & local API** | mDNS (`_thumbwave._tcp`) over Wi-Fi LAN & USB tethering + `0600` Unix HTTP/JSON API | Available |
| **Host CLI & tooling** | `thumbwavectl` (`pair` with QR, `status` with per-session telemetry, `devices`, `revoke`, `profile` incl. `--slot`, `doctor`, `completion`, `--version`), `99-thumbwave.rules`, `systemd --user` unit, and bash/zsh completions | Available |
| **Packaging & release CI** | MIT `LICENSE`, `nfpm` (`.deb`, `.rpm`, `.pkg.tar.zst`), Arch `PKGBUILD`, static `.tar.gz`, [docs/INSTALL.md](docs/INSTALL.md), and `git-cliff` + GitHub Release workflows | Available |
| **Diagnostics & telemetry** | Android `DiagnosticsScreen` (capabilities, interactive Vibration Test Bench that plays regardless of Settings toggles and stops on pause, live slot/mode/RTT/rolling 30-ping packet-loss %/`fallbackReason`, crash-free session counters) and host per-session telemetry via `GET /v1/status` + `thumbwavectl status` | Available |
| **Optional extras (post-`0.1.0`)** | Host GUI/TUI/web UI (`T4.4`), lightweight web client (`T4.5`), and TCP-only `adb reverse` transport (`T4.6`) | Planned |

### Verified Compatibility

- **Linux host:** 64-bit little-endian (`amd64`, `arm64`, `riscv64`, `loong64`), Go 1.26+, non-root `/dev/uinput` and `/dev/uhid`.
- **Android client:** Pixel 6a (Android 17 / API 37) verified over USB tethering (`T0.4` RTT/2 p95 `2.00 ms`, 0% loss) and Wi-Fi LAN.
- **Steam (native Linux):** Detected cleanly as Xbox 360 Controller (`XInput slot 0`) and Sony DualSense (`Type: 45` PS5 HIDAPI) with Lightbar, Player LEDs, and Force Feedback rumble.
- **Eden (`0.2.1-3`, SDL2):** Detected as `"Microsoft X-Box 360 pad"` (with Cemuhook DSU motion) and Sony DualSense (native IMU, 2-finger touchpad + `TP Click`, Lightbar, rumble).
- **Minecraft:** Verified multitouch gameplay, in-game rumble, live haptic settings, and disconnect/backgrounding failsafe.

## Architecture

```mermaid
flowchart LR
    Phone["Android App<br/>(Kotlin / Compose)"]
    Daemon["thumbwaved<br/>(Go Host Daemon)"]
    CLI["thumbwavectl<br/>(Local CLI)"]
    Kernel["Linux /dev/uinput & /dev/uhid<br/>(Xbox 360 / DualSense + DSU)"]
    Game["Steam / Proton /<br/>Emulators (SDL2)"]

    Phone <-->|"TCP: Noise_IK Control (JSON)"| Daemon
    Phone <-->|"UDP: ChaCha20-Poly1305<br/>Input / Motion / Touchpad / Rumble / Lightbar"| Daemon
    CLI <-->|"Unix Socket (0600)<br/>HTTP/JSON"| Daemon
    Daemon <-->|"ioctl: EV_KEY/ABS & EV_FF"| Kernel
    Kernel <--> Game
```

### Pairing, Session & Haptics Flow

```mermaid
sequenceDiagram
    autonumber
    participant CLI as thumbwavectl
    participant Daemon as thumbwaved
    participant Phone as Android App
    participant Kernel as Linux uinput / Game

    rect rgba(139, 92, 246, 0.08)
        Note over CLI,Phone: One-Time Pairing (120s single-use CSPRNG token)
        CLI->>Daemon: POST /v1/pair (Unix socket 0600)
        Daemon-->>CLI: pairing URI / QR (host pubkey + token)
        Phone->>Daemon: TCP Noise_IK handshake + PairRequest(token)
        Daemon-->>Phone: PairResult(ok) & persist Trusted Client
    end

    rect rgba(14, 165, 233, 0.08)
        Note over Daemon,Kernel: Session Setup & Key Derivation
        Phone->>Daemon: ClientHello (Noise TCP)
        Daemon->>Kernel: Create virtual Xbox 360 gamepad (uinput + FF)
        Daemon-->>Phone: SlotAssigned(session_id, udp_master_secret)
        Note over Daemon,Phone: Both derive directional UDP keys via HKDF-SHA256
    end

    rect rgba(16, 185, 129, 0.08)
        Note over Daemon,Kernel: Bidirectional UDP Data Path (ChaCha20-Poly1305 + 128-pkt anti-replay)
        Phone->>Daemon: INPUT_STATE (buttons, sticks, triggers)
        Daemon->>Kernel: Write EV_KEY / EV_ABS
        Kernel->>Daemon: EV_FF upload / play / stop (strong, weak)
        Daemon->>Phone: RUMBLE (effect_id, magnitude, duration)
    end

    rect rgba(244, 63, 94, 0.08)
        Note over Daemon,Kernel: Disconnect / 2s Watchdog Failsafe
        Daemon->>Kernel: Reset controls to neutral & destroy slot
        Daemon-->>Phone: StopAll + Disconnect (phone stops motor <= 500 ms)
    end
```

## Security Model

- **Never runs as root:** `thumbwaved` refuses to start if `geteuid() == 0`. Device access is granted strictly via udev rules.
- **No plaintext data path:** Every non-handshake packet is encrypted and authenticated (`Noise_IK_25519_ChaChaPoly_SHA256` on TCP; `ChaCha20-Poly1305` on UDP).
- **Anti-replay & return-address safety:** Replayed, forged, or stale UDP datagrams are dropped before mutating replay state or learned peer addresses.
- **Local-only control plane:** The management API binds to `$XDG_RUNTIME_DIR/thumbwave/thumbwaved.sock` with mode `0600` inside a `0700` directory.
- **Vibration failsafe:** Connection drop, watchdog timeout (2s), or daemon shutdown (`SIGINT`/`SIGTERM`) resets inputs to neutral and sends `StopAll`.

## Quick Start

> For prebuilt `.deb`, `.rpm`, `.pkg.tar.zst`, Arch `PKGBUILD`, static `.tar.gz`, and `systemd --user` setup, see [docs/INSTALL.md](docs/INSTALL.md). To build from source, follow the steps below.

### Android client via Obtainium (recommended)

Add, install, and update the Android app with [Obtainium](https://github.com/ImranR98/Obtainium):

1. Install Obtainium on an Android 11+ phone.
2. Tap **Add App** and enter the repository URL: `https://github.com/bal16/thumbwave`, or tap the **Get it on Obtainium** badge above to prefill the full app config and confirm the dialog once.
3. Keep **Fallback to older releases** enabled (the default). Obtainium skips `host-v*` releases (which have no APK) and selects the latest `android-v*` release with `thumbwave-android-<version>.apk`.
4. Install from Obtainium; future `android-v*` releases appear there automatically for updates.

Release APKs are signed with the release key. If you previously installed a debug build via `just android-install`, uninstall it once before installing the release APK (`adb uninstall dev.thumbwave.android`), otherwise Android rejects the install with a signature mismatch (`INSTALL_FAILED_UPDATE_INCOMPATIBLE`). Uninstalling clears app data, so you will need to re-pair the host.

### 1. Grant non-root `/dev/uinput` and `/dev/uhid` access

Install the canonical udev rules from [host/packaging/udev/99-thumbwave.rules](host/packaging/udev/99-thumbwave.rules) (covers `/dev/uinput` and `/dev/uhid`; see [host/packaging/udev/README.md](host/packaging/udev/README.md) for details):

```bash
sudo install -m 0644 host/packaging/udev/99-thumbwave.rules /etc/udev/rules.d/99-thumbwave.rules
sudo modprobe uinput             # only if /dev/uinput does not exist yet
sudo udevadm control --reload-rules
sudo udevadm trigger /dev/uinput /dev/uhid
# Optional if /dev/uinput is still not writable via uaccess:
sudo usermod -aG input "$USER"   # log out and back in to apply
```

Verify your host setup with `thumbwavectl doctor`:

```bash
cd host && go run ./cmd/thumbwavectl doctor
```

### 2. Build & run tests

**Linux host** (requires **Go 1.26+**; see [host/README.md](host/README.md)):

```bash
cd host
test -z "$(gofmt -l .)"
golangci-lint run ./...   # config: host/.golangci.yml
CGO_ENABLED=0 go build ./...
go vet ./...
go test -race ./...
```

**Android client** (requires **JDK 17** and **Android SDK 35**; see [android/README.md](android/README.md)):

```bash
cd android
./gradlew ktlintCheck testDebugUnitTest assembleDebug lintDebug
```

**Shortcut via [`just`](https://github.com/casey/just)** (see [justfile](justfile)):

```bash
just                  # list all recipes
just check            # run full host + Android checks (mirrors CI)
just host-lint        # run golangci-lint (host/.golangci.yml)
just host-build       # build static CGO_ENABLED=0 binaries into host/bin/
just fmt              # auto-format Go (gofmt) + Kotlin (ktlint)
just host-run         # run thumbwaved (e.g. just host-run -log-level debug)
just pair             # generate QR + pairing URI via thumbwavectl
just udev-install     # install udev rules (sudo)
just android-install  # build & install debug APK via adb
just android-logs     # stream logcat for the running app process
just clean            # remove host/bin and Android build outputs
```

### 3. Start `thumbwaved` and use `thumbwavectl`

```bash
cd host
go run ./cmd/thumbwaved
```

In another terminal, manage pairing and sessions via `thumbwavectl`:

```bash
cd host
go run ./cmd/thumbwavectl status
go run ./cmd/thumbwavectl pair        # renders terminal QR + copy-paste pairing URI
go run ./cmd/thumbwavectl devices
go run ./cmd/thumbwavectl revoke <device-id>
go run ./cmd/thumbwavectl profile list
go run ./cmd/thumbwavectl profile use dualsense
go run ./cmd/thumbwavectl profile use dualsense --slot 1
go run ./cmd/thumbwavectl completion bash   # or zsh
go run ./cmd/thumbwavectl --version
```

Press `Ctrl+C` (`SIGINT`/`SIGTERM`) on `thumbwaved` to shut down cleanly—active sessions receive `StopAll` + `Disconnect`, virtual gamepads are destroyed, and the `0600` Unix socket is removed.

## Documentation

| Document | Contents |
|---|---|
| [docs/PRD.md](docs/PRD.md) | Product goals, user stories, target latency metrics, and scope |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Package layout, threading model, backend interfaces, and ADRs |
| [docs/PROTOCOL.md](docs/PROTOCOL.md) | Wire format: Noise TCP framing, UDP AEAD datagrams, anti-replay, pairing URI |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Phased milestones, task checklist, and decision log |
| [CHANGELOG.md](CHANGELOG.md) | Per-deliverable release notes (`host-v*`, `android-v*`), generated by git-cliff |
| [docs/INSTALL.md](docs/INSTALL.md) | Package installation, udev, `systemd --user`, shell completions, and APK setup |
| [docs/RELEASE_CHECKLIST.md](docs/RELEASE_CHECKLIST.md) | Pre-flight checks, versioning, and host/Android release procedure |
| [host/README.md](host/README.md) | Linux daemon (`thumbwaved`), CLI (`thumbwavectl`), flags, and development commands |
| [android/README.md](android/README.md) | Android client (`minSdk 30`), `net`/`session`/`input`/`haptics`/`motion`/`ui` layers, and Gradle commands |
| [host/packaging/udev/README.md](host/packaging/udev/README.md) | Non-root udev setup for `/dev/uinput` and `/dev/uhid` |
| [GLOSSARY.md](GLOSSARY.md) | Canonical domain terminology |
| [AGENTS.md](AGENTS.md) | Contributor & AI coding assistant workflow and hard rules |

## Contributing & License

Contributions and feedback are welcome—please read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [AGENTS.md](AGENTS.md) before opening a pull request, and keep Go (`gofmt`, `go vet`, `go test -race ./...`) and Android (`./gradlew testDebugUnitTest assembleDebug lintDebug`) checks green.

Licensed under the [MIT License](LICENSE).
