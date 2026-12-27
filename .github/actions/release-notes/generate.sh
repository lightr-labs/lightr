#!/usr/bin/env bash
set -euo pipefail

CHANNEL=""
VERSION=""
TAG=""
PREV_TAG=""
SHA=""
REPO="lightrlabs/lightr"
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

SHORT_SHA="$(printf '%s' "$SHA" | cut -c1-7)"
if [[ -n "$PREV_TAG" ]]; then
  REV_RANGE="${PREV_TAG}..HEAD"
  CHANGED_FILES="$(git diff --name-only "$PREV_TAG" HEAD 2>/dev/null || true)"
else
  REV_RANGE="-n 40 HEAD"
  CHANGED_FILES="$(git ls-files 2>/dev/null || true)"
fi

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

  if [[ "$SUBJECT" == "chore(dev): bump "* || "$ANAME" == "github-actions[bot]" ]]; then
    continue
  fi

  # Deduplicate human contributors (format GitHub noreply emails as @username).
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

  CTYPE=""
  if [[ "$SUBJECT" =~ $CONV_RE ]]; then
    CTYPE="$(printf '%s' "${BASH_REMATCH[1]}" | tr '[:upper:]' '[:lower:]')"
    RAW_SCOPE="${BASH_REMATCH[2]}"
    DESC="${BASH_REMATCH[4]}"
    DESC="${DESC//\[skip ci\]/}"
    DESC="$(printf '%s' "$DESC" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
    if [[ -n "$RAW_SCOPE" ]]; then
      SCOPE_NAME="${RAW_SCOPE#(}"
      SCOPE_NAME="${SCOPE_NAME%)}"
      BULLET="- **${SCOPE_NAME}:** ${DESC} (\`${C_SHORT}\`)"
    else
      BULLET="- ${DESC} (\`${C_SHORT}\`)"
    fi
  else
    DESC="${SUBJECT//\[skip ci\]/}"
    DESC="$(printf '%s' "$DESC" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
    BULLET="- ${DESC} (\`${C_SHORT}\`)"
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

AREAS=""
for area in engine panel docs .github; do
  if printf '%s\n' "$CHANGED_FILES" | grep -q "^${area}/"; then
    if [[ -z "$AREAS" ]]; then
      AREAS="\`${area}/\`"
    else
      AREAS="${AREAS}, \`${area}/\`"
    fi
  fi
done

{
  if [[ "$CHANNEL" == "dev" ]]; then
    echo "Development pre-release \`${VERSION}-dev\` built from \`dev\` at \`${SHORT_SHA}\` (\`channel: dev\`). Production installs track only stable \`light\` releases from \`/releases/latest\`."
  else
    echo "Official production release \`light ${VERSION}\` (\`tag: ${TAG}\`, \`channel: light\`, commit \`${SHORT_SHA}\`)."
  fi
  echo ""

  META=""
  if [[ -n "$AREAS" ]]; then
    META="**Areas:** ${AREAS}"
  fi
  if [[ -n "$PREV_TAG" ]]; then
    CMP_LINK="**Compare:** [\`${PREV_TAG}...${TAG}\`](https://github.com/${REPO}/compare/${PREV_TAG}...${TAG})"
    if [[ -n "$META" ]]; then
      META="${META} · ${CMP_LINK}"
    else
      META="${CMP_LINK}"
    fi
  fi
  if [[ -n "$META" ]]; then
    echo "$META"
    echo ""
  fi

  ANY=0
  if [[ -n "$BREAKING" ]];    then ANY=1; echo "### Breaking Changes";       printf '%s\n\n' "$BREAKING"; fi
  if [[ -n "$FEATURES" ]];    then ANY=1; echo "### Features";               printf '%s\n\n' "$FEATURES"; fi
  if [[ -n "$FIXES" ]];       then ANY=1; echo "### Fixes";                  printf '%s\n\n' "$FIXES"; fi
  if [[ -n "$REFACTORS" ]];   then ANY=1; echo "### Improvements & Refactors"; printf '%s\n\n' "$REFACTORS"; fi
  if [[ -n "$MAINTENANCE" ]]; then ANY=1; echo "### CI, Docs & Maintenance"; printf '%s\n\n' "$MAINTENANCE"; fi
  if (( ANY == 0 )); then
    echo "### Changes"
    echo "- Maintenance update and version sync."
    echo ""
  fi

  if [[ -n "$CONTRIBUTORS" ]]; then
    echo "### Contributors"
    printf '%s\n' "$CONTRIBUTORS" | paste -sd ',' - | sed 's/,/, /g'
    echo ""
  fi
} > "$OUT"
