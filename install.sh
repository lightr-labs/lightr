#!/usr/bin/env bash
set -euo pipefail

# Idempotent single-command installer and in-place upgrader for lightr.
# Compatible with GitHub Releases (default) or any static HTTPS host (cPanel, object storage, CDN).
#
# Environment variables (all optional):
#   RELEASE_BASE_URL   Custom base URL hosting <channel>/manifest.json and <version>/lightr-<version>-linux-<arch>.tar.gz
#   CHANNEL            Release channel: stable | rc (default: stable)
#   VERSION            Optional explicit version X.Y.Z to install (default: 1.0.0 for direct GitHub release / manifest latest)
#   INSTALL_DIR        Install root (default: /opt/lightr)
#   DATA_DIR           Persistent state directory (default: /var/lib/lightr)
#   CONFIG_DIR         Persistent config directory (default: /etc/lightr)

CHANNEL="${CHANNEL:-stable}"
RELEASE_BASE_URL="${RELEASE_BASE_URL:-}"
VERSION="${VERSION:-}"
GITHUB_REPO="${GITHUB_REPO:-lightr-labs/lightr}"
INSTALL_DIR="${INSTALL_DIR:-/opt/lightr}"
DATA_DIR="${DATA_DIR:-/var/lib/lightr}"
CONFIG_DIR="${CONFIG_DIR:-/etc/lightr}"
BIN_LINK="/usr/local/bin/lightr"
UNIT_PATH="/etc/systemd/system/lightr.service"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "error: run install.sh as root (e.g. sudo bash install.sh)" >&2
  exit 1
fi

case "${CHANNEL}" in
  rc|stable) ;;
  *)
    echo "error: CHANNEL must be 'rc' or 'stable' (got '${CHANNEL}')" >&2
    exit 1
    ;;
esac

UNAME_ARCH="$(uname -m)"
case "${UNAME_ARCH}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "error: unsupported architecture '${UNAME_ARCH}'" >&2
    exit 1
    ;;
esac

need_cmd() {
  command -v "$1" >/dev/null 2>&1
}

ensure_node_lts() {
  if need_cmd node; then
    local major
    major="$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
    if [[ "${major}" -ge 20 ]]; then
      echo "==> Node.js $(node -v) detected"
      return 0
    fi
  fi
  echo "==> Installing Node.js 22 LTS"
  if need_cmd apt-get; then
    curl -fsSL https://deb.nodesource.com/setup_22.x | bash -
    apt-get install -y nodejs
  elif need_cmd dnf; then
    dnf module install -y nodejs:22 || dnf install -y nodejs
  else
    echo "error: install Node.js >= 20 LTS manually and re-run install.sh" >&2
    exit 1
  fi
}

check_prereqs() {
  for bin in curl tar awk; do
    if ! need_cmd "${bin}"; then
      echo "error: required command '${bin}' is missing" >&2
      exit 1
    fi
  done
  if ! need_cmd docker; then
    echo "warning: docker not found — install Docker Engine before running workloads" >&2
  fi
  if ! need_cmd caddy; then
    echo "warning: caddy not found — install Caddy for automatic HTTPS routing" >&2
  fi
  ensure_node_lts
}

