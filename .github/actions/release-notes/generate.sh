#!/usr/bin/env bash
set -euo pipefail

CHANNEL=""
VERSION=""
TAG=""
PREV_TAG=""
SHA=""
REPO="lightr-labs/lightr"
OUT=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --channel)  CHANNEL="$2"; shift 2 ;;
    --version)  VERSION="$2"; shift 2 ;;
    --tag)      TAG="$2"; shift 2 ;;
    --prev-tag) PREV_TAG="$2"; shift 2 ;;
    --sha)      SHA="$2"; shift 2 ;;
    --repo)     REPO="$2"; shift 2 ;;
    --out)      OUT="$2"; shift 2 ;;
    *) echo "Unknown arg: $1" >&2; exit 1 ;;
  esac
done

if [[ -z "$SHA" ]]; then
  SHA="$(git rev-parse HEAD)"
fi
SHORT_SHA="$(printf '%s' "$SHA" | cut -c1-7)"

# Verify PREV_TAG actually exists in git history; otherwise treat as initial build.
if [[ -n "$PREV_TAG" ]] && ! git rev-parse --verify --quiet "refs/tags/${PREV_TAG}^{commit}" >/dev/null; then
  PREV_TAG=""
fi

if [[ -n "$PREV_TAG" ]]; then
  REV_RANGE="${PREV_TAG}..${SHA}"
  CHANGED_FILES="$(git diff --name-only "$PREV_TAG" "$SHA" 2>/dev/null || true)"
  NUMSTAT="$(git diff --numstat "$PREV_TAG" "$SHA" 2>/dev/null || true)"
  PREV_LABEL="\`${PREV_TAG}\`"
else
  FIRST_COMMIT="$(git rev-list --max-parents=0 "$SHA" | tail -n1 || true)"
  REV_RANGE="-n 50 ${SHA}"
  CHANGED_FILES="$(git ls-tree -r --name-only "$SHA" 2>/dev/null || true)"
  if [[ -n "$FIRST_COMMIT" && "$FIRST_COMMIT" != "$SHA" ]]; then
    NUMSTAT="$(git diff --numstat "$FIRST_COMMIT" "$SHA" 2>/dev/null || true)"
  else
    NUMSTAT=""
  fi
  PREV_LABEL="initial commit"
fi

# Per-area file count + line churn summary.
area_stats() {
  local label="$1" pattern="$2"
  local files=0 added=0 removed=0
  if [[ -n "$NUMSTAT" ]]; then
    while IFS=$'\t' read -r ins del path; do
      [[ -z "$path" ]] && continue
      if [[ "$path" =~ $pattern ]]; then
        files=$((files + 1))
        [[ "$ins" =~ ^[0-9]+$ ]] && added=$((added + ins))
        [[ "$del" =~ ^[0-9]+$ ]] && removed=$((removed + del))
      fi
    done <<< "$NUMSTAT"
  fi
  if (( files > 0 )); then
    printf '| %s | %d | +%d / -%d |\n' "$label" "$files" "$added" "$removed"
  fi
}

AREA_TABLE=""
for entry in \
  "Engine|^engine/" \
  "Panel|^panel/" \
  "Workflows & Infra|^(\.github/|setup/|deploy\.py$)" \
  "Docs|^(docs/|README\.md$|CONTRIBUTING\.md$|SECURITY\.md$)"
do
  IFS='|' read -r LABEL PAT <<< "$entry"
  ROW="$(area_stats "$LABEL" "$PAT")"
  if [[ -n "$ROW" ]]; then
    if [[ -z "$AREA_TABLE" ]]; then
      AREA_TABLE="$ROW"
    else
      AREA_TABLE="${AREA_TABLE}"$'\n'"${ROW}"
    fi
  fi
done

BREAKING=""
FEATURES=""
FIXES=""
REFACTORS=""
MAINTENANCE=""
CONTRIBUTORS=""

BREAKING_RE='^[a-zA-Z]+(\([^)]+\))?!:'
CONV_RE='^([a-zA-Z]+)(\([^)]+\))?(!)?:[[:space:]]*(.+)$'
NOREPLY_RE='^([0-9]+\+)?([^@]+)@users\.noreply\.github\.com$'

