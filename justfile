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

# Build static CGO_ENABLED=0 host binaries into host/bin/
host-build:
    mkdir -p host/bin
    cd host && CGO_ENABLED=0 go build -o bin/thumbwaved ./cmd/thumbwaved
    cd host && CGO_ENABLED=0 go build -o bin/thumbwavectl ./cmd/thumbwavectl

# Run go vet across host packages
host-vet:
    cd host && go vet ./...

# Run Go unit tests with race detector
host-test:
    cd host && go test -race ./...

# Run full Go host verification (fmt, build, vet, race tests)
host-check: host-fmt host-build host-vet host-test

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

# Run full Android verification (unit tests, debug APK, lint)
android-check:
    cd android && ./gradlew testDebugUnitTest assembleDebug lintDebug

# Build and install debug APK onto connected adb device
android-install:
    cd android && ./gradlew installDebug

# Stream Thumbwave Android logs from adb
android-logs:
    adb logcat -s Thumbwave:* T03:* T04:* T05:*
