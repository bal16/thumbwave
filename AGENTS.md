# AGENTS.md: Guide for AI Coding Assistants

Place this file at the **repository root** of Thumbwave. Tools that read `CLAUDE.md` may use a copy or symlink with that name.

## Project Overview

Thumbwave turns an Android phone into a wireless game controller for Linux PCs with bidirectional haptics (in-game rumble delivered to the phone), gyro/motion streaming, and multiple virtual controller backends.

| Component | Technology |
|---|---|
| `host/` daemon `thumbwaved` and CLI `thumbwavectl` | Go |
| `android/` mobile app | Kotlin (Jetpack Compose) |
| Protocol | TCP control (Noise) + UDP data (ChaCha20-Poly1305 AEAD) |

Read before working: `GLOSSARY.md`, `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/PROTOCOL.md`, `docs/ROADMAP.md`.

## Language Policy

- **Chat / interaction with the user:** Always respond in **Indonesian** (Bahasa Indonesia).
- **Everything else in the repository:** Always use **English** (code, comments, documentation, commit messages, GitHub Issues, PR descriptions, and tests).

## Workflow

1. Work on **one task ID** from `docs/ROADMAP.md` per session (e.g., `T1.15`). Do not expand scope into other tasks.
2. Read the relevant document sections and existing code before writing new code. Before starting a task, verify prerequisite tasks and `Blocking Open Questions` in `docs/ROADMAP.md` are resolved.
3. Write tests first for pure logic (protocol codec, rumble mapping, state machine, anti-replay).
4. Run the full gate with `just check`. "Green" means the whole gate passes locally; a task is not done until CI is green on the pushed commit. Passing a single new test is necessary but not sufficient.
5. Check off the completed task in `docs/ROADMAP.md`. Record per-task decisions in the **Decision Log** table there; record cross-cutting or architectural decisions as a new row in the ADR table in `docs/ARCHITECTURE.md` Section 2.
6. Summarize your changes: what was done, what was not verified, and any assumptions made.

## Spike Code (`spikes/`)

Phase 0 (`T0.1`–`T0.8`) is complete; its code remains as throwaway evidence only.

- Isolate all throwaway spike code under `spikes/` (never imported by `host/` or `android/`).
- The Phase 0 encryption exemption applied **only** to the throwaway `T0.3`/`T0.4` LAN spikes. It is closed: do not use it to justify plaintext outside `spikes/`.
- Candidate library trials in `spikes/` are allowed for evaluation, but adopting any library into `host/` or `android/` still requires documenting rationale/alternatives in `docs/ARCHITECTURE.md` and human approval.

## Commands

`just` (see `justfile`) is the single source of truth; CI (`.github/workflows/ci.yml`) mirrors it.

```bash
just check             # host: gofmt + golangci-lint + CGO_ENABLED=0 build + vet + test -race
                       # android: ktlintCheck + testDebugUnitTest + assembleDebug + lintDebug
just fmt               # auto-fix Go (gofmt) + Kotlin (ktlint)
just host-lint         # golangci-lint v2 using host/.golangci.yml
just doctor            # /dev/uinput, udev, and group diagnostics
just android-install   # build + install debug APK onto the connected device
just android-logs      # stream logcat for dev.thumbwave.android

# Protocol changes: run shared vector tests on BOTH host and Android
```

Toolchain: Go `1.26.0` (`host/go.mod`), JDK 17, `minSdk` 30, `compileSdk`/`targetSdk` 35. `just host-lint` requires `golangci-lint` v2 on `PATH`.

## Hard Rules

