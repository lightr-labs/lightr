#!/usr/bin/env bash
set -euo pipefail

# Idempotent A-to-Z on-server installer and in-place upgrader for lightr.
# By default, captures the current files from the target git branch (default: rc),
# installs Docker, Caddy, latest Node.js LTS, latest npm, and latest Go directly
# on this server, builds the engine and standalone panel locally on this machine,
# and starts one systemd unit.
#
# Optional environment overrides:
#   GIT_REPO           Git repository URL (default: https://github.com/lightr-labs/lightr.git)
#   BRANCH             Branch to install from (default: rc)
#   INSTALL_DIR        Install root (default: /opt/lightr)
#   DATA_DIR           Persistent state directory (default: /var/lib/lightr)
#   CONFIG_DIR         Persistent config directory (default: /etc/lightr)
#   NODE_MAJOR         Override Node.js LTS major version (default: auto-resolved latest LTS)
#   GO_VERSION         Override Go toolchain version (default: auto-resolved latest stable)

GIT_REPO="${GIT_REPO:-https://github.com/lightr-labs/lightr.git}"
BRANCH="${BRANCH:-rc}"
NODE_MAJOR="${NODE_MAJOR:-}"
GO_VERSION="${GO_VERSION:-}"
INSTALL_DIR="${INSTALL_DIR:-/opt/lightr}"
DATA_DIR="${DATA_DIR:-/var/lib/lightr}"
CONFIG_DIR="${CONFIG_DIR:-/etc/lightr}"
BIN_LINK="/usr/local/bin/lightr"
UNIT_PATH="/etc/systemd/system/lightr.service"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "error: run install.sh as root (e.g. sudo bash install.sh)" >&2
  exit 1
fi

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

