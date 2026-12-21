#!/bin/sh
set -e

# Persisted server state (baselines, schedule, providers, secrets, history).
mkdir -p /var/lib/epd
chmod 0750 /var/lib/epd

# The environment file may hold the API token.
chmod 0600 /etc/default/epd

systemctl daemon-reload
systemctl enable epd.service
systemctl restart epd.service
