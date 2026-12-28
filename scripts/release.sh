#!/usr/bin/env bash
set -euo pipefail

# Zero-CI unified appliance release packager for lightr.
# Produces:
#   dist/releases/<version>/lightr-<version>-linux-<arch>.tar.gz
#   dist/releases/<version>/checksums.txt
#   dist/releases/<version>/manifest.json
#   dist/releases/<version>/RELEASE_NOTES.md

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ARCH="${ARCH:-amd64}"
CHANNEL="${CHANNEL:-stable}"
RELEASE_BASE_URL="${RELEASE_BASE_URL:-}"
MIN_UPGRADE_VERSION="${MIN_UPGRADE_VERSION:-1.0.0}"

read_version() {
  tr -d '[:space:]' < "$1"
}

ROOT_VER="$(read_version "${ROOT_DIR}/VERSION")"
ENGINE_VER="$(read_version "${ROOT_DIR}/engine/VERSION")"
PANEL_VER="$(read_version "${ROOT_DIR}/panel/VERSION")"

if [[ "${ROOT_VER}" != "${ENGINE_VER}" || "${ROOT_VER}" != "${PANEL_VER}" ]]; then
  echo "error: VERSION parity mismatch (root=${ROOT_VER}, engine=${ENGINE_VER}, panel=${PANEL_VER})" >&2
  exit 1
fi

VERSION="${VERSION:-${ROOT_VER}}"
if [[ ! "${VERSION}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "error: VERSION must strictly match X.Y.Z with no pre-release suffix (got '${VERSION}')" >&2
  exit 1
fi
case "${CHANNEL}" in
  stable|rc) ;;
  *)
    echo "error: CHANNEL must be 'stable' or 'rc' (got '${CHANNEL}')" >&2
    exit 1
    ;;
esac

COMMIT="$(git -C "${ROOT_DIR}" rev-parse --short=12 HEAD 2>/dev/null || echo "unknown")"
RELEASED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
OUT_DIR="${ROOT_DIR}/dist/releases/${VERSION}"
STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/lightr-release.XXXXXX")"
trap 'rm -rf "${STAGE_DIR}"' EXIT

mkdir -p "${OUT_DIR}" "${STAGE_DIR}/pkg/panel"

echo "==> Building static Linux engine binary (${VERSION}, ${CHANNEL}, linux/${ARCH})"
(
  cd "${ROOT_DIR}/engine"
  CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.builtAt=${RELEASED_AT}" \
    -o "${STAGE_DIR}/pkg/lightr" \
    ./cmd
)

echo "==> Building Next.js standalone panel bundle"
(
  cd "${ROOT_DIR}/panel"
  if [[ ! -d node_modules ]]; then
    npm ci
  fi
  NEXT_TELEMETRY_DISABLED=1 npm run build
)

STANDALONE_DIR="${ROOT_DIR}/panel/.next/standalone"
if [[ ! -f "${STANDALONE_DIR}/server.js" ]]; then
  echo "error: ${STANDALONE_DIR}/server.js not found; ensure output: 'standalone' is set" >&2
  exit 1
fi

cp -a "${STANDALONE_DIR}/." "${STAGE_DIR}/pkg/panel/"
# Strip any local .env files copied by Next.js standalone so zero local secrets ship in release bundles.
rm -f "${STAGE_DIR}/pkg/panel/.env" "${STAGE_DIR}/pkg/panel/.env.local" "${STAGE_DIR}/pkg/panel/.env."*.local
if [[ -d "${ROOT_DIR}/panel/.next/static" ]]; then
  mkdir -p "${STAGE_DIR}/pkg/panel/.next/static"
  cp -a "${ROOT_DIR}/panel/.next/static/." "${STAGE_DIR}/pkg/panel/.next/static/"
fi
if [[ -d "${ROOT_DIR}/panel/public" ]]; then
  mkdir -p "${STAGE_DIR}/pkg/panel/public"
  cp -a "${ROOT_DIR}/panel/public/." "${STAGE_DIR}/pkg/panel/public/"
fi
cp -f "${ROOT_DIR}/VERSION" "${STAGE_DIR}/pkg/VERSION"
cp -f "${ROOT_DIR}/install.sh" "${STAGE_DIR}/pkg/install.sh"
chmod +x "${STAGE_DIR}/pkg/lightr" "${STAGE_DIR}/pkg/install.sh"

TAR_NAME="lightr-${VERSION}-linux-${ARCH}.tar.gz"
TAR_PATH="${OUT_DIR}/${TAR_NAME}"

echo "==> Packaging ${TAR_PATH}"
tar -C "${STAGE_DIR}/pkg" -czf "${TAR_PATH}" .

