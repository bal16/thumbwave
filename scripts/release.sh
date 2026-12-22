#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: scripts/release.sh <host|android> <X.Y.Z> --notes-file <path> [--dry-run] [--push]

Bump component version + README release badge, commit, and create an annotated tag.

Arguments:
  host|android         Deliverable to release
  X.Y.Z                SemVer version without leading 'v' (e.g. 0.2.0)

Flags:
  --notes-file <path>  User-facing release summary (required; becomes the commit body and release notes intro)
  --dry-run            Validate and print planned changes without modifying files or git state
  --push               Push the release commit and tag to origin (defaults to local commit + tag only)
EOF
}

if [ "$#" -lt 2 ]; then
  usage
  exit 1
fi

TARGET="$1"
VERSION="$2"
shift 2

DRY_RUN=0
PUSH=0
NOTES_FILE=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) DRY_RUN=1 ;;
    --push) PUSH=1 ;;
    --notes-file)
      shift
      if [ "$#" -eq 0 ] || [ -z "$1" ]; then
        echo "Error: --notes-file requires a path." >&2
        usage
        exit 1
      fi
      NOTES_FILE="$1"
      ;;
    --notes-file=*) NOTES_FILE="${1#*=}" ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Error: unknown flag '$1'" >&2
      usage
      exit 1
      ;;
  esac
  shift
done

case "$TARGET" in
  host|android) ;;
  *)
    echo "Error: target must be 'host' or 'android' (got '$TARGET')" >&2
    exit 1
    ;;
esac