ensure_base_tools() {
  if need_cmd apt-get; then
    local missing=()
    for bin in curl tar awk git; do
      need_cmd "${bin}" || missing+=("${bin}")
    done
    if (( ${#missing[@]} > 0 )); then
      apt-get update -y
      apt-get install -y curl tar gawk git ca-certificates gnupg
    fi
  elif need_cmd dnf; then
    for bin in curl tar awk git; do
      if ! need_cmd "${bin}"; then
        dnf install -y curl tar gawk git ca-certificates
        break
      fi
    done
  fi
  for bin in curl tar awk git; do
    if ! need_cmd "${bin}"; then
      echo "error: required command '${bin}' is missing" >&2
      exit 1
    fi
  done
}

ensure_docker() {
  if need_cmd docker; then
    echo "      OK: $(docker --version)"
    systemctl enable --now docker >/dev/null 2>&1 || true
    return 0
  fi
  echo "      Installing Docker Engine + Compose + Buildx..."
  curl -fsSL https://get.docker.com | sh
  systemctl enable --now docker
  echo "      OK: $(docker --version)"
}

ensure_caddy() {
  if need_cmd caddy; then
    echo "      OK: caddy $(caddy version | awk '{print $1}')"
  else
    echo "      Installing Caddy..."
    if need_cmd apt-get; then
      apt-get update -y
      apt-get install -y debian-keyring debian-archive-keyring apt-transport-https curl gnupg
      curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
      curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
      chmod o+r /usr/share/keyrings/caddy-stable-archive-keyring.gpg /etc/apt/sources.list.d/caddy-stable.list
      apt-get update -y
      apt-get install -y caddy
    elif need_cmd dnf; then
      dnf install -y 'dnf-command(copr)' && dnf copr enable -y @caddy/caddy && dnf install -y caddy
    else
      echo "error: install Caddy manually and re-run install.sh" >&2
      exit 1
    fi
  fi
  if [[ ! -f /etc/caddy/Caddyfile ]]; then
    mkdir -p /etc/caddy
    cat > /etc/caddy/Caddyfile <<'CADDYEOF'
{
  admin 127.0.0.1:2019
}
CADDYEOF
  fi
  systemctl enable --now caddy >/dev/null 2>&1 || true
}

version_ge() {
  local a="$1" b="$2"
  [[ "$(printf '%s\n%s\n' "${b}" "${a}" | sort -V | head -n1)" == "${b}" ]]
}

resolve_latest_node_major() {
  if [[ -n "${NODE_MAJOR}" ]]; then
    echo "${NODE_MAJOR}"
    return 0
  fi
  local resolved=""
  resolved="$(curl -fsS --max-time 8 https://nodejs.org/dist/index.json 2>/dev/null \
    | grep -m1 '"lts":"[^"]' \
    | sed -n 's/.*"version":"v\([0-9][0-9]*\)\..*/\1/p' || true)"
  if [[ "${resolved}" =~ ^[0-9]+$ ]] && (( resolved >= 22 )); then
    echo "${resolved}"
    return 0
  fi
  echo "26"
}

resolve_latest_go_version() {
  if [[ -n "${GO_VERSION}" ]]; then
    echo "${GO_VERSION#go}"
    return 0
  fi
  local resolved=""
  resolved="$(curl -fsS --max-time 8 "https://go.dev/VERSION?m=text" 2>/dev/null | head -n1 | sed 's/^go//' | tr -d '[:space:]' || true)"
  if [[ "${resolved}" =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]]; then
    echo "${resolved}"
    return 0
  fi
  echo "1.27.5"
}

ensure_node_lts() {
  local target_major
  target_major="$(resolve_latest_node_major)"
  local cur_major="0"
  if need_cmd node; then
    cur_major="$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
  fi
  if (( cur_major < target_major )); then
    echo "      Installing latest Node.js ${target_major}.x LTS (found major=${cur_major})..."
    if need_cmd apt-get; then
      local setup_url="https://deb.nodesource.com/setup_${target_major}.x"
      if ! curl -fsSI --max-time 8 "${setup_url}" >/dev/null 2>&1; then
        setup_url="https://deb.nodesource.com/setup_26.x"
      fi
      curl -fsSL "${setup_url}" | bash -
      apt-get install -y nodejs
    elif need_cmd dnf; then
      dnf module reset -y nodejs >/dev/null 2>&1 || true
      dnf module enable -y "nodejs:${target_major}" >/dev/null 2>&1 || true
      dnf install -y nodejs
    else
      echo "error: install Node.js ${target_major}.x LTS manually and re-run install.sh" >&2
      exit 1
    fi
  fi
  local cur_npm="" latest_npm=""
  cur_npm="$(npm -v 2>/dev/null || true)"
  latest_npm="$(npm view npm version 2>/dev/null | tr -d '[:space:]' || true)"
  if [[ -z "${cur_npm}" || ( -n "${latest_npm}" && "${cur_npm}" != "${latest_npm}" ) ]]; then
    echo "      Upgrading npm (${cur_npm:-missing} -> ${latest_npm:-latest})..."
    npm install -g npm@latest --no-audit --no-fund
  fi
  echo "      OK: Node.js $(node -v), npm v$(npm -v)"
}

ensure_go() {
  export PATH="/usr/local/go/bin:${PATH}"
  local target_go cur_go=""
  target_go="$(resolve_latest_go_version)"
  if need_cmd go; then
    cur_go="$(go version | awk '{print $3}' | sed 's/^go//')"
    if version_ge "${cur_go}" "${target_go}"; then
      echo "      OK: go${cur_go}"
      return 0
    fi
    echo "      Upgrading Go (go${cur_go} -> go${target_go}, ${ARCH})..."
  else
    echo "      Installing Go ${target_go} (${ARCH})..."
  fi
  local go_tar="/tmp/go${target_go}.linux-${ARCH}.tar.gz"
  if curl -fL --progress-bar "https://go.dev/dl/go${target_go}.linux-${ARCH}.tar.gz" -o "${go_tar}"; then
    rm -rf /usr/local/go
    tar -C /usr/local -xzf "${go_tar}"
    rm -f "${go_tar}"
  elif [[ -n "${cur_go}" ]]; then
    rm -f "${go_tar}"
    echo "      WARN: failed to download go${target_go}; continuing with installed go${cur_go}"
    return 0
  else
    rm -f "${go_tar}"
    echo "error: failed to download Go ${target_go}" >&2
    exit 1
  fi
  echo "      OK: $(/usr/local/go/bin/go version)"
}

ensure_builders() {
  # 1. railpack
  if need_cmd railpack; then
    echo "      OK: railpack $(railpack --version 2>/dev/null | head -n1 || echo installed)"
  else
    echo "      Installing railpack CLI..."
    if curl -fsSL --max-time 60 https://railpack.com/install.sh | sh -s -- -y >/dev/null 2>&1 && need_cmd railpack; then
      echo "      OK: railpack $(railpack --version 2>/dev/null | head -n1 || echo installed) ($(command -v railpack))"
    else
      echo "      WARN: failed to install railpack CLI (can retry from Settings -> Builders)"
    fi
  fi

  # 2. nixpacks
  if need_cmd nixpacks; then
    echo "      OK: nixpacks $(nixpacks --version 2>/dev/null | head -n1 || echo installed)"
  else
    echo "      Installing nixpacks CLI..."
    if curl -fsSL --max-time 60 https://nixpacks.com/install.sh | bash -s -- -y >/dev/null 2>&1 && need_cmd nixpacks; then
      echo "      OK: nixpacks $(nixpacks --version 2>/dev/null | head -n1 || echo installed) ($(command -v nixpacks))"
    else
      echo "      WARN: failed to install nixpacks CLI (can retry from Settings -> Builders)"
    fi
  fi

  # 3. pack (Cloud Native Buildpacks)
  if need_cmd pack; then
    echo "      OK: pack $(pack version 2>/dev/null | head -n1 || echo installed)"
  else
    local pack_arch="linux"
    if [[ "${ARCH}" == "arm64" ]]; then
      pack_arch="linux-arm64"
    fi
    local pack_loc pack_tag pack_url
    pack_loc="$(curl -fsSLI --max-time 15 "https://github.com/buildpacks/pack/releases/latest" 2>/dev/null | awk 'tolower($1)=="location:"{print $2}' | tr -d '\r\n' || true)"
    pack_tag="${pack_loc##*/}"
    if [[ "${pack_tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+ ]]; then
      pack_url="https://github.com/buildpacks/pack/releases/download/${pack_tag}/pack-${pack_tag}-${pack_arch}.tgz"
      echo "      Installing pack ${pack_tag} (${pack_arch})..."
      if curl -fsSL --max-time 120 "${pack_url}" | tar -C /usr/local/bin --no-same-owner -xz pack >/dev/null 2>&1 && need_cmd pack; then
        echo "      OK: pack $(pack version 2>/dev/null | head -n1 || echo installed) ($(command -v pack))"
      else
        echo "      WARN: failed to install pack CLI (can retry from Settings -> Builders)"
      fi
    else
      echo "      WARN: could not resolve latest pack release tag (can retry from Settings -> Builders)"
    fi
  fi
}

resolve_access_url() {
  local cfg_host=""
  if [[ -f "${CONFIG_DIR}/config.yaml" ]]; then
    cfg_host="$(awk -F: '/^[[:space:]]*hostname[[:space:]]*:/ {sub(/^[[:space:]]*hostname[[:space:]]*:[[:space:]]*/, ""); gsub(/["'\'' ]/, ""); print; exit}' "${CONFIG_DIR}/config.yaml" 2>/dev/null || true)"
  fi
  if [[ -n "${cfg_host}" && "${cfg_host}" != "localhost" && "${cfg_host}" != "127.0.0.1" ]]; then
    echo "https://${cfg_host}"
    return 0
  fi
  local pub_ip=""
  pub_ip="$(curl -4fsS --max-time 3 https://api.ipify.org 2>/dev/null || true)"
  if [[ -z "${pub_ip}" ]]; then
    pub_ip="$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i !~ /^127\./ && $i !~ /:/){print $i; exit}}' || true)"
  fi
  if [[ -n "${pub_ip}" ]]; then
    echo "http://${pub_ip}"
    return 0
  fi
  echo "http://<server-ip>"
}

elapsed_since() {
  local start="$1"
  echo "$(( $(date +%s) - start ))s"
}

INSTALL_START="$(date +%s)"
TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/lightr-install.XXXXXX")"
trap 'rm -rf "${TMP_DIR}"' EXIT
SRC_DIR="${TMP_DIR}/src"

echo "[1/7] Installing & checking server prerequisites (arch=${ARCH}, branch=${BRANCH}, repo=${GIT_REPO})"
STEP_START="$(date +%s)"
ensure_base_tools
ensure_docker
ensure_caddy
ensure_node_lts
ensure_go
ensure_builders
echo "      done in $(elapsed_since "${STEP_START}")"

echo "[2/7] Fetching current ${BRANCH} source files from ${GIT_REPO}"
STEP_START="$(date +%s)"
git clone --depth 1 --progress --branch "${BRANCH}" "${GIT_REPO}" "${SRC_DIR}"
VERSION="$(tr -d '[:space:]' < "${SRC_DIR}/VERSION")"
COMMIT="$(git -C "${SRC_DIR}" rev-parse --short=7 HEAD)"
COMMIT_MSG="$(git -C "${SRC_DIR}" log -1 --format='%s')"
FILE_COUNT="$(git -C "${SRC_DIR}" ls-files | wc -l | tr -d '[:space:]')"
echo "      OK: version=${VERSION} commit=${COMMIT} files=${FILE_COUNT} (${COMMIT_MSG})"
echo "      done in $(elapsed_since "${STEP_START}")"

RELEASE_DIR="${INSTALL_DIR}/releases/${VERSION}"
STAGE_DIR="${RELEASE_DIR}.new"
mkdir -p "${INSTALL_DIR}/releases" "${DATA_DIR}" "${CONFIG_DIR}"
rm -rf "${STAGE_DIR}"
mkdir -p "${STAGE_DIR}/panel"

echo "[3/7] Building Go engine on server (version=${VERSION}, commit=${COMMIT}, arch=linux/${ARCH})"
STEP_START="$(date +%s)"
GO_BIN="$(command -v go)"
echo "      toolchain: $("${GO_BIN}" version)"
echo "      flags:     CGO_ENABLED=0 GOOS=linux GOARCH=${ARCH} -trimpath -buildvcs=false"
echo "      output:    ${STAGE_DIR}/lightr"
(
  cd "${SRC_DIR}/engine"
  echo "      -> downloading/verifying Go modules..."
  GOTOOLCHAIN=auto "${GO_BIN}" mod download 2>&1 | sed 's/^/         [go-mod] /'
  echo "      -> compiling engine packages (./cmd)..."
  GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" "${GO_BIN}" build -v \
    -trimpath -buildvcs=false \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o "${STAGE_DIR}/lightr" ./cmd 2>&1 | sed 's/^/         [go] /'
)
chmod +x "${STAGE_DIR}/lightr"
BIN_SIZE="$(du -h "${STAGE_DIR}/lightr" | awk '{print $1}')"
if need_cmd sha256sum; then
  BIN_SHA="$(sha256sum "${STAGE_DIR}/lightr" | awk '{print $1}')"
else
  BIN_SHA="$(shasum -a 256 "${STAGE_DIR}/lightr" | awk '{print $1}')"
fi
echo "      OK: ${STAGE_DIR}/lightr (${BIN_SIZE}, sha256=${BIN_SHA:0:16}...)"
echo "      done in $(elapsed_since "${STEP_START}")"

echo "[4/7] Building Next.js standalone panel on server"
STEP_START="$(date +%s)"
echo "      runtime:   Node.js $(node -v), npm v$(npm -v)"
echo "      source:    ${SRC_DIR}/panel"
echo "      output:    ${STAGE_DIR}/panel"
(
  cd "${SRC_DIR}/panel"
  echo "      -> installing dependencies (npm ci --no-audit --no-fund --legacy-peer-deps)..."
  npm ci --no-audit --no-fund --legacy-peer-deps --progress=true
  echo "      -> compiling Next.js standalone production bundle (npm run build)..."
  NEXT_TELEMETRY_DISABLED=1 npm run build
)
if [[ ! -f "${SRC_DIR}/panel/.next/standalone/server.js" ]]; then
  echo "error: panel standalone build missing server.js" >&2
  exit 1
fi
echo "      -> staging standalone server.js..."
cp -a "${SRC_DIR}/panel/.next/standalone/." "${STAGE_DIR}/panel/"
echo "      -> stripping local .env* files from staged panel..."
rm -f "${STAGE_DIR}/panel/.env" "${STAGE_DIR}/panel/.env.local" "${STAGE_DIR}/panel/.env."*.local
if [[ -d "${SRC_DIR}/panel/.next/static" ]]; then
  echo "      -> copying .next/static assets..."
  mkdir -p "${STAGE_DIR}/panel/.next/static"
  cp -a "${SRC_DIR}/panel/.next/static/." "${STAGE_DIR}/panel/.next/static/"
fi
if [[ -d "${SRC_DIR}/panel/public" ]]; then
  echo "      -> copying public/ assets..."
  mkdir -p "${STAGE_DIR}/panel/public"
  cp -a "${SRC_DIR}/panel/public/." "${STAGE_DIR}/panel/public/"
fi
cp -f "${SRC_DIR}/VERSION" "${STAGE_DIR}/VERSION"
cp -f "${SRC_DIR}/install.sh" "${STAGE_DIR}/install.sh"
chmod +x "${STAGE_DIR}/install.sh"
PANEL_SIZE="$(du -sh "${STAGE_DIR}/panel" | awk '{print $1}')"
echo "      OK: staged panel (${PANEL_SIZE}, server.js verified)"
echo "      done in $(elapsed_since "${STEP_START}")"

echo "[5/7] Activating ${INSTALL_DIR}/current -> releases/${VERSION}"
STEP_START="$(date +%s)"
if [[ -L "${INSTALL_DIR}/current" ]]; then
  echo "      previous:  $(readlink -f "${INSTALL_DIR}/current" 2>/dev/null || readlink "${INSTALL_DIR}/current")"
fi
rm -rf "${RELEASE_DIR}"
mv "${STAGE_DIR}" "${RELEASE_DIR}"
ln -sfn "${RELEASE_DIR}" "${INSTALL_DIR}/current"
ln -sfn "${INSTALL_DIR}/current/lightr" "${BIN_LINK}"
echo "      symlink:   ${INSTALL_DIR}/current -> ${RELEASE_DIR}"
echo "      binary:    ${BIN_LINK} -> ${INSTALL_DIR}/current/lightr"
echo "      done in $(elapsed_since "${STEP_START}")"

if [[ ! -f "${CONFIG_DIR}/config.yaml" ]]; then
  echo "[6/7] Writing initial ${CONFIG_DIR}/config.yaml and systemd unit"
  cat > "${CONFIG_DIR}/config.yaml" <<EOF
api_addr: 127.0.0.1:9090
panel_addr: 127.0.0.1:3000
panel_dir: ${INSTALL_DIR}/current/panel
internal_socket: /run/lightr/internal.sock
data_dir: ${DATA_DIR}
EOF
  chmod 0600 "${CONFIG_DIR}/config.yaml"
  echo "      api_addr=127.0.0.1:9090 panel_addr=127.0.0.1:3000 data_dir=${DATA_DIR}"
  echo "      internal_socket=/run/lightr/internal.sock mode=0600"
else
  echo "[6/7] Preserving existing ${CONFIG_DIR}/config.yaml and refreshing systemd unit"
  echo "      config:    ${CONFIG_DIR}/config.yaml (preserved)"
fi

cat > "${UNIT_PATH}" <<EOF
[Unit]
Description=lightr Unified Control Plane Appliance
After=network-online.target docker.service
Wants=network-online.target docker.service caddy.service

[Service]
Type=notify
Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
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
echo "      unit:      ${UNIT_PATH} (updated)"

echo "[7/7] Starting lightr.service and verifying health checks"
STEP_START="$(date +%s)"
echo "      -> systemctl daemon-reload"
systemctl daemon-reload
echo "      -> systemctl enable lightr"
systemctl enable lightr >/dev/null 2>&1 || true
echo "      -> systemctl restart lightr"
systemctl restart lightr

HEALTH_OK=0
HEALTH_BODY=""
for i in $(seq 1 25); do
  if HEALTH_BODY="$(curl -fsS --max-time 2 http://127.0.0.1:9090/healthz 2>/dev/null)"; then
    HEALTH_OK=1
    echo "      OK: engine /healthz healthy (attempt ${i}/25): ${HEALTH_BODY}"
    break
  fi
  echo "      waiting for engine (${i}/25)..."
  sleep 1
done
if [[ "${HEALTH_OK}" -ne 1 ]]; then
  echo "error: lightr failed health check — inspect: journalctl -u lightr -n 50 --no-pager" >&2
  exit 1
fi
PANEL_CODE="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 http://127.0.0.1:3000/ || echo "000")"
echo "      panel:     http://127.0.0.1:3000/ (HTTP ${PANEL_CODE})"
CADDY_STATE="$(systemctl is-active caddy 2>/dev/null || echo "unknown")"
echo "      caddy:     ${CADDY_STATE}"
echo "      done in $(elapsed_since "${STEP_START}")"

ACCESS_URL="$(resolve_access_url)"
echo ""
echo "Installed lightr v${VERSION} (${BRANCH} @ ${COMMIT}) directly on server in $(elapsed_since "${INSTALL_START}")"
echo "  Access URL:       ${ACCESS_URL}"
echo "  Engine binary:    ${BIN_LINK} (${BIN_SIZE})"
echo "  Panel bundle:     ${INSTALL_DIR}/current/panel (${PANEL_SIZE})"
BUILDERS_SUMMARY=""
for b in railpack nixpacks pack; do
  if need_cmd "${b}"; then
    BUILDERS_SUMMARY="${BUILDERS_SUMMARY:+${BUILDERS_SUMMARY}, }${b}"
  fi
done
echo "  Toolchains:       $("${GO_BIN}" version | awk '{print $3}'), Node.js $(node -v), npm v$(npm -v)"
echo "  Builders:         ${BUILDERS_SUMMARY:-none (docker/static only)}"
echo "  Data preserved:   ${DATA_DIR}"
echo "  Config preserved: ${CONFIG_DIR}/config.yaml"
echo "  Service status:   systemctl status lightr --no-pager"
