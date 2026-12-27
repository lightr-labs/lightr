#!/usr/bin/env bash
set -euo pipefail

MODE="${1:-parity}"
SEMVER_RE='^([0-9]+)\.([0-9]+)\.([0-9]+)$'
TAG_RE='^v[0-9]+\.[0-9]+\.[0-9]+$'
MAJOR_COMMIT_RE='^(feat(\([^)]+\))?:|[a-zA-Z]+(\([^)]+\))?!:)'

cmp_semver() {
  local a="$1" b="$2"
  local a1 a2 a3 b1 b2 b3
  IFS=. read -r a1 a2 a3 <<< "$a"
  IFS=. read -r b1 b2 b3 <<< "$b"
  if (( a1 != b1 )); then
    (( a1 > b1 )) && echo 1 || echo -1
    return
  fi
  if (( a2 != b2 )); then
    (( a2 > b2 )) && echo 1 || echo -1
    return
  fi
  if (( a3 != b3 )); then
    (( a3 > b3 )) && echo 1 || echo -1
    return
  fi
  echo 0
}

for f in VERSION engine/VERSION panel/VERSION; do
  if [[ ! -f "$f" ]]; then
    echo "ERROR: required version file '$f' is missing." >&2
    exit 1
  fi
done

ROOT_VER="$(tr -d '[:space:]' < VERSION)"
ENG_VER="$(tr -d '[:space:]' < engine/VERSION)"
PAN_VER="$(tr -d '[:space:]' < panel/VERSION)"

if [[ ! "$ROOT_VER" =~ $SEMVER_RE ]]; then
  echo "ERROR: root VERSION '${ROOT_VER}' is not valid MAJOR.MINOR.PATCH." >&2
  exit 1
fi
if [[ ! "$ENG_VER" =~ $SEMVER_RE ]]; then
  echo "ERROR: engine/VERSION '${ENG_VER}' is not valid MAJOR.MINOR.PATCH." >&2
  exit 1
fi
if [[ ! "$PAN_VER" =~ $SEMVER_RE ]]; then
  echo "ERROR: panel/VERSION '${PAN_VER}' is not valid MAJOR.MINOR.PATCH." >&2
  exit 1
fi
if [[ "$ROOT_VER" != "$ENG_VER" || "$ROOT_VER" != "$PAN_VER" ]]; then
  echo "ERROR: VERSION mismatch (root=${ROOT_VER}, engine=${ENG_VER}, panel=${PAN_VER}). All three VERSION files must match exactly." >&2
  exit 1
fi

LATEST_VER="$(git tag --list | grep -E "$TAG_RE" | sed 's/^v//' | sort -t. -k1,1n -k2,2n -k3,3n | tail -n1 || true)"
BASE_TAG=""
if [[ -n "$LATEST_VER" ]]; then
  BASE_TAG="v${LATEST_VER}"
fi

SHORT_SHA="$(git rev-parse --short=7 HEAD)"
TAG="v${ROOT_VER}"
TEST_VER="${ROOT_VER}-test"
TEST_TAG="v${ROOT_VER}-test"
BETA_VER="${ROOT_VER}-beta"
BETA_TAG="v${ROOT_VER}-beta"
RC_VER="${ROOT_VER}-rc"
RC_TAG="v${ROOT_VER}-rc"
SUMMARY="VERSION parity OK: ${ROOT_VER}"

