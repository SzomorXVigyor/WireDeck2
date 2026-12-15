#!/bin/sh
# Joins the WireGuard network from the bind-mounted config, then serves Modbus TCP on every interface.
set -e
CONF="${WG_CONF:-/config/wg0.conf}"
[ -f "$CONF" ] || { echo "[entrypoint] missing WireGuard config at $CONF" >&2; exit 1; }
mkdir -p /run/wireguard && chmod 700 /run/wireguard
# DNS = needs resolvconf, which the container does not have.
sed '/^[[:space:]]*[Dd][Nn][Ss][[:space:]]*=/d' "$CONF" > /run/wireguard/wg0.conf
chmod 600 /run/wireguard/wg0.conf
wg-quick up /run/wireguard/wg0.conf
rm -f /run/wireguard/wg0.conf
exec /usr/local/bin/modbus-sim
