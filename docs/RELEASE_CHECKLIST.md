# Release Checklist

Operational checklist for cutting a `host-v*` or `android-v*` release.
Versioning follows `ADR-011` (see `docs/ARCHITECTURE.md`): host and Android are
versioned independently with SemVer and stay in `0.y.z` until the wire protocol
is frozen and external users depend on it.

Related documents: `docs/INSTALL.md`, `docs/ROADMAP.md`, `docs/PROTOCOL.md`,
`CHANGELOG.md`, `scripts/release.sh`, `.github/workflows/release-host.yml`,
`.github/workflows/release-android.yml`.

---

## 0. Choose the version

Pick the deliverable first — a change can ship in one deliverable independently
of the other.

| Change kind | Bump | Example |
| --- | --- | --- |
| Bug fix, packaging/docs fix, small UI correction | PATCH (`x.y.z+1`) | `0.1.2` → `0.1.3` |
| New backward-compatible feature (e.g. `T4.4`–`T4.6`) | MINOR (`x.y+1.0`) | `0.1.x` → `0.2.0` |
| Protocol frozen + external users depend on it | MAJOR (`1.0.0`) | see Section 6 |

Version rules that the script enforces or that must not be violated:

- Tag format is `host-vX.Y.Z` or `android-vX.Y.Z` (no leading `v` in the
  argument passed to `just release-*`). The tag version must match the
  deliverable version source (`host/packaging/arch/PKGBUILD` `pkgver` for host;
  `android/app/build.gradle.kts` `versionName`/`versionCode` for Android).
- Android `versionCode = major*10000 + minor*100 + patch` and must be strictly
  greater than the current code (`android/app/build.gradle.kts`); minor and
  patch must each be `< 100`.
- Never reuse a version, tag, or `versionCode`.
- Every release commit (`chore(release): bump <host|android> to vX.Y.Z`) must
  carry a user-facing summary in its body via `--notes-file <path>`. That body
  is prepended to the generated changelog in the GitHub Release notes.
- Generated changelogs include only `feat`, `fix`, and `perf` commits as plain
  bullets (`scope: message`); `docs`, `test`, `refactor`, `build`, `ci`, and
  `chore` commits are excluded by `cliff.toml`.

---

## 1. Pre-flight (required for every release)

- [ ] Working tree is clean (`git status --short` shows no tracked changes) and
  `main` is up to date with `origin/main`.
- [ ] Full local gate passes on the release commit: `just check`
  (`gofmt`, `golangci-lint`, `CGO_ENABLED=0` build, `go vet`,
  `go test -race ./...`, `ktlintCheck`, Android unit tests, `assembleDebug`,
  `lintDebug`).
- [ ] GitHub Actions CI is green on the commit being released.
- [ ] Behavior affected by the release has been executed and verified (not just
  compiled) and recorded in the `docs/ROADMAP.md` Decision Log.
- [ ] Docs updated where behavior changed: `README.md`, `docs/INSTALL.md`,
  `docs/ARCHITECTURE.md` (new ADR row if needed), `GLOSSARY.md`.
- [ ] Protocol changes only: `docs/PROTOCOL.md` updated together with
  `protocol/testdata/{udp,replay,control,noise_aead}_vectors.json` and both Go
  and Kotlin implementations (ask human first per `AGENTS.md`).
- [ ] `CHANGELOG.md` `[Unreleased]` section reflects the deliverable changes.
- [ ] Write the user-facing release summary to a file (for example
  `release-notes.md`); it will be passed via `--notes-file`, stored as the
  release commit body, and shown before the `git-cliff` changelog in the GitHub
  Release notes.
- [ ] ROADMAP task checkboxes and Decision Log entries for this milestone are
  complete (e.g. `T4.8` sign-off before the `0.1.x` line is declared ready).
