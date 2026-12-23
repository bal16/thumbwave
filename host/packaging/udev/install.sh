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
