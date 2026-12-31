# Installing Thumbwave

Thumbwave ships two independently versioned deliverables (`ADR-011`):
- **Linux Host (`host-v*`)**: `thumbwaved` daemon, `thumbwavectl` CLI, udev rules, `systemd --user` unit, and bash/zsh completions.
- **Android Client (`android-v*`)**: Android APK (`minSdk 30` / Android 11+).

---

## 1. Linux Host Installation

### Option A: `.deb` (Debian / Ubuntu) or `.rpm` (Fedora / RHEL)

Download the package for your architecture (`amd64` or `arm64`) from [GitHub Releases](https://github.com/bal16/thumbwave/releases):

```bash
# Debian / Ubuntu
sudo apt install ./thumbwave_<version>_amd64.deb

# Fedora
sudo dnf install ./thumbwave-<version>-1.x86_64.rpm
```

Packages install binaries into `/usr/bin`, udev rules into `/usr/lib/udev/rules.d/99-thumbwave.rules`, the `systemd --user` service into `/usr/lib/systemd/user/thumbwaved.service`, and bash/zsh completions. A post-install hook loads the controller kernel modules if needed and reloads/triggers udev automatically.

If udev was unavailable during package installation or permissions still look wrong, reload manually:

```bash
sudo udevadm control --reload-rules
sudo udevadm trigger /dev/uinput /dev/uhid
```

### Option B: Arch Linux / CachyOS (`PKGBUILD` or `.pkg.tar.zst`)

Install the prebuilt `.pkg.tar.zst` from GitHub Releases:

```bash
sudo pacman -U ./thumbwave-<version>-1-x86_64.pkg.tar.zst
```

Or build from source with [host/packaging/arch/PKGBUILD](../host/packaging/arch/PKGBUILD) (the `thumbwave.install` hook reloads udev on install/upgrade):

```bash
makepkg -si
```

### Option C: Static `.tar.gz` Tarball

Extract the archive, install binaries, and run the bundled udev helper (installs the rule into `/etc/udev/rules.d/`, loads missing kernel modules, and reloads udev):

```bash
tar -xzf thumbwave-host-<version>-linux-amd64.tar.gz
cd thumbwave-host-<version>-linux-amd64
sudo install -m 0755 thumbwaved thumbwavectl /usr/local/bin/
./install.sh
```

To remove the udev rule later, run `./install.sh --uninstall` from the extracted archive.

> Note: Distribution packages install udev rules to `/usr/lib/udev/rules.d/` (managed by your package manager), whereas manual tarball installs place them in `/etc/udev/rules.d/`. Package removal leaves the user-installed `/etc/udev/rules.d/99-thumbwave.rules` untouched; use `./install.sh --uninstall` for tarball installs.

---

## 2. Verify Permissions & Start `thumbwaved`

Run `thumbwavectl doctor` as your regular user (never run `thumbwaved` as root):

```bash
thumbwavectl doctor
```

For headless or SSH sessions without a local seat (`uaccess`), add your user to the `input` group and re-login:

```bash
sudo usermod -aG input "$USER"
```

Start `thumbwaved` via `systemd --user` (or directly in a terminal):

```bash
systemctl --user daemon-reload
systemctl --user enable --now thumbwaved
systemctl --user status thumbwaved
```

If your host uses a firewall, allow TCP `47800`, UDP `47801`, and mDNS UDP `5353`.

---

## 3. Shell Completions

Package installs enable completions automatically. For manual tarball installs:

- **Bash:**
  ```bash
  thumbwavectl completion bash | sudo tee /usr/share/bash-completion/completions/thumbwavectl >/dev/null
  ```
- **Zsh:**
  ```bash
  thumbwavectl completion zsh | sudo tee /usr/local/share/zsh/site-functions/_thumbwavectl >/dev/null
  ```

---

## 4. Android Client Installation

### Obtainium (recommended: add, install, and update)

[![Get it on Obtainium](assets/obtainium-badge.png)](https://apps.obtainium.imranr.dev/redirect?r=obtainium://app/%7B%22id%22%3A%22dev.thumbwave.android%22%2C%22url%22%3A%22https%3A%2F%2Fgithub.com%2Fbal16%2Fthumbwave%22%2C%22author%22%3A%22bal16%22%2C%22name%22%3A%22Thumbwave%22%2C%22additionalSettings%22%3A%22%7B%5C%22filterReleaseTitlesByRegEx%5C%22%3A%5C%22%5EThumbwave%20Android%20v%5C%22%2C%5C%22apkFilterRegEx%5C%22%3A%5C%22%5Ethumbwave-android-%5B0-9%5D%2B%5C%5C%5C%5C.%5B0-9%5D%2B%5C%5C%5C%5C.%5B0-9%5D%2B%5C%5C%5C%5C.apk%24%5C%22%2C%5C%22versionExtractionRegEx%5C%22%3A%5C%22%5Eandroid-v%28.%2B%29%24%5C%22%2C%5C%22matchGroupToUse%5C%22%3A%5C%221%5C%22%2C%5C%22fallbackToOlderReleases%5C%22%3Atrue%7D%22%7D)

1. Install [Obtainium](https://github.com/ImranR98/Obtainium) on an Android 11+ phone.
2. Tap **Get it on Obtainium** above to prefill the complete app config (release title/APK filters and version extraction regex included), or add the repository URL manually: `https://github.com/bal16/thumbwave`.
3. Keep **Fallback to older releases** enabled (default) so Obtainium skips `host-v*` releases without APKs and picks the latest `android-v*` release.
4. Install `thumbwave-android-<version>.apk` from Obtainium; new `android-v*` releases are offered as updates automatically.

### Manual download or ADB

1. Download the APK from [GitHub Releases](https://github.com/bal16/thumbwave/releases) (`android-v*`).
2. Sideload on your phone or install via ADB:
   ```bash
   adb install -r thumbwave-android-<version>.apk
   ```
3. On your Linux host, run `thumbwavectl pair` and scan the terminal QR code (or paste the `thumbwave://pair?...` URI) in the app.

> **Upgrading from a debug build:** release APKs use the release signing key. If a debug build (`just android-install` / `./gradlew installDebug`) is installed, uninstall `dev.thumbwave.android` first (`adb uninstall dev.thumbwave.android`), then install the release APK and re-pair. Otherwise Android fails with `INSTALL_FAILED_UPDATE_INCOMPATIBLE` (signature mismatch).
