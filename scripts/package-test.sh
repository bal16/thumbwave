#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

command -v zip >/dev/null 2>&1 || {
    echo "error: 'zip' command not found" >&2
    exit 1
}

THUMBWAVED_BIN="$ROOT_DIR/host/bin/thumbwaved"
THUMBWAVECTL_BIN="$ROOT_DIR/host/bin/thumbwavectl"
UDEV_RULES="$ROOT_DIR/host/packaging/udev/99-thumbwave.rules"
DEBUG_APK="$ROOT_DIR/android/app/build/outputs/apk/debug/app-debug.apk"

for f in "$THUMBWAVED_BIN" "$THUMBWAVECTL_BIN" "$UDEV_RULES" "$DEBUG_APK"; do
    if [ ! -f "$f" ]; then
        echo "error: required artifact not found: $f" >&2
        exit 1
    fi
done

ARCH="$(cd "$ROOT_DIR/host" && go env GOARCH)"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
STAGE="$TMP_DIR/thumbwave"
mkdir -p "$STAGE"

install -m 0755 "$THUMBWAVED_BIN" "$STAGE/thumbwaved"
install -m 0755 "$THUMBWAVECTL_BIN" "$STAGE/thumbwavectl"
install -m 0644 "$UDEV_RULES" "$STAGE/99-thumbwave.rules"
install -m 0644 "$DEBUG_APK" "$STAGE/thumbwave-debug.apk"

cat <<'EOF' > "$STAGE/install.sh"
#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RULES_SRC="$SCRIPT_DIR/99-thumbwave.rules"
RULES_DST="/etc/udev/rules.d/99-thumbwave.rules"

SUDO=""
if [ "${EUID:-$(id -u)}" -ne 0 ]; then
    SUDO="sudo"
fi

reload_udev() {
    $SUDO udevadm control --reload-rules
    if [ -e /dev/uinput ]; then
        $SUDO udevadm trigger /dev/uinput
    fi
    if [ -e /dev/uhid ]; then
        $SUDO udevadm trigger /dev/uhid
    fi
}

case "${1:-install}" in
    install|--install)
        if [ ! -f "$RULES_SRC" ]; then
            echo "error: missing $RULES_SRC" >&2
            exit 1
        fi
        $SUDO install -m 0644 "$RULES_SRC" "$RULES_DST"
        if [ ! -e /dev/uinput ]; then
            $SUDO modprobe uinput || true
        fi
        if [ ! -e /dev/uhid ]; then
            $SUDO modprobe uhid || true
        fi
        reload_udev
        echo "Installed $RULES_DST."
        echo "Next steps:"
        echo "  1. Verify permissions: ./thumbwavectl doctor"
        echo "  2. For headless/SSH sessions, add your user to 'input' and re-login:"
        echo "     sudo usermod -aG input \"\$USER\""
        ;;
    uninstall|--uninstall)
        $SUDO rm -f "$RULES_DST"
        reload_udev
        echo "Removed $RULES_DST."
        ;;
    -h|--help)
        echo "Usage: $0 [install|--uninstall]"
        ;;
    *)
        echo "Usage: $0 [install|--uninstall]" >&2
        exit 2
        ;;
esac
EOF
chmod 0755 "$STAGE/install.sh"
bash -n "$STAGE/install.sh"

cat <<'EOF' > "$STAGE/README.md"
# Thumbwave Test Bundle

Self-contained test bundle for Thumbwave (Linux host + Android client).

## Contents

- `thumbwaved` — Thumbwave Linux host daemon (static `CGO_ENABLED=0` binary)
- `thumbwavectl` — Thumbwave host CLI (`pair`, `status`, `devices`, `revoke`, `profile`, `doctor`, `completion`, `--version`)
- `99-thumbwave.rules` — udev rules granting non-root access to `/dev/uinput` and `/dev/uhid`
- `install.sh` — helper script to install `99-thumbwave.rules` and reload udev
- `thumbwave-debug.apk` — Android debug client APK
- `README.md` — this guide