- [ ] No secrets or local artifacts staged (`local.properties`, keystores,
  DataStore dumps, pairing tokens). `dist/`, `host/bin/` and `assets/*.jpeg`
  remain untracked.
- [ ] Hard-rule spot check: vibration failsafe intact, daemon never runs as
  root, no weakening of handshake/AEAD/replay checks.
- [ ] For Android releases: release-signing secrets exist in the repo
  (`gh secret list` shows `KEYSTORE_BASE64`, `KEYSTORE_PASSWORD`, `KEY_ALIAS`,
  `KEY_PASSWORD`). If any is missing, the workflow produces a debug APK marked
  `prerelease=true` — that is not a stable release.
- [ ] For Android releases: `android/app/build.gradle.kts` release build has
  R8/resource shrinking enabled and `proguard-rules.pro` still keeps required
  classes (signed release smoke-tested below).

---

## 2. Dry run the bump

Always preview the exact file changes, commit message, and tag first:

```bash
just release-host <X.Y.Z> --notes-file <path> --dry-run
# or
just release-android <X.Y.Z> --notes-file <path> --dry-run
```

Confirm the dry-run output:

- Host: `host/packaging/arch/PKGBUILD` `pkgver`/`pkgrel` bump and `README.md`
  badge/tag link update.
- Android: `android/app/build.gradle.kts` `versionName` and computed
  `versionCode` (must be greater than current), plus `README.md` badge/tag link
  update.
- Planned commit is `chore(release): bump <host|android> to v<X.Y.Z>` with the
  user-facing summary printed as its body, and annotated tag is
  `<host|android>-v<X.Y.Z>`.

---

## 3. Host release (`host-vX.Y.Z`)

1. Cut and push the release commit + tag:

   ```bash
   just release-host <X.Y.Z> --notes-file <path> --push
   ```

   Without `--push`, the script creates the commit and tag locally; push both
   with `git push origin main host-v<X.Y.Z>`.

2. Watch the **Release Host** workflow complete successfully:
   version-vs-tag check against `host/packaging/arch/PKGBUILD`, `gofmt`,
   `golangci-lint` v2.13, `go vet`, `go test -race ./...`, static
   `CGO_ENABLED=0` builds for `amd64` and `arm64`, `nfpm` packages, checksums,
   and release-note assembly scoped to `host/**`.

3. Verify the GitHub Release `Thumbwave Host v<X.Y.Z>`:

   - [ ] Release notes start with the release commit body summary, followed by
     the generated host changelog with plain bullets for `feat`/`fix`/`perf`
     only (no internal commit types).
   - [ ] Assets exist for both architectures:
     `thumbwave-host-<X.Y.Z>-linux-{amd64,arm64}.tar.gz`,
     `thumbwave_<X.Y.Z>_{amd64,arm64}.deb`,
     `thumbwave-<X.Y.Z>-1.{x86_64,aarch64}.rpm`,
     `thumbwave-<X.Y.Z>-1-{x86_64,aarch64}.pkg.tar.zst`,
     and `SHA256SUMS`.
   - [ ] Tarballs include `install.sh` alongside `99-thumbwave.rules`; packages
     include the post-install hook that reloads udev.
   - [ ] `SHA256SUMS` verifies with `sha256sum -c SHA256SUMS` on the downloaded
     files.

4. Smoke-test the published artifacts (at least on the local architecture):

   - [ ] `tar -xzf ...`, then `./thumbwaved --version` and
     `./thumbwavectl --version` print the new version; `./install.sh`
     installs the udev rule and reloads udev.
   - [ ] Package install/start smoke (e.g. `.deb`/`.pkg.tar.zst`): daemon starts
     as a regular user, `thumbwavectl doctor` reports expected status, and
     `systemctl --user` unit works after install. Follow `docs/INSTALL.md`.
   - [ ] `just package-test` test bundle still builds if packaging changed.

---

## 4. Android release (`android-vX.Y.Z`)