1. **Never fabricate library APIs.** Read the documentation or source code. If uncertain, mark it with a `// ASSUMPTION:` comment and call it out in your summary.
2. **Never add new dependencies** to `host/` or `android/` without documenting the rationale and alternatives in `docs/ARCHITECTURE.md` and asking the human first.
3. **Never change `docs/PROTOCOL.md`** without updating the shared test vectors in `protocol/testdata/{udp,replay,control,noise_aead}_vectors.json` and both implementations (Go and Kotlin). Ask first.
4. **Security:** All non-handshake packets must be encrypted and authenticated (see Spike Code for the closed `spikes/` exception). Never add a pairing bypass in release builds. Never log keys or tokens.
5. **Never remove or weaken the vibration failsafe.** The phone must stop vibrating when the connection drops or the app is backgrounded.
6. **UI haptics are always local.** Never make button feedback wait on the network.
7. **One active virtual gamepad per player slot.**
8. **The daemon must never run as root** or require root at runtime. Grant `/dev/uinput` and `/dev/uhid` access via documented udev rules.
9. **Never claim something works** unless you have actually run and verified it. Explicitly state what was tested and what was not.
10. **Never commit real secrets.** No signing keystores (`*.jks`, `*.keystore`), `local.properties`, live Noise/X25519 private keys, DataStore keypair dumps, or pairing tokens copied from logs. Fixed test vectors in `protocol/testdata/` are exempt because they are throwaway and documented.

## Code Conventions

**Go**
- Keep `gofmt`, `golangci-lint`, `go vet`, and `go test -race` clean. Prefer pure Go (`CGO_ENABLED=0`) for static binaries.
- Use small packages with clear responsibilities (see `docs/ARCHITECTURE.md`).
- Wrap errors with context (`fmt.Errorf("...: %w", err)`). Never `panic` on the data path.
- Fast data path: non-blocking, drop stale data, use small buffered channels.
- Use table-driven tests for codecs and mappings; any raw `ioctl` wrapper must include unit tests asserting kernel ABI struct sizes.

**Kotlin**
- Single source of truth for session state in `session`. UI only observes state and dispatches events.
- No networking calls inside composables.
- All haptic access goes through the `haptics` module (`RumbleMixer`) with capability detection and fallback.

**Versioning** (ADR-011)
- SemVer per deliverable (host and Android), independent of the protocol version integer in `docs/PROTOCOL.md`.
- Android `versionCode = major*10000 + minor*100 + patch` (`0.1.0` = `100`); never reuse a code.
- Stay in `0.y.z` until the protocol is frozen. Never tie `versionName` to `ProtocolVersion`.
- Release tags use the per-deliverable format `host-vX.Y.Z` or `android-vX.Y.Z`, and the tag version MUST match the deliverable's version source (`host/packaging/arch/PKGBUILD` `pkgver` for host; `android/app/build.gradle.kts` `versionName`/`versionCode` for Android).
- Release commits use `chore(release): bump <deliverable> to vX.Y.Z` and MUST carry a user-facing release summary in the commit body via `--notes-file`; the workflow prepends that body to the generated changelog in the GitHub Release notes.
- Only `feat`, `fix`, and `perf` commits appear in generated release notes (`cliff.toml`). Internal commit types (`docs`, `test`, `refactor`, `build`, `ci`, `chore`, including `chore(release)`) are excluded.

## Git Commit Conventions

- **Format:** Use [Conventional Commits](https://www.conventionalcommits.org/): `<type>(<optional-scope>): <description>` (e.g., `feat:`, `fix:`, `refactor:`, `docs:`, `test:`, `chore:`).
- **Scopes:** Prefer component scopes such as `host`, `android`, `protocol`, `docs`, `ci` (e.g., `feat(protocol): add UDP anti-replay window`).
- **Language:** Write all commit messages in English.
- **Atomic:** Keep each commit small, focused, and self-contained (one logical change per commit).
- **Order by priority:** Commit critical fixes and foundational changes first, followed by lower-priority changes.

## Ask the Human First Before

- Selecting or swapping core libraries (`uinput`, Noise, mDNS, etc.).
- Changing the wire protocol format or security defaults.
- Removing or changing behavior of features defined in `docs/PRD.md`.
- Claiming results from real-hardware tests you cannot execute (phones, games, emulators).

## Example Prompt for Starting a New Session

```text
Work on <task-id> from docs/ROADMAP.md.
Read the relevant sections of docs/PROTOCOL.md and docs/ARCHITECTURE.md first.
Write tests first. Do not change the protocol. Summarize any assumptions at the end.
```

## Agent skills

### Issue tracker

Issues and specs are tracked in GitHub Issues (`bal16/thumbwave`) using the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Domain docs

Single-context layout: `GLOSSARY.md` at repo root, and ADRs as the table in `docs/ARCHITECTURE.md` Section 2 (`ADR-0NN`). A new ADR is a new row there, not a new file. See `docs/agents/domain.md`.
