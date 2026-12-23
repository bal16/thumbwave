#!/bin/sh
# Post-install hook for nFPM packages: load controller modules when missing and
# apply the packaged udev rules without failing package installation if the
# kernel or udev is unavailable (e.g. chroot/container installs).

if [ ! -e /dev/uinput ] && command -v modprobe >/dev/null 2>&1; then
    modprobe uinput >/dev/null 2>&1 || true
fi
if [ ! -e /dev/uhid ] && command -v modprobe >/dev/null 2>&1; then
    modprobe uhid >/dev/null 2>&1 || true
fi

if command -v udevadm >/dev/null 2>&1; then
    udevadm control --reload-rules >/dev/null 2>&1 || true
    if [ -e /dev/uinput ]; then
        udevadm trigger /dev/uinput >/dev/null 2>&1 || true
    fi
    if [ -e /dev/uhid ]; then
        udevadm trigger /dev/uhid >/dev/null 2>&1 || true
    fi
fi

:
