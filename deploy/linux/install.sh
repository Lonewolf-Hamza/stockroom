#!/usr/bin/env bash
# Installs Stockroom as a service that starts with the server.
#   sudo ./install.sh            install, or update to this version (data is kept)
#   sudo ./install.sh uninstall  remove the service (data in /var/lib/stockroom is kept)
set -euo pipefail
cd "$(dirname "$0")"

if [ "$(id -u)" -ne 0 ]; then
  echo "Run this with sudo:  sudo ./install.sh"; exit 1
fi
if ! command -v systemctl >/dev/null; then
  echo "This server doesn't use systemd. Start Stockroom with: ./stockroom --data /var/lib/stockroom --no-browser"; exit 1
fi

if [ "${1:-}" = "uninstall" ]; then
  systemctl disable --now stockroom 2>/dev/null || true
  rm -f /etc/systemd/system/stockroom.service
  systemctl daemon-reload
  rm -rf /opt/stockroom
  echo "Stockroom was removed. Your data is still in /var/lib/stockroom (delete it yourself if you don't need it)."
  exit 0
fi

[ -f stockroom ] || { echo "Run this from the folder that contains the stockroom program."; exit 1; }
[ -f stockroom.service ] || { echo "stockroom.service is missing from this folder."; exit 1; }

id stockroom >/dev/null 2>&1 || useradd --system --home-dir /var/lib/stockroom --shell /usr/sbin/nologin stockroom
install -d -m 700 -o stockroom -g stockroom /var/lib/stockroom
install -d -m 755 /opt/stockroom
systemctl stop stockroom 2>/dev/null || true
install -m 755 stockroom /opt/stockroom/stockroom
install -m 644 stockroom.service /etc/systemd/system/stockroom.service
systemctl daemon-reload
systemctl enable --now stockroom

# Find the port (ADDR in stockroom.conf, default 8080) and open it in the firewall if one is running.
sleep 2
PORT=$(sed -n 's/^[[:space:]]*ADDR[[:space:]]*=.*:\([0-9]*\)[[:space:]]*$/\1/p' /var/lib/stockroom/stockroom.conf 2>/dev/null | tail -1)
PORT=${PORT:-8080}
if command -v ufw >/dev/null && ufw status | grep -q "Status: active"; then
  ufw allow "$PORT"/tcp >/dev/null && echo "Opened port $PORT in the firewall (ufw)."
elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
  firewall-cmd --permanent --add-port="$PORT"/tcp >/dev/null && firewall-cmd --reload >/dev/null && echo "Opened port $PORT in the firewall (firewalld)."
fi

echo
if systemctl is-active --quiet stockroom; then
  echo "Stockroom is running and will start by itself whenever this server starts."
else
  echo "Stockroom didn't start. See why with:  journalctl -u stockroom -n 50"; exit 1
fi
echo "  Data and settings: /var/lib/stockroom  (settings file: stockroom.conf)"
for ip in $(hostname -I 2>/dev/null); do case "$ip" in *:*) ;; *) echo "  Open: http://$ip:$PORT/";; esac; done
if [ -f /var/lib/stockroom/setup-link.txt ]; then
  echo; echo "First time? Create the Admin account with this link (replace localhost with the address above if you're on another computer):"
  tail -1 /var/lib/stockroom/setup-link.txt
fi
