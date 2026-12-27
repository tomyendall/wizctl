#!/usr/bin/env bash
set -Eeuo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "Please run this installer as root: sudo bash ./install.sh" >&2
  exit 1
fi

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
INSTALL_DIR="/opt/wizctl"
SERVICE_USER="wizctl"

for command in python3 node npm rsync systemctl; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "Required command not found: $command" >&2
    exit 1
  fi
done

python3 - <<'PY'
import sys
if sys.version_info < (3, 11):
    raise SystemExit("wizctl requires Python 3.11 or newer")
PY
node - <<'JS'
const [major, minor] = process.versions.node.split(".").map(Number);
if (!((major === 20 && minor >= 19) || major > 20 && (major !== 22 || minor >= 12) || major === 22 && minor >= 12)) {
  console.error("wizctl frontend requires Node.js 20.19+, 22.12+, or a later supported release");
  process.exit(1);
}
JS

if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --user-group --home-dir /var/lib/wizctl --shell /usr/sbin/nologin "$SERVICE_USER"
fi

install -d -o root -g root -m 0755 "$INSTALL_DIR"
if [[ "$SCRIPT_DIR" != "$INSTALL_DIR" ]]; then
  rsync -a --delete \
    --exclude='/.git/' \
    --exclude='/frontend/node_modules/' \
    --exclude='/frontend/dist/' \
    --exclude='/backend/.venv/' \
    --exclude='/backend/bulb.json' \
    "$SCRIPT_DIR/" "$INSTALL_DIR/"
fi

chown -R root:root "$INSTALL_DIR"
python3 -m venv "$INSTALL_DIR/backend/.venv"
"$INSTALL_DIR/backend/.venv/bin/pip" install --upgrade pip
"$INSTALL_DIR/backend/.venv/bin/pip" install -r "$INSTALL_DIR/backend/requirements.txt"

cd "$INSTALL_DIR/frontend"
npm install
npm run build

install -d -o root -g root -m 0755 /etc/systemd/system
install -m 0644 "$INSTALL_DIR/systemd/wizctl.service" /etc/systemd/system/wizctl.service
if [[ ! -e /etc/default/wizctl ]]; then
  install -m 0644 /dev/null /etc/default/wizctl
  cat > /etc/default/wizctl <<'EOF'
# Optional settings for the WiZ controller service.
WIZCTL_PORT=8000
WIZ_BULB_FILE=/var/lib/wizctl/bulb.json
WIZ_BROADCAST_ADDR=255.255.255.255
EOF
fi

grep -q '^WIZCTL_PORT=' /etc/default/wizctl || echo 'WIZCTL_PORT=8000' >> /etc/default/wizctl
grep -q '^WIZ_BULB_FILE=' /etc/default/wizctl || echo 'WIZ_BULB_FILE=/var/lib/wizctl/bulb.json' >> /etc/default/wizctl
grep -q '^WIZ_BROADCAST_ADDR=' /etc/default/wizctl || echo 'WIZ_BROADCAST_ADDR=255.255.255.255' >> /etc/default/wizctl

install -d -o "$SERVICE_USER" -g "$SERVICE_USER" -m 0750 /var/lib/wizctl
systemctl daemon-reload
systemctl enable --now wizctl.service
systemctl restart wizctl.service

echo
echo "wizctl is installed and running."
echo "Open http://<this-machine-ip>:$(. /etc/default/wizctl; printf '%s' "${WIZCTL_PORT:-8000}")/ from a device on your LAN."
echo "Service status: systemctl status wizctl"