if command -v sha256sum >/dev/null 2>&1; then
  SHA256="$(sha256sum "${TAR_PATH}" | awk '{print $1}')"
else
  SHA256="$(shasum -a 256 "${TAR_PATH}" | awk '{print $1}')"
fi

if stat -c%s "${TAR_PATH}" >/dev/null 2>&1; then
  SIZE_BYTES="$(stat -c%s "${TAR_PATH}")"
else
  SIZE_BYTES="$(stat -f%z "${TAR_PATH}")"
fi

if [[ -n "${RELEASE_BASE_URL}" ]]; then
  TARBALL_URL="${RELEASE_BASE_URL%/}/${VERSION}/${TAR_NAME}"
else
  TARBALL_URL="${TAR_NAME}"
fi

cat > "${OUT_DIR}/checksums.txt" <<EOF
${SHA256}  ${TAR_NAME}
EOF

cat > "${OUT_DIR}/manifest.json" <<EOF
{
  "version": "${VERSION}",
  "channel": "${CHANNEL}",
  "released_at": "${RELEASED_AT}",
  "commit": "${COMMIT}",
  "min_upgrade_version": "${MIN_UPGRADE_VERSION}",
  "tarball_url": "${TARBALL_URL}",
  "sha256": "${SHA256}",
  "size_bytes": ${SIZE_BYTES},
  "highlights": {
    "added": [
      "Unified single-host appliance combining Go engine and Next.js standalone panel under one lightr.service (zero PM2)",
      "Keyless host-local Unix socket transport (/run/lightr/internal.sock, 0600) with strict user session and org checks",
      "Scoped expiring API keys manager under Settings -> Security -> API Keys for public /v1/* automation",
      "Dedicated Default Database Wildcard Domain (*.db.*) with permanent 6-char hostnames, edit prefix, regenerate, custom replace, and delete",
      "Private authenticated, no-index (X-Robots-Tag + robots.txt), auto-rotating 6-char per-build preview domains (*.pre.*)",
      "Complete Jobs console with Queue & Runs (logs, retry, cancel), Schedules (7 kinds + next_run_at), and live Configuration",
      "Built-in Go L4 Protocol/SNI database router on standard default ports (5432, 3306, 6379, 27017, 9440)",
      "First-run single-hostname setup replacing manual PANEL_URL/API_URL/API_KEY configuration, plus live Running apps topbar indicator",
      "Zero-CI release packager (scripts/release.sh), idempotent host-anywhere install.sh, and upgraded Release Card"
    ],
    "fixed": [
      "Removed production domain fallback in Project Preview tab and preview fallback in database external routing",
      "Fixed preview proxy SAMEORIGIN framing, HTML/CSS/Next.js/Vite root-relative asset rewriting, and localhost/internal redirect rewriting",
      "Fixed Turbopack client bundle node:fs error and preserved paired manifest APIs in engine/system/manifest.go",
      "Enforced per-job queue execution timeout (exit 124 on deadline exceeded) and hot-reload of renewed Caddy TLS certs by mtime",
      "Removed unused legacy pair.tsx component and aligned default release channel to stable"
    ],
    "security": [
      "Stripped Authorization, Cookie, Proxy-Authorization, X-Api-Key, and X-Lightr-* headers in servicePreviewProxy before reaching user containers",
      "Blocked /internal/* with 404 in headless Caddy mode and rejected forwarded headers on /internal/caddy/ask",
      "Tightened L4 router initial packet limit to 16 KiB, 5s handshake deadline, and post-handshake tlsConn deadline reset",
      "Enforced pure X.Y.Z SemVer and mandatory SHA-256 verification before stopping or replacing /opt/lightr"
    ],
    "notes": [
      "Zero-data-loss in-place upgrade preserves /etc/lightr/config.yaml, master.key, /var/lib/lightr/state.db, and all Docker volumes",
      "Migration 005_appliance.sql runs automatically on startup",
      "Databases requiring external access must configure a Default Database Wildcard Domain under Domains -> Database or attach a custom domain"
    ]
  }
}
EOF

cat > "${OUT_DIR}/RELEASE_NOTES.md" <<EOF
# lightr ${VERSION} (${CHANNEL})