if [[ ! "$VERSION" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
  echo "Error: version must match X.Y.Z without leading 'v' (got '$VERSION')" >&2
  exit 1
fi

MAJOR="${BASH_REMATCH[1]}"
MINOR="${BASH_REMATCH[2]}"
PATCH="${BASH_REMATCH[3]}"

if [ -z "$NOTES_FILE" ]; then
  echo "Error: --notes-file <path> is required (user-facing release summary for the commit body and release notes)." >&2
  usage
  exit 1
fi
if [ ! -f "$NOTES_FILE" ]; then
  echo "Error: notes file '$NOTES_FILE' does not exist." >&2
  exit 1
fi
SUMMARY="$(cat "$NOTES_FILE")"
if [ -z "${SUMMARY//[[:space:]]/}" ]; then
  echo "Error: notes file '$NOTES_FILE' is empty." >&2
  exit 1
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

TAG="${TARGET}-v${VERSION}"
COMMIT_MSG="chore(release): bump ${TARGET} to v${VERSION}"

if ! git diff --quiet || ! git diff --cached --quiet; then
  if [ "$DRY_RUN" -eq 1 ]; then
    echo "[dry-run] Note: tracked working tree has uncommitted changes (real run requires a clean tree)."
  else
    echo "Error: tracked working tree has uncommitted changes. Commit or stash them first." >&2
    exit 1
  fi
fi

if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null; then
  echo "Error: tag '${TAG}' already exists locally." >&2
  exit 1
fi

if [ "$TARGET" = "host" ]; then
  TITLE="Host"
  FILES=("host/packaging/arch/PKGBUILD" "README.md")
  CURRENT_PKGVER="$(sed -n 's/^pkgver=\(.*\)$/\1/p' host/packaging/arch/PKGBUILD | head -n1)"
  CURRENT_PKGREL="$(sed -n 's/^pkgrel=\(.*\)$/\1/p' host/packaging/arch/PKGBUILD | head -n1)"
  if [ -z "$CURRENT_PKGVER" ] || [ -z "$CURRENT_PKGREL" ]; then
    echo "Error: could not parse pkgver/pkgrel in host/packaging/arch/PKGBUILD" >&2
    exit 1
  fi
else
  TITLE="Android"
  FILES=("android/app/build.gradle.kts" "README.md")
  if [ "$((10#$MINOR))" -ge 100 ] || [ "$((10#$PATCH))" -ge 100 ]; then
    echo "Error: minor ($MINOR) and patch ($PATCH) must be < 100 for ADR-011 versionCode formula" >&2
    exit 1
  fi
  VERSION_CODE="$((10#$MAJOR * 10000 + 10#$MINOR * 100 + 10#$PATCH))"
  CURRENT_CODE="$(sed -n 's/^[[:space:]]*versionCode[[:space:]]*=[[:space:]]*\([0-9][0-9]*\).*/\1/p' android/app/build.gradle.kts | head -n1)"
  CURRENT_NAME="$(sed -n 's/^[[:space:]]*versionName[[:space:]]*=[[:space:]]*"\([^"]*\)".*/\1/p' android/app/build.gradle.kts | head -n1)"
  if [ -z "$CURRENT_CODE" ] || [ -z "$CURRENT_NAME" ]; then
    echo "Error: could not parse versionCode/versionName in android/app/build.gradle.kts" >&2
    exit 1
  fi
  if [ "$VERSION_CODE" -le "$CURRENT_CODE" ]; then
    echo "Error: new versionCode ($VERSION_CODE) must be greater than current versionCode ($CURRENT_CODE) per ADR-011." >&2
    exit 1
  fi
fi

TAG_MSG="Thumbwave ${TITLE} v${VERSION}"

apply_updates() {
  local mode="$1"
  python3 - "$TARGET" "$VERSION" "${VERSION_CODE:-0}" "$mode" <<'PY'
import pathlib
import re
import sys

target, version, version_code, mode = sys.argv[1:5]
dry_run = (mode == "dry-run")

def sub_required(text: str, pattern: str, repl: str, label: str) -> str:
    new_text, count = re.subn(pattern, repl, text, flags=re.MULTILINE)
    if count == 0:
        raise SystemExit(f"Error: expected pattern not found for {label}: {pattern}")
    return new_text

readme_path = pathlib.Path("README.md")
readme = readme_path.read_text(encoding="utf-8")
if target == "host":
    readme = sub_required(readme, r"releases/tag/host-v[0-9]+\.[0-9]+\.[0-9]+", f"releases/tag/host-v{version}", "README host tag link")
    readme = sub_required(readme, r"host%20release-v[0-9]+\.[0-9]+\.[0-9]+-06B6D4\.svg", f"host%20release-v{version}-06B6D4.svg", "README host badge")
    readme = sub_required(readme, r'alt="Host Release v[0-9]+\.[0-9]+\.[0-9]+"', f'alt="Host Release v{version}"', "README host alt")

    pkg_path = pathlib.Path("host/packaging/arch/PKGBUILD")
    pkg = pkg_path.read_text(encoding="utf-8")
    pkg = sub_required(pkg, r"^pkgver=.*$", f"pkgver={version}", "PKGBUILD pkgver")
    pkg = sub_required(pkg, r"^pkgrel=.*$", "pkgrel=1", "PKGBUILD pkgrel")
    if not dry_run:
        pkg_path.write_text(pkg, encoding="utf-8")
else:
    readme = sub_required(readme, r"releases/tag/android-v[0-9]+\.[0-9]+\.[0-9]+", f"releases/tag/android-v{version}", "README android tag link")
    readme = sub_required(readme, r"android%20release-v[0-9]+\.[0-9]+\.[0-9]+-3DDC84\.svg", f"android%20release-v{version}-3DDC84.svg", "README android badge")
    readme = sub_required(readme, r'alt="Android Release v[0-9]+\.[0-9]+\.[0-9]+"', f'alt="Android Release v{version}"', "README android alt")

    gradle_path = pathlib.Path("android/app/build.gradle.kts")
    gradle = gradle_path.read_text(encoding="utf-8")
    gradle = sub_required(gradle, r"^([ \t]*versionCode[ \t]*=[ \t]*)[0-9]+", rf"\g<1>{version_code}", "build.gradle.kts versionCode")
    gradle = sub_required(gradle, r'^([ \t]*versionName[ \t]*=[ \t]*)"[^"]*"', rf'\g<1>"{version}"', "build.gradle.kts versionName")
    if not dry_run:
        gradle_path.write_text(gradle, encoding="utf-8")

if not dry_run:
    readme_path.write_text(readme, encoding="utf-8")
PY
}

if [ "$DRY_RUN" -eq 1 ]; then
  apply_updates "dry-run"
  echo "[dry-run] Target: ${TARGET}"
  if [ "$TARGET" = "host" ]; then
    echo "[dry-run] host/packaging/arch/PKGBUILD: pkgver ${CURRENT_PKGVER} -> ${VERSION}, pkgrel ${CURRENT_PKGREL} -> 1"
  else
    echo "[dry-run] android/app/build.gradle.kts: versionCode ${CURRENT_CODE} -> ${VERSION_CODE}, versionName ${CURRENT_NAME} -> ${VERSION}"
  fi
  echo "[dry-run] README.md: update ${TARGET} release badge & link to v${VERSION}"
  echo "[dry-run] Files: ${FILES[*]}"
  echo "[dry-run] Commit: ${COMMIT_MSG}"
  echo "[dry-run] Commit body (from ${NOTES_FILE}):"
  printf '%s\n' "$SUMMARY" | sed 's/^/[dry-run]   /'
  echo "[dry-run] Tag: ${TAG} (${TAG_MSG})"
  if [ "$PUSH" -eq 1 ]; then
    echo "[dry-run] Push: git push origin HEAD ${TAG}"
  else
    echo "[dry-run] Push: disabled (pass --push to push commit and tag)"
  fi
  exit 0
fi

apply_updates "apply"
git add -- "${FILES[@]}"
git commit --cleanup=whitespace -m "$COMMIT_MSG" -m "$SUMMARY"
git tag -a "$TAG" -m "$TAG_MSG"

if [ "$PUSH" -eq 1 ]; then
  git push origin HEAD "$TAG"
  echo "Released and pushed ${TAG}."
else
  echo "Created commit and annotated tag '${TAG}' locally."
  echo "Next step: git push origin main ${TAG}"
fi
