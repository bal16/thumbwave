# Thumbwave udev Rules (Non-Root Host Setup)

`thumbwaved` never runs as root. Install `99-thumbwave.rules` to grant your user non-root access to `/dev/uinput` (Generic controller backend) and `/dev/uhid` (DualSense backend).

## Install

From a release tarball or this directory, the helper installs the rule into
`/etc/udev/rules.d/`, loads missing kernel modules, and reloads udev (uses
`sudo` when not root):

```bash
./install.sh
```

Or install the rule manually:

```bash
sudo install -m 0644 host/packaging/udev/99-thumbwave.rules /etc/udev/rules.d/99-thumbwave.rules
sudo udevadm control --reload-rules
sudo udevadm trigger /dev/uinput /dev/uhid
```

If `/dev/uinput` or `/dev/uhid` does not exist yet, load the kernel module(s):

```bash
sudo modprobe uinput
sudo modprobe uhid   # for DualSense mode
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