- **Released:** ${RELEASED_AT}
- **Commit:** \`${COMMIT}\`
- **Archive:** \`${TAR_NAME}\` (${SIZE_BYTES} bytes)
- **SHA-256:** \`${SHA256}\`

## Added
- **Unified single-host, single-hostname appliance**: Static Go binary supervises bundled Next.js standalone panel (\`127.0.0.1:3000\`) with bounded backoff (\`1s -> 10s\`) and clean process-group shutdown under a single \`lightr.service\` unit (zero PM2). Single-hostname Caddy routing sends \`/v1/*\`, \`/health\`, \`/healthz\`, \`/__lightr/callback\`, and \`/__lightr_preview_cb\` to the engine (\`127.0.0.1:9090\`) and \`/*\` to the panel.
- **Keyless internal Unix socket + scoped public API keys**: Internal SSR/BFF calls use \`/run/lightr/internal.sock\` (\`0600\`) while strictly enforcing user sessions and org membership. Public \`/v1/*\` stays compatible with SHA-256 hashed, scoped, expiring API keys managed in **Settings -> Security -> API Keys** (\`005_appliance.sql\`).
- **First-run hostname setup & Running apps indicator**: Replaced manual \`PANEL_URL\`/\`API_URL\`/\`API_KEY\` setup with a single-hostname screen; replaced topbar engine status pill with live \`N running\` projects indicator.
- **Dedicated Default Database Wildcard Domain (\`*.db.*\`)**: Separate org-level config (\`GET/PUT /v1/domains/database\`, **Domains -> Database** tab), zero fallback to preview domains, permanent strictly 6-char hostnames (\`<6randc>.<db_base>\`), plus edit prefix, regenerate, custom domain replace, and delete (\`PATCH/DELETE /v1/services/{id}/database-domain\`).
- **Private authenticated, no-index, auto-rotating 6-char previews (\`*.pre.*\`)**: Strictly 6-char hostnames (\`<6randc>.<preview_base>\`), auto-assigned on create/wildcard-save/reconcile/list and auto-rotated on every successful build. Protected by Caddy \`forward_auth\` (\`/internal/caddy/preview-auth\`), signed cross-domain callback (\`/__lightr_preview_cb?token=...\`), \`X-Robots-Tag: noindex, nofollow, noarchive, nosnippet\`, and \`/robots.txt\` \`Disallow: /\`.
- **Complete Jobs console**: \`Queue & Runs\` (logs dialog, retry, cancel), \`Schedules\` (7 kinds: \`exec\`, \`backup\`, \`http\`, \`prune\`, \`reconcile\`, \`state\`, \`oneoff\` with \`next_run_at\` and edit modal), and editable \`Configuration\` (\`GET/PUT /v1/jobs/config\`).
- **Built-in Go L4 Protocol/SNI database router**: Standard default ports (\`5432\`, \`3306\`, \`6379\`, \`27017\`, \`9440\`) keeping databases strictly isolated on \`lightr_net_<org_id>\` with zero direct host port bindings.
- **Zero-CI release packager & installer**: \`scripts/release.sh\`, idempotent \`install.sh\`, and upgraded Release Card in **Settings -> System**.

## Security & Bug Fixes
- Stripped \`Authorization\`, \`Cookie\`, \`Proxy-Authorization\`, \`X-Api-Key\`, and \`X-Lightr-*\` headers in \`servicePreviewProxy\` before proxying to untrusted user app containers.
- Blocked \`/internal/*\` with \`404\` in headless Caddy mode and rejected forwarded headers on \`/internal/caddy/ask\`.
- Lowered L4 router \`maxPGStartupLen\` to \`16 KiB\`, tightened handshake read deadline to \`5s\`, cleared post-handshake \`tlsConn\` deadline, and added \`mtime\`-checked hot reload for renewed Caddy TLS certificates.
- Enforced per-job queue execution timeout (\`TimeoutSec\`, exit code \`124\`).
- Removed production domain fallback from Preview tab and preview fallback from DB routing/URIs; fixed \`SAMEORIGIN\` preview proxy framing, HTML/CSS/asset rewriting, and \`localhost\`/internal redirect rewriting.
- Fixed Turbopack client bundle \`node:fs\` error, restored paired manifest APIs in \`engine/system/manifest.go\`, removed unused \`panel/src/components/auth/pair.tsx\`, added \`dist/\` + \`engine/dist/\` to \`.gitignore\`, and enforced pure \`X.Y.Z\` SemVer across \`scripts/release.sh\` and \`install.sh\`.

## Install / Upgrade (No CI, Zero Data Loss)

\`\`\`bash
RELEASE_BASE_URL="${RELEASE_BASE_URL:-https://releases.example.com/lightr}" CHANNEL=${CHANNEL} bash install.sh
\`\`\`

Upload all files in \`dist/releases/${VERSION}/\` to \`<RELEASE_BASE_URL>/${VERSION}/\` and copy \`manifest.json\` to \`<RELEASE_BASE_URL>/${CHANNEL}/manifest.json\`.
EOF

echo "==> Done! Upload ${OUT_DIR}/ (and copy manifest.json to <base>/${CHANNEL}/manifest.json)."
ls -lh "${OUT_DIR}"