## Requirements

- Linux `__ARCH__` host with `uinput` and `uhid` kernel support (`uhid` for Sony DualSense mode)
- Android 11+ (`minSdk 30`) device
- Same Wi-Fi LAN (5 GHz recommended) or USB tethering

## 1. Host Permissions (One-Time)

Install udev rules (uses `sudo` if not already root) and verify:

```bash
./install.sh
./thumbwavectl doctor
```

To remove the udev rule later:

```bash
./install.sh --uninstall
```

## 2. Install Android APK

Sideload `thumbwave-debug.apk` directly on your phone, or install via ADB:

```bash
adb install -r thumbwave-debug.apk
```

## 3. Start Host Daemon

Run `thumbwaved` as your regular user (never as root):

```bash
./thumbwaved
```

Useful flags:
- `-log-level debug|info|warn|error` (default: `info`)
- `-name <label>` — custom host display name
- `-tcp <addr>` — TCP control listen address (default: `:47800`)
- `-udp <addr>` — UDP data listen address (default: `:47801`)
- `-dsu-addr <addr>` — Cemuhook DSU UDP listen address (default: `127.0.0.1:26760`, empty to disable)
- `-max-slots <1..4>` — maximum concurrent player slots (default: `4`)
- `-no-mdns` — disable mDNS advertisement
- `-version` / `--version` — print version and exit

## 4. Pair Android Client

In a second terminal while `thumbwaved` is running:

```bash
./thumbwavectl pair
```

Scan the terminal QR code in the Thumbwave Android app, or copy-paste the printed `thumbwave://pair?...` URI.

## 5. Manage & Play

- Check daemon status: `./thumbwavectl status`
- List paired devices: `./thumbwavectl devices`
- Revoke a device: `./thumbwavectl revoke <id>`
- Switch controller mode/profile live (no reconnect needed; up to 4 concurrent phones):
  - `./thumbwavectl profile list`
  - `./thumbwavectl profile use generic|generic_dsu|dualsense`
  - `./thumbwavectl profile use <id> --slot <1..4>` (per-slot switch for multiplayer)
- Generate shell completions: `./thumbwavectl completion bash|zsh`
- In-app features & Settings: toggle UI Haptics / Game Haptics, adjust Rumble Intensity, switch `RumbleStrategy` live, Motion/Gyro (DSU & DualSense), DualSense Touchpad + `TP Click` + Lightbar/Player LEDs, `Adaptive Trigger Haptics` toggle, and per-profile Layout Editor (long-press the HUD pill or open Settings -> `Customize Layout`, drag/scale `0.7x–1.4x`, Save/Discard/Reset).

## Troubleshooting

- **DualSense mode falls back to `generic`:** If `/dev/uhid` is unavailable or lacks permissions, `thumbwaved` automatically falls back to `generic` and shows an in-app banner; run `./thumbwavectl doctor` to inspect `/dev/uinput` and `/dev/uhid` permissions.

- **Cannot connect / no mDNS discovery:** Allow TCP `47800`, UDP `47801`, and mDNS UDP `5353` in your host firewall.
- **Headless / SSH `/dev/uinput` permission denied:** Run `sudo usermod -aG input "$USER"`, then log out and back in.
- **High Wi-Fi latency / jitter:** Prefer 5 GHz Wi-Fi (or wired host) or use USB tethering for lowest latency.
EOF
sed -i "s/__ARCH__/${ARCH}/g" "$STAGE/README.md"
chmod 0644 "$STAGE/README.md"

mkdir -p "$ROOT_DIR/dist"
OUT_ZIP="$ROOT_DIR/dist/thumbwave-test-linux-${ARCH}.zip"
rm -f "$OUT_ZIP"
(cd "$TMP_DIR" && zip -q -r "$OUT_ZIP" thumbwave)

echo "Created $OUT_ZIP"
ls -lh "$OUT_ZIP"
