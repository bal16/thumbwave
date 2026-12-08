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

1. Work on **one task ID** from `docs/ROADMAP.md` per session (e.g., `T1.3`). Do not expand scope into other tasks.
2. Read the relevant document sections and existing code before writing new code. Before starting any `T1.*` task, verify prerequisite tasks and `Blocking Open Questions` in `docs/ROADMAP.md` are resolved.
3. Write tests first for pure logic (protocol codec, rumble mapping, state machine, anti-replay).
4. Run builds and tests, fixing issues until green.
5. Check off the completed task in `docs/ROADMAP.md` and record key decisions in the **Decision Log**.
6. Summarize your changes: what was done, what was not verified, and any assumptions made.

## Phase 0 Spike Rules (`T0.1`–`T0.8`)

- Isolate all throwaway spike code under `spikes/` (never imported by `host/` or `android/`).
- Hard Rule 4 (mandatory encryption) may be relaxed **only** for `T0.3` and `T0.4` throwaway LAN latency/haptics spikes inside `spikes/`.
- Candidate library trials in `spikes/` are allowed for evaluation, but adopting any library into `host/` or `android/` still requires documenting rationale/alternatives in `docs/ARCHITECTURE.md` and human approval.

## Commands (Proposed — Update Once Repo Exists)

```bash
# Host
cd host && test -z "$(gofmt -l .)" && go build ./... && go test -race ./... && go vet ./...
golangci-lint run          # if installed

# Android
cd android && ./gradlew ktlintCheck testDebugUnitTest assembleDebug lintDebug
./gradlew ktlintFormat     # auto-fix Kotlin style

# Protocol changes: run shared vector tests on BOTH host and Android
```

## Hard Rules

1. **Never fabricate library APIs.** Read the documentation or source code. If uncertain, mark it with a `// ASSUMPTION:` comment and call it out in your summary.
2. **Never add new dependencies** to `host/` or `android/` without documenting the rationale and alternatives in `docs/ARCHITECTURE.md` and asking the human first.
3. **Never change `docs/PROTOCOL.md`** without updating the shared test vectors in `protocol/testdata/` and both implementations (Go and Kotlin). Ask first.
4. **Security:** All non-handshake packets must be encrypted and authenticated (see Phase 0 Spike Rules for `spikes/` exception). Never add a pairing bypass in release builds. Never log keys or tokens.
5. **Never remove or weaken the vibration failsafe.** The phone must stop vibrating when the connection drops or the app is backgrounded.
6. **UI haptics are always local.** Never make button feedback wait on the network.
7. **One active virtual gamepad per player slot.**
8. **The daemon must never run as root** or require root at runtime. Grant `/dev/uinput` and `/dev/uhid` access via documented udev rules.
9. **Never claim something works** unless you have actually run and verified it. Explicitly state what was tested and what was not.

## Code Conventions

**Go**
- Keep `gofmt`, `go vet`, and `go test -race` clean. Prefer pure Go (`CGO_ENABLED=0`) for static binaries.
- Use small packages with clear responsibilities (see `docs/ARCHITECTURE.md`).
- Wrap errors with context (`fmt.Errorf("...: %w", err)`). Never `panic` on the data path.
- Fast data path: non-blocking, drop stale data, use small buffered channels.
- Use table-driven tests for codecs and mappings; any raw `ioctl` wrapper must include unit tests asserting kernel ABI struct sizes.

**Kotlin**
- Single source of truth for session state in `session`. UI only observes state and dispatches events.
- No networking calls inside composables.
- All haptic access goes through the `haptics` module (`RumbleMixer`) with capability detection and fallback.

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
Work on T1.3 from docs/ROADMAP.md.
Read docs/PROTOCOL.md Sections 2 and 3.1, and docs/ARCHITECTURE.md Section 10.
Write tests first. Do not change the protocol. Summarize any assumptions at the end.
```

## Agent skills

### Issue tracker

Issues and specs are tracked in GitHub Issues (`bal16/thumbwave`) using the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Domain docs

Single-context layout (`GLOSSARY.md` at repo root and `docs/adr/` for ADRs). See `docs/agents/domain.md`.