1. Cut and push the release commit + tag:

   ```bash
   just release-android <X.Y.Z> --notes-file <path> --push
   ```

   Without `--push`, push the release commit and tag manually.

2. Watch the **Release Android** workflow complete successfully:
   version-vs-tag check against `android/app/build.gradle.kts`, `ktlintCheck`,
   `testDebugUnitTest`, `lintDebug`, signed `assembleRelease` (when signing
   secrets are present), checksum, and release-note assembly scoped to
   `android/**`.

3. Verify the GitHub Release `Thumbwave Android v<X.Y.Z>`:

   - [ ] Release notes start with the release commit body summary, followed by
     the generated Android changelog with plain bullets for `feat`/`fix`/`perf`
     only (no internal commit types).
   - [ ] Release asset is `thumbwave-android-<X.Y.Z>.apk` **without** the
     `-debug` suffix, plus `SHA256SUMS`.
   - [ ] Release is **not** marked "Pre-release" (the workflow sets
     `prerelease=false` only when signing succeeded).
   - [ ] `SHA256SUMS` verifies with `sha256sum -c SHA256SUMS`.

4. Smoke-test the published APK on a physical device when available:

   - [ ] `adb install -r thumbwave-android-<X.Y.Z>.apk` succeeds and app info
     shows `versionName <X.Y.Z>` / the new `versionCode`.
   - [ ] App launches from the R8-shrunk release build (no missing-class crash).
   - [ ] Pair + connect + tap controls + rumble + background/connection-drop
     failsafe (no stuck vibration) still work; if haptics/session were touched,
     repeat the relevant device playtest.
   - [ ] HUD/diagnostics show the expected version/session behavior.

---

## 5. Post-release

- [ ] Release commit and annotated tag are pushed to `origin`.
- [ ] Both deliverables are listed on GitHub Releases with the expected latest
  tags; README badges point to them.
- [ ] Record the release in the `docs/ROADMAP.md` Decision Log (version, date,
  artifacts verified, anything left unverified).
- [ ] Check off any release sign-off task (e.g. `T4.8`) only after every
  criteria in the task is verified on hardware.
- [ ] Leave `CHANGELOG.md` `[Unreleased]` ready for the next cycle.

If a workflow fails after the tag is pushed, do not move or reuse the tag.
Fix forward on `main` and release the next version (`x.y.z+1`); for Android this
also guarantees a new `versionCode`. Only delete a tag if it was never pushed
and no release was published.

---

## 6. Additional gate for `1.0.0` (ADR-011)

Do not release `1.0.0` until all of the following are true:

- [ ] `docs/PROTOCOL.md` is frozen: no Draft status, no `(proposed)` markers,
  protocol version integer pinned, and backward-compatibility policy documented.
- [ ] Shared protocol vectors pass on both Go and Kotlin, and any
  version-negotiation behavior for future protocol versions is defined.
- [ ] External users depend on the stable protocol/release line (not just the
  author's own devices).
- [ ] Stability evidence recorded: PRD metrics met, failsafe has 0 failures
  across tested sessions, crash-free rate target met, and the remaining
  hardware verification gaps noted in the ROADMAP are either closed or
  explicitly accepted in the Decision Log.
- [ ] Release notes call out breaking changes and migration steps for `0.y.z`
  users.
- [ ] Then run the same host/Android release flow above with `X = 1`.

---

## 7. Quick reference

```bash
# Pre-flight
git status --short
just check
gh secret list                     # Android signing secrets

# Preview and release host
just release-host <X.Y.Z> --notes-file release-notes.md --dry-run
just release-host <X.Y.Z> --notes-file release-notes.md --push

# Preview and release Android
just release-android <X.Y.Z> --notes-file release-notes.md --dry-run
just release-android <X.Y.Z> --notes-file release-notes.md --push

# Verify release
gh release view host-v<X.Y.Z>
gh release view android-v<X.Y.Z>
```
