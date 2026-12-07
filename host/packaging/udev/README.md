# Thumbwave udev Rules (Non-Root Host Setup)

`thumbwaved` never runs as root. Install `99-thumbwave.rules` to grant your user non-root access to `/dev/uinput` (Generic controller backend) and `/dev/uhid` (Phase 3 DualSense backend).

## Install

```bash
sudo install -m 0644 host/packaging/udev/99-thumbwave.rules /etc/udev/rules.d/99-thumbwave.rules
sudo udevadm control --reload-rules
sudo udevadm trigger /dev/uinput /dev/uhid
```

If `/dev/uinput` does not exist yet, load the kernel module:

```bash
sudo modprobe uinput
```

For headless or SSH sessions (where `systemd-logind` `uaccess` ACLs do not apply), add your user to the `input` group and start a new login session:

```bash
sudo usermod -aG input "$USER"
# Log out and log back in (or run: newgrp input)
```

## Verify

```bash
thumbwavectl doctor
```
