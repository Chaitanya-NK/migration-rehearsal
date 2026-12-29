#!/usr/bin/env bash
# Prepares a new Ubuntu server. It is safe to run again. "make server-setup" copies it
# there and runs it as root.
set -euo pipefail
user="${1:?name the user who deploys}"

export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -qy docker.io docker-compose-v2 curl unattended-upgrades
systemctl enable --now docker
usermod -aG docker "$user"

# 65532 is the user inside our images.
install -d -o "$user" -g "$user" -m 755 /opt/rehearsal /opt/rehearsal/bin
install -d -o 65532 -g 65532 -m 700 /var/lib/rehearsal/tmp
install -d -m 755 /etc/rehearsal
if [ ! -e /etc/rehearsal/aws ]; then
  install -o "$user" -g 65532 -m 640 /dev/null /etc/rehearsal/aws
fi

cat > /etc/systemd/system/rehearsal-backup.service <<UNIT
[Unit]
Description=Back up the database of Migration Rehearsal
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
User=$user
ExecStart=/opt/rehearsal/backup.sh
UNIT
cat > /etc/systemd/system/rehearsal-backup.timer <<'UNIT'
[Unit]
Description=Back up the database of Migration Rehearsal every night

[Timer]
OnCalendar=*-*-* 20:40:00 UTC
RandomizedDelaySec=10m
Persistent=true

[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload
systemctl enable --now rehearsal-backup.timer
echo "The server is ready."
