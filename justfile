set shell := ["bash", "-euo", "pipefail", "-c"]

# List available recipes
default:
    @just --list

# Run all host and Android checks (mirrors CI)
check: host-check android-check

# --- Host (Go) ---

# Verify Go formatting
host-fmt:
    cd host && test -z "$(gofmt -l .)"

# Auto-format Go (gofmt) and Kotlin (ktlint) sources
fmt:
    cd host && gofmt -w .
    cd android && ./gradlew ktlintFormat

# Build all host packages and static CGO_ENABLED=0 binaries into host/bin/
host-build:
    cd host && CGO_ENABLED=0 go build ./...
    mkdir -p host/bin
    cd host && CGO_ENABLED=0 go build -o bin/thumbwaved ./cmd/thumbwaved
    cd host && CGO_ENABLED=0 go build -o bin/thumbwavectl ./cmd/thumbwavectl

# Run go vet across host packages
host-vet:
    cd host && go vet ./...

# Run golangci-lint on host packages (requires golangci-lint v2 on PATH)
host-lint:
    @command -v golangci-lint >/dev/null 2>&1 || { echo "golangci-lint v2 not found on PATH" >&2; exit 1; }
    cd host && golangci-lint run ./...

# Run Go unit tests with race detector
host-test:
    cd host && go test -race ./...

# Run full Go host verification (fmt, lint, build, vet, race tests)
host-check: host-fmt host-lint host-build host-vet host-test

# Run thumbwaved daemon directly from source
host-run *args:
    cd host && go run ./cmd/thumbwaved {{args}}

# Run thumbwavectl CLI (e.g. `just ctl status`, `just ctl devices`)
ctl *args:
    cd host && go run ./cmd/thumbwavectl {{args}}

# Run host environment diagnostics
doctor:
    @just ctl doctor

# Generate a pairing QR code and URI from running thumbwaved
pair:
    @just ctl pair

# Install udev rules for non-root /dev/uinput and /dev/uhid access (uses sudo)
udev-install:
    sudo install -m 0644 host/packaging/udev/99-thumbwave.rules /etc/udev/rules.d/99-thumbwave.rules
    sudo modprobe uinput
    sudo udevadm control --reload-rules
    sudo udevadm trigger /dev/uinput
    if [ -e /dev/uhid ]; then sudo udevadm trigger /dev/uhid; fi

# --- Android (Kotlin / Compose) ---

# Run Android pure-JVM unit tests
android-test:
    cd android && ./gradlew testDebugUnitTest

# Build Android debug APK
android-build:
    cd android && ./gradlew assembleDebug

# Run Android lint
android-lint:
    cd android && ./gradlew lintDebug

# Run full Android verification (ktlint, unit tests, debug APK, lint)
android-check:
    cd android && ./gradlew ktlintCheck testDebugUnitTest assembleDebug lintDebug

# Build and install debug APK onto connected adb device
android-install:
    cd android && ./gradlew installDebug

# Stream logs from the running Thumbwave app process via adb
android-logs:
    @pid="$(adb shell pidof -s dev.thumbwave.android)" || { echo "dev.thumbwave.android is not running" >&2; exit 1; }; adb logcat --pid="$pid"

# Remove host binaries, test bundles, and Android build outputs
clean:
    rm -rf host/bin dist
    cd android && ./gradlew clean

# Package host binaries, udev rules, install.sh, README, and debug APK into dist/
package-test: host-build android-build
    ./scripts/package-test.sh

# --- Release ---

# Bump host version (PKGBUILD + README badge), commit, and tag host-v<version> (flags: --notes-file <path> (required), --dry-run, --push)
release-host version *flags:
    ./scripts/release.sh host {{version}} {{flags}}

# Bump Android version (build.gradle.kts + README badge), commit, and tag android-v<version> (flags: --notes-file <path> (required), --dry-run, --push)
release-android version *flags:
    ./scripts/release.sh android {{version}} {{flags}}