sha256_file() {
  if need_cmd sha256sum; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

json_get() {
  local file="$1" key="$2"
  node -e "const fs=require('fs');const d=JSON.parse(fs.readFileSync(process.argv[1],'utf8'));const v=d[process.argv[2]];if(v!==undefined&&v!==null)process.stdout.write(String(v));" "$file" "$key"
}

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/lightr-install.XXXXXX")"
trap 'rm -rf "${TMP_DIR}"' EXIT

echo "[1/7] Checking prerequisites (arch=${ARCH}, channel=${CHANNEL})"
check_prereqs

TARBALL_URL=""
EXPECTED_SHA=""
BASE=""
if [[ -n "${RELEASE_BASE_URL}" ]]; then
  BASE="${RELEASE_BASE_URL%/}"
  MANIFEST_FILE="${TMP_DIR}/manifest.json"
  if [[ -z "${VERSION}" ]]; then
    echo "[2/7] Fetching manifest from ${BASE}/${CHANNEL}/manifest.json"
    curl -fsSL "${BASE}/${CHANNEL}/manifest.json" -o "${MANIFEST_FILE}"
    VERSION="$(json_get "${MANIFEST_FILE}" version)"
    TARBALL_URL="$(json_get "${MANIFEST_FILE}" tarball_url)"
    EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" sha256)"
  else
    echo "[2/7] Fetching manifest for v${VERSION} from ${BASE}/${VERSION}/manifest.json"
    if curl -fsSL "${BASE}/${VERSION}/manifest.json" -o "${MANIFEST_FILE}" 2>/dev/null; then
      TARBALL_URL="$(json_get "${MANIFEST_FILE}" tarball_url)"
      EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" sha256)"
    else
      TARBALL_URL="${BASE}/${VERSION}/lightr-${VERSION}-linux-${ARCH}.tar.gz"
    fi
  fi
else
  if [[ -z "${VERSION}" ]]; then
    echo "[2/7] Resolving latest stable release from github.com/${GITHUB_REPO}"
    LATEST_TAG="$(curl -fsSL "https://api.github.com/repos/${GITHUB_REPO}/releases/latest" | node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>{const j=JSON.parse(s);process.stdout.write(String(j.tag_name||''));})")"
    VERSION="${LATEST_TAG#v}"
  else
    echo "[2/7] Using explicit release v${VERSION} from github.com/${GITHUB_REPO}"
  fi
  BASE="https://github.com/${GITHUB_REPO}/releases/download/v${VERSION}"
  MANIFEST_FILE="${TMP_DIR}/manifest.json"
  if curl -fsSL "${BASE}/manifest-${ARCH}.json" -o "${MANIFEST_FILE}" 2>/dev/null; then
    EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" sha256)"
    [[ -z "${EXPECTED_SHA}" ]] && EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" artifact_sha256)"
  elif [[ "${ARCH}" == "amd64" ]] && curl -fsSL "${BASE}/manifest.json" -o "${MANIFEST_FILE}" 2>/dev/null; then
    EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" sha256)"
    [[ -z "${EXPECTED_SHA}" ]] && EXPECTED_SHA="$(json_get "${MANIFEST_FILE}" artifact_sha256)"
  fi
  TARBALL_URL="${BASE}/lightr-${VERSION}-linux-${ARCH}.tar.gz"
fi

if [[ -z "${VERSION}" ]]; then
  echo "error: could not resolve target version from manifest" >&2
  exit 1
fi
if [[ ! "${VERSION}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "error: version must strictly match X.Y.Z with no pre-release suffix (got '${VERSION}')" >&2
  exit 1
fi

TAR_NAME="lightr-${VERSION}-linux-${ARCH}.tar.gz"
if [[ -z "${TARBALL_URL}" ]]; then
  TARBALL_URL="${BASE}/${VERSION}/${TAR_NAME}"
elif [[ "${TARBALL_URL}" != http://* && "${TARBALL_URL}" != https://* ]]; then
  TARBALL_URL="${BASE}/${VERSION}/${TARBALL_URL}"
fi

TAR_FILE="${TMP_DIR}/${TAR_NAME}"
echo "[3/7] Downloading ${TARBALL_URL}"
curl -fL --progress-bar "${TARBALL_URL}" -o "${TAR_FILE}"

if [[ -z "${EXPECTED_SHA}" ]]; then
  for cs_url in "${BASE}/checksums.txt" "${BASE}/${VERSION}/checksums.txt"; do
    if curl -fsSL "${cs_url}" -o "${TMP_DIR}/checksums.txt" 2>/dev/null; then
      EXPECTED_SHA="$(grep " ${TAR_NAME}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}' | head -n 1 || true)"
      [[ -n "${EXPECTED_SHA}" ]] && break
    fi
  done
fi

if [[ -z "${EXPECTED_SHA}" ]]; then
  echo "error: missing SHA-256 checksum for ${TAR_NAME}; refusing unverified install" >&2
  exit 1
fi

echo "[4/7] Verifying SHA-256 checksum"
ACTUAL_SHA="$(sha256_file "${TAR_FILE}")"
if [[ "${ACTUAL_SHA}" != "${EXPECTED_SHA}" ]]; then
  echo "error: SHA-256 mismatch (expected=${EXPECTED_SHA}, actual=${ACTUAL_SHA})" >&2
  exit 1
fi
echo "      OK: ${ACTUAL_SHA}"

echo "[5/7] Extracting to ${INSTALL_DIR}/releases/${VERSION}"
RELEASE_DIR="${INSTALL_DIR}/releases/${VERSION}"
mkdir -p "${INSTALL_DIR}/releases" "${DATA_DIR}" "${CONFIG_DIR}"
rm -rf "${RELEASE_DIR}.new"
mkdir -p "${RELEASE_DIR}.new"
tar -xzf "${TAR_FILE}" -C "${RELEASE_DIR}.new"
chmod +x "${RELEASE_DIR}.new/lightr"

rm -rf "${RELEASE_DIR}"
mv "${RELEASE_DIR}.new" "${RELEASE_DIR}"

ln -sfn "${RELEASE_DIR}" "${INSTALL_DIR}/current"
ln -sfn "${INSTALL_DIR}/current/lightr" "${BIN_LINK}"

if [[ ! -f "${CONFIG_DIR}/config.yaml" ]]; then
  echo "[6/7] Writing initial ${CONFIG_DIR}/config.yaml"
  cat > "${CONFIG_DIR}/config.yaml" <<EOF
api_addr: 127.0.0.1:9090
panel_addr: 127.0.0.1:3000
panel_dir: ${INSTALL_DIR}/current/panel
internal_socket: /run/lightr/internal.sock
data_dir: ${DATA_DIR}
$( [[ -n "${RELEASE_BASE_URL}" ]] && echo "release_base_url: ${BASE}" )
EOF
  chmod 0600 "${CONFIG_DIR}/config.yaml"
else
  echo "[6/7] Preserving existing ${CONFIG_DIR}/config.yaml"
fi

echo "[7/7] Restarting lightr.service and waiting for /healthz"
cat > "${UNIT_PATH}" <<EOF
[Unit]
Description=lightr Unified Control Plane Appliance
After=network-online.target docker.service
Wants=network-online.target docker.service caddy.service

[Service]
Type=notify
ExecStart=${BIN_LINK} serve --config ${CONFIG_DIR}/config.yaml
Restart=always
RestartSec=2s
StartLimitIntervalSec=0
WatchdogSec=30s
RuntimeDirectory=lightr
RuntimeDirectoryMode=0700
UMask=0077
OOMScoreAdjust=-300
LimitNOFILE=65536
TasksMax=4096
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=${DATA_DIR} ${CONFIG_DIR} /run/lightr
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
StandardOutput=journal
StandardError=journal
SyslogIdentifier=lightr

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable lightr >/dev/null 2>&1 || true
systemctl restart lightr

HEALTH_OK=0
for i in $(seq 1 20); do
  if curl -fsS http://127.0.0.1:9090/healthz >/dev/null 2>&1; then
    HEALTH_OK=1
    echo "      OK: /healthz healthy (attempt ${i}/20)"
    break
  fi
  echo "      waiting for /healthz (${i}/20)..."
  sleep 1
done

if [[ "${HEALTH_OK}" -ne 1 ]]; then
  echo "error: lightr failed health check — inspect: journalctl -u lightr -n 50 --no-pager" >&2
  exit 1
fi

echo ""
echo "Installed lightr v${VERSION} (${CHANNEL})"
echo "  Data preserved:   ${DATA_DIR}"
echo "  Config preserved: ${CONFIG_DIR}/config.yaml"
echo "  Service status:   systemctl status lightr --no-pager"
echo "  First-run setup:  open your server hostname in a browser"