append_line() {
  local cur="$1" line="$2"
  if [[ -z "$cur" ]]; then
    printf '%s' "$line"
  else
    printf '%s\n%s' "$cur" "$line"
  fi
}

while IFS= read -r full_sha; do
  [[ -z "$full_sha" ]] && continue
  SUBJECT="$(git log -1 --format='%s' "$full_sha")"
  BODY="$(git log -1 --format='%b' "$full_sha")"
  ANAME="$(git log -1 --format='%an' "$full_sha")"
  AEMAIL="$(git log -1 --format='%ae' "$full_sha")"

  if [[ "$ANAME" == "github-actions[bot]" ]]; then
    continue
  fi

  LOW_NAME="$(printf '%s' "$ANAME" | tr '[:upper:]' '[:lower:]')"
  LOW_EMAIL="$(printf '%s' "$AEMAIL" | tr '[:upper:]' '[:lower:]')"
  DISP_AUTHOR=""
  if [[ "$LOW_NAME" != *"github-actions"* && "$LOW_EMAIL" != *"github-actions"* && "$LOW_NAME" != *"[bot]" ]]; then
    if [[ "$LOW_EMAIL" =~ $NOREPLY_RE ]]; then
      DISP_AUTHOR="@${BASH_REMATCH[2]}"
    elif [[ -n "$ANAME" ]]; then
      DISP_AUTHOR="$ANAME"
    else
      DISP_AUTHOR="$AEMAIL"
    fi
  fi
  if [[ -n "$DISP_AUTHOR" ]]; then
    if ! printf '%s\n' "$CONTRIBUTORS" | grep -qxF "$DISP_AUTHOR"; then
      CONTRIBUTORS="$(append_line "$CONTRIBUTORS" "$DISP_AUTHOR")"
    fi
  fi

  C_SHORT="$(printf '%s' "$full_sha" | cut -c1-7)"
  IS_BREAKING=0
  if [[ "$SUBJECT" =~ $BREAKING_RE ]] || printf '%s\n' "$BODY" | grep -qE '(^BREAKING[ -]CHANGE:|BREAKING CHANGE)'; then
    IS_BREAKING=1
  fi

  # Infer primary area tag from commit diff when scope is omitted.
  CFILES="$(git diff-tree --no-commit-id --name-only -r "$full_sha" 2>/dev/null || true)"
  INFER_AREA=""
  if printf '%s\n' "$CFILES" | grep -q '^engine/'; then INFER_AREA="engine"; fi
  if printf '%s\n' "$CFILES" | grep -q '^panel/'; then
    INFER_AREA="${INFER_AREA:+${INFER_AREA}, }panel"
  fi
  if [[ -z "$INFER_AREA" ]] && printf '%s\n' "$CFILES" | grep -qE '^(\.github/|setup/|deploy\.py$)'; then
    INFER_AREA="infra"
  fi
  if [[ -z "$INFER_AREA" ]] && printf '%s\n' "$CFILES" | grep -qE '^(docs/|README\.md$)'; then
    INFER_AREA="docs"
  fi

  CTYPE=""
  if [[ "$SUBJECT" =~ $CONV_RE ]]; then
    CTYPE="$(printf '%s' "${BASH_REMATCH[1]}" | tr '[:upper:]' '[:lower:]')"
    RAW_SCOPE="${BASH_REMATCH[2]}"
    DESC="$(printf '%s' "${BASH_REMATCH[4]}" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
    if [[ -n "$RAW_SCOPE" ]]; then
      SCOPE_NAME="${RAW_SCOPE#(}"
      SCOPE_NAME="${SCOPE_NAME%)}"
      BULLET="- **${SCOPE_NAME}:** ${DESC} (\`${C_SHORT}\`)"
    elif [[ -n "$INFER_AREA" ]]; then
      BULLET="- **${INFER_AREA}:** ${DESC} (\`${C_SHORT}\`)"
    else
      BULLET="- ${DESC} (\`${C_SHORT}\`)"
    fi
  else
    DESC="$(printf '%s' "$SUBJECT" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
    if [[ -n "$INFER_AREA" ]]; then
      BULLET="- **${INFER_AREA}:** ${DESC} (\`${C_SHORT}\`)"
    else
      BULLET="- ${DESC} (\`${C_SHORT}\`)"
    fi
  fi

  if (( IS_BREAKING == 1 )); then
    BREAKING="$(append_line "$BREAKING" "$BULLET")"
  elif [[ "$CTYPE" == "feat" ]]; then
    FEATURES="$(append_line "$FEATURES" "$BULLET")"
  elif [[ "$CTYPE" == "fix" ]]; then
    FIXES="$(append_line "$FIXES" "$BULLET")"
  elif [[ "$CTYPE" == "refactor" || "$CTYPE" == "perf" || "$CTYPE" == "style" ]]; then
    REFACTORS="$(append_line "$REFACTORS" "$BULLET")"
  else
    MAINTENANCE="$(append_line "$MAINTENANCE" "$BULLET")"
  fi