if [[ "$MODE" == "pr-rc" || "$MODE" == "rc" ]]; then
  if [[ -n "$BASE_TAG" ]]; then
    RANGE="${BASE_TAG}..HEAD"
  else
    RANGE="HEAD"
  fi

  CHANGED_CODE="$(git diff --name-only "$RANGE" 2>/dev/null | grep -E '^(engine|panel)/' | grep -vE '(^|/)VERSION$|\.md$' || true)"
  if [[ -z "$BASE_TAG" && -z "$CHANGED_CODE" ]]; then
    CHANGED_CODE="$(git ls-files | grep -E '^(engine|panel)/' | grep -vE '(^|/)VERSION$|\.md$' || true)"
  fi

  ENG_CHANGED=0
  PAN_CHANGED=0
  if printf '%s\n' "$CHANGED_CODE" | grep -q '^engine/'; then ENG_CHANGED=1; fi
  if printf '%s\n' "$CHANGED_CODE" | grep -q '^panel/'; then PAN_CHANGED=1; fi

  if [[ -n "$BASE_TAG" ]] && (( ENG_CHANGED == 1 || PAN_CHANGED == 1 )); then
    CMP="$(cmp_semver "$ROOT_VER" "$LATEST_VER")"
    if (( CMP <= 0 )); then
      echo "ERROR: code changed since ${BASE_TAG}, but VERSION (${ROOT_VER}) must be strictly greater than ${LATEST_VER}." >&2
      exit 1
    fi

    IFS=. read -r H_MAJ H_MIN H_PAT <<< "$ROOT_VER"
    IFS=. read -r B_MAJ B_MIN B_PAT <<< "$LATEST_VER"

    ENG_MAJOR=0
    PAN_MAJOR=0
    while IFS= read -r sha; do
      [[ -z "$sha" ]] && continue
      SUBJECT="$(git log -1 --format='%s' "$sha")"
      BODY="$(git log -1 --format='%b' "$sha")"
      IS_MAJOR_COMMIT=0
      if [[ "$SUBJECT" =~ $MAJOR_COMMIT_RE ]] || printf '%s\n' "$BODY" | grep -qE '(^BREAKING[ -]CHANGE:|BREAKING CHANGE)'; then
        IS_MAJOR_COMMIT=1
      fi
      if (( IS_MAJOR_COMMIT == 1 )); then
        FILES="$(git diff-tree --no-commit-id --name-only -r "$sha" | grep -E '^(engine|panel)/' | grep -vE '(^|/)VERSION$|\.md$' || true)"
        if printf '%s\n' "$FILES" | grep -q '^engine/'; then ENG_MAJOR=1; fi
        if printf '%s\n' "$FILES" | grep -q '^panel/'; then PAN_MAJOR=1; fi
      fi
    done < <(git rev-list "$RANGE")

    if (( ENG_MAJOR == 1 && PAN_MAJOR == 1 )); then
      if (( H_MAJ <= B_MAJ )); then
        echo "ERROR: both engine/ and panel/ have major changes since ${BASE_TAG}; bump MAJOR (expected > ${B_MAJ}.x.x, got ${ROOT_VER})." >&2
        exit 1
      fi
    elif (( ENG_MAJOR == 1 || PAN_MAJOR == 1 )); then
      if (( H_MAJ <= B_MAJ && H_MIN <= B_MIN )); then
        echo "ERROR: single-side major changes detected since ${BASE_TAG}; bump at least MINOR (expected >= ${B_MAJ}.$((B_MIN + 1)).0, got ${ROOT_VER})." >&2
        exit 1
      fi
    fi
  fi

  if [[ "$MODE" == "pr-rc" ]]; then
    SUMMARY="Merging into rc will publish ${RC_TAG} (channel: rc) for promotion to stable ${TAG} (channel: light)."
  else
    SUMMARY="Release candidate ${RC_TAG} verified against base ${BASE_TAG:-initial} (stable promotion target: ${TAG})."
  fi
  echo "$SUMMARY"
fi

{
  echo "version=${ROOT_VER}"
  echo "tag=${TAG}"
  echo "test_version=${TEST_VER}"
  echo "test_tag=${TEST_TAG}"
  echo "beta_version=${BETA_VER}"
  echo "beta_tag=${BETA_TAG}"
  echo "rc_version=${RC_VER}"
  echo "rc_tag=${RC_TAG}"
  echo "base_version=${LATEST_VER}"
  echo "base_tag=${BASE_TAG}"
  echo "short_sha=${SHORT_SHA}"
  echo "summary=${SUMMARY}"
} | tee "${GITHUB_OUTPUT:-/dev/null}"
