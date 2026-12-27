#!/usr/bin/env bash
set -euo pipefail
INSTALL_DIR=/opt/wizctl
SERVICE_USER=wizctl
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ $EUID -ne 0 ]]; then exec sudo -E bash "$0" "$@"; fi
if ! command -v go >/dev/null 2>&1; then
  echo "Go 1.23 or newer is required to build wizctl." >&2
  exit 1
fi
GO_VERSION="$(go version | awk '{print $3}' | sed 's/^go//')"
if [[ "$(printf '%s\n' 1.23 "$GO_VERSION" | sort -V | head -n1)" != "1.23" ]]; then
  echo "Go 1.23 or newer is required (found $GO_VERSION)." >&2
  exit 1
fi
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --home "$INSTALL_DIR" --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -o root -g "$SERVICE_USER" -m 0750 "$INSTALL_DIR"
install -d -o "$SERVICE_USER" -g "$SERVICE_USER" -m 0750 /var/lib/wizctl
install -m 0644 "$REPO_DIR/go.mod" "$INSTALL_DIR/go.mod"
install -m 0644 "$REPO_DIR/main.go" "$INSTALL_DIR/main.go"
rm -rf "$INSTALL_DIR/web"
install -d -o root -g "$SERVICE_USER" -m 0750 "$INSTALL_DIR/web"
install -m 0644 "$REPO_DIR/web/index.html" "$INSTALL_DIR/web/index.html"
(cd "$INSTALL_DIR" && GOTOOLCHAIN=local go build -trimpath -ldflags='-s -w' -o wizctl .)
chown root:"$SERVICE_USER" "$INSTALL_DIR/wizctl"
chmod 0750 "$INSTALL_DIR/wizctl"
install -m 0644 "$REPO_DIR/systemd/wizctl.service" /etc/systemd/system/wizctl.service
if [[ ! -f /etc/default/wizctl ]]; then
  printf 'WIZCTL_ADDR=0.0.0.0\nWIZCTL_PORT=8080\nWIZ_BROADCAST_ADDR=255.255.255.255\n' >/etc/default/wizctl
  chmod 0640 /etc/default/wizctl
fi
systemctl daemon-reload
systemctl enable wizctl.service
systemctl restart wizctl.service
printf '\nWiZ Controller installed. Open http://<server-ip>:8080\n'