done < <(git rev-list --no-merges $REV_RANGE)

{
  case "$CHANNEL" in
    test)
      echo "Test pre-release \`${TAG}\` (\`channel: test\`, commit \`${SHORT_SHA}\`). Production installs reject pre-releases and track only stable \`light\` releases from \`/releases/latest\`."
      ;;
    beta)
      echo "Beta pre-release \`${TAG}\` (\`channel: beta\`, commit \`${SHORT_SHA}\`). Production installs reject pre-releases and track only stable \`light\` releases from \`/releases/latest\`."
      ;;
    rc)
      echo "Release candidate \`${TAG}\` (\`channel: rc\`, commit \`${SHORT_SHA}\`). Eligible for stable production promotion (\`v${VERSION}\`, \`channel: light\`)."
      ;;
    light)
      echo "Official stable production release \`v${VERSION}\` (\`tag: ${TAG}\`, \`channel: light\`, commit \`${SHORT_SHA}\`)."
      ;;
    *)
      echo "Release \`${TAG}\` (\`channel: ${CHANNEL}\`, commit \`${SHORT_SHA}\`)."
      ;;
  esac
  echo ""

  echo "**Build transition:** ${PREV_LABEL} → \`${TAG}\` (\`channel: ${CHANNEL}\`)"
  if [[ -n "$PREV_TAG" ]]; then
    echo "**Compare:** [\`${PREV_TAG}...${TAG}\`](https://github.com/${REPO}/compare/${PREV_TAG}...${TAG})"
  fi
  echo ""

  if [[ -n "$AREA_TABLE" ]]; then
    echo "### Changes by Area"
    echo ""
    echo "| Area | Files | Diff |"
    echo "| --- | ---: | ---: |"
    printf '%s\n\n' "$AREA_TABLE"
  fi

  ANY=0
  if [[ -n "$BREAKING" ]];    then ANY=1; echo "### Breaking Changes";         printf '%s\n\n' "$BREAKING"; fi
  if [[ -n "$FEATURES" ]];    then ANY=1; echo "### Features";                 printf '%s\n\n' "$FEATURES"; fi
  if [[ -n "$FIXES" ]];       then ANY=1; echo "### Fixes";                    printf '%s\n\n' "$FIXES"; fi
  if [[ -n "$REFACTORS" ]];   then ANY=1; echo "### Improvements & Refactors"; printf '%s\n\n' "$REFACTORS"; fi
  if [[ -n "$MAINTENANCE" ]]; then ANY=1; echo "### Workflows, Docs & Maintenance"; printf '%s\n\n' "$MAINTENANCE"; fi
  if (( ANY == 0 )); then
    echo "### Changes"
    echo "- Build and version parity verification (no code diff since ${PREV_LABEL})."
    echo ""
  fi

  if [[ -n "$CONTRIBUTORS" ]]; then
    echo "### Contributors"
    printf '%s\n' "$CONTRIBUTORS" | paste -sd ',' - | sed 's/,/, /g'
    echo ""
  fi
} > "$OUT"
