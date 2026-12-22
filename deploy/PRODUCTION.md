# WireDeck Deployment Guide (Prod, Staging, Local)

Production and Staging pull prebuilt images from GitHub Container Registry (`ghcr.io/szomorxvigyor/wiredeck2/*`) — no source code, Go toolchain, or Node.js is needed on those hosts. Local builds all 7 WireDeck images directly from this repository.

| Environment | Compose File | Env Template | Images | TLS / Certs | Mail |
|---|---|---|---|---|---|
| **Production** | `deploy/docker-compose.prod.yml` | `deploy/.env.prod.example` | GHCR (`ghcr.io`) | Built-in Traefik Let's Encrypt (`80`/`443`) | Real SMTP via MailGopher |
| **Staging** | `deploy/docker-compose.staging.yml` | `deploy/.env.staging.example` | GHCR (`ghcr.io`) | **External proxy** terminates TLS on `443` and forwards HTTP + WS to `STAGING_HTTP_BIND` (`127.0.0.1:8080`) | Real SMTP via MailGopher |
| **Local** | `deploy/docker-compose.local.yml` | `deploy/.env.local.example` | **Local source builds** | **None** — plain HTTP on `http://localhost:8080` | Built-in **Mailpit** (`http://localhost:18025`) |

---

## 1. Bulk Download Deploy Files (No Git Clone Needed)

Run one of these snippets inside the folder where you want to deploy WireDeck (for a **private repo**, add `-H "Authorization: Bearer <GITHUB_PAT>"` to each `curl` command):

### Production
```bash
BASE="https://raw.githubusercontent.com/SzomorXVigyor/WireDeck2/main/deploy"
mkdir -p traefik
curl -fsSL "$BASE/docker-compose.prod.yml" -o docker-compose.prod.yml
curl -fsSL "$BASE/traefik/dynamic.yml"     -o traefik/dynamic.yml
curl -fsSL "$BASE/.env.prod.example"       -o .env
chmod 600 .env
```

### Staging
```bash
BASE="https://raw.githubusercontent.com/SzomorXVigyor/WireDeck2/main/deploy"
mkdir -p traefik
curl -fsSL "$BASE/docker-compose.staging.yml" -o docker-compose.staging.yml
curl -fsSL "$BASE/traefik/dynamic.staging.yml" -o traefik/dynamic.staging.yml
curl -fsSL "$BASE/.env.staging.example"       -o .env
chmod 600 .env
```

### Download All Deploy Files at Once (Prod + Staging + Local)
```bash
BASE="https://raw.githubusercontent.com/SzomorXVigyor/WireDeck2/main/deploy"
mkdir -p traefik
for f in \
  docker-compose.prod.yml \
  docker-compose.staging.yml \
  docker-compose.local.yml \
  .env.prod.example \
  .env.staging.example \
  .env.local.example \
  traefik/dynamic.yml \
  traefik/dynamic.staging.yml \
  traefik/dynamic.local.yml \
  PRODUCTION.md; do
  curl -fsSL "$BASE/$f" -o "$f"
done
```

---

## 2. File Layout per Environment

You only need **3 files** from `deploy/` per environment:

### Production
```text
.
├── docker-compose.prod.yml   <- deploy/docker-compose.prod.yml
├── .env                      <- deploy/.env.prod.example (filled with secrets)
└── traefik/
    └── dynamic.yml           <- deploy/traefik/dynamic.yml
```

### Staging
```text
.
├── docker-compose.staging.yml  <- deploy/docker-compose.staging.yml
├── .env                        <- deploy/.env.staging.example (filled with secrets)
└── traefik/
    └── dynamic.staging.yml     <- deploy/traefik/dynamic.staging.yml
```

### Local (Run directly from this repo)
No copying needed — copy `deploy/.env.local.example` to `deploy/.env.local` and run from the repo root.

---

## 3. Host Setup (Production & Staging)

> Local testing (`docker-compose.local.yml`) creates its own Docker networks automatically - skip straight to Step 4.

### A. Create the Two Isolated Docker Networks (Prod & Staging)
Leaves `172.21.0.0/16` and `172.22.0.0/16` free for remote site LANs:
```bash
docker network create --driver bridge --internal --subnet=172.30.248.0/24 --ipv6=false wiredeck-control
docker network create --driver bridge --subnet=172.30.252.0/22 --ipv6=false wiredeck-runners
```
*(If you use a custom subnet for `wiredeck-runners`, also set `ORCHESTRATOR_RUNNERS_IP` in `.env` to a free high IP in that subnet; by default `runner-orchestrator` pins `172.30.255.250` so stack upgrades never change `WG_ORCHESTRATOR_IP` and never restart managed WireGuard servers.)*

### B. Load the `wireguard` Kernel Module (Prod & Staging)
Site runners and managed `site-vpn` servers only receive `NET_ADMIN` (not `SYS_MODULE`), so the host kernel must already have the `wireguard` module loaded:
```bash
sudo modprobe wireguard
echo wireguard | sudo tee /etc/modules-load.d/wireguard.conf
```
*(If your server is a Proxmox LXC container, run those two commands on the **Proxmox host**.)*

### C. Universal Orchestrator Nodes & Managed WireGuard VPN
- Open your configured managed VPN UDP port pool on the host firewall (default `51820:52820/udp`) and point `NODE_PUBLIC_HOST` (e.g. `vpn1.wiredeck.example.com`) to the host's public IP.
- **Adding Additional Orchestrator Nodes:**
  1. On the Main Server, bind `core-iam`'s `:8081` internal port on an interface reachable by your orchestrator hosts (never publicly exposed).
  2. On each orchestrator host, deploy `deploy/docker-compose.node.yml` with `deploy/.env.node.example` — configure `NODE_NAME`, `NODE_LABEL` (e.g. `local` / `remote`), `NODE_BIND_IP`, `NODE_ACCESS_HOST`, `NODE_PUBLIC_HOST`, `MAIN_SERVER_URL`, `VPN_PORT_MIN`/`VPN_PORT_MAX`, and per-node capabilities (`ENABLE_VPN_SERVERS`, `ENABLE_TUNNELS`).
  3. Each orchestrator acts identically as an agent: it self-registers with the Main Server, persists encrypted managed VPN configs in its own local Postgres 18 DB (surviving host reboots even when the Main Server is offline), and runs only the workloads assigned to it at site creation.

> **No host `tmpfs` mount needed:** `runner-orchestrator` delivers each site's WireGuard config over WireRelay's authenticated gRPC `Configure` RPC, and the WireGate VPN server agent configures kernel `wg0` purely via stdin pipes (`read_only: true`, zero key files on disk).

---

## 4. Generate Keys & Configure `.env`

Generate the RSA signing key and four distinct 32-byte secrets:
```bash
# Paste into JWT_PRIVATE_KEY_B64
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 | base64 -w0; echo

# Paste into the matching keys
for k in WG_CONF_ENCRYPTION_KEY VNC_PASSWORD_ENCRYPTION_KEY RUNNER_TOKEN_ENCRYPTION_KEY INTERNAL_API_TOKEN; do
  echo "${k}=$(openssl rand -base64 32)"
done

# URL-safe DB & Valkey passwords (hex avoids @, :, /, #, ?, % breaking URL parsing)
for k in OLTP_ADMIN_PASSWORD IAM_DB_PASSWORD ORCHESTRATOR_DB_PASSWORD WEBVNC_DB_PASSWORD WEBVIEW_DB_PASSWORD TSDB_ADMIN_PASSWORD TSDB_HISTORY_PASSWORD VALKEY_PASSWORD; do
  echo "${k}=$(openssl rand -hex 24)"
done
```
Set `chmod 600 .env`, pin `WIREDECK_VERSION` to a GitHub Release tag (e.g. `v26.11-241200`), and fill in `ROOT_DOMAIN`, DB passwords, and `SMTP_ACCOUNTS` (prod/staging).

If GHCR packages are private, log in once on the host:
```bash
echo "<GITHUB_PAT_WITH_READ_PACKAGES>" | docker login ghcr.io -u <GITHUB_USERNAME> --password-stdin
```

### WireRelay & WireGate Site Container Images (`WIRERELAY_IMAGE_URL`, `WIREGATE_IMAGE_URL`)
`runner-orchestrator` automatically checks the local Docker daemon for `WIRERELAY_IMAGE_URL` and `WIREGATE_IMAGE_URL` on startup and before starting or upgrading any site runner or managed VPN server container. If an image is not present locally, it pulls it automatically - no manual `docker pull` is needed for public GHCR releases (even though `docker compose pull` does not pull dynamically spawned site containers).

- **Local-only tags** (e.g. `WIRERELAY_IMAGE_URL=wirerelay:local`, `WIREGATE_IMAGE_URL=wiregate:local`) are detected in the local Docker cache and used directly without attempting a registry pull.

---

## 5. Upstream Reverse Proxy Config (Staging Only)

Point your outer TLS-terminating proxy (`https://${ROOT_DOMAIN}` on `:443`) to `http://127.0.0.1:8080` (or your `STAGING_HTTP_BIND`). **WebSocket upgrade headers are required** for live WebView telemetry (`/api/v1/webview/stream`) and Browser VNC (`/api/v1/vnc/stream`).

### Nginx example
```nginx
server {
    listen 443 ssl http2;
    server_name staging.wiredeck.example.com;

    # ssl_certificate / ssl_certificate_key managed by your outer proxy

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
    }
}
```

### Nginx Proxy Manager / NPMplus (Separate Host)
1. On the staging host `.env`, change `STAGING_HTTP_BIND` from `127.0.0.1:8080` to `0.0.0.0:8080` (or `<STAGING_LAN_IP>:8080`), include your NPMplus IP in `TRUSTED_PROXY_IPS` if it is outside RFC1918 private ranges, and restrict port `8080/tcp` on the staging firewall to the NPMplus IP only.
2. Create a **Proxy Host** in NPMplus:
   - **Domain Names:** exact `ROOT_DOMAIN` from `.env` (used by `core-iam` for invite/reset links)
   - **Scheme:** `http` | **Forward Hostname/IP:** `<STAGING_HOST_IP>` | **Forward Port:** `8080`
   - **Websockets Support:** **Enabled** (required for WebView & VNC streams)
   - **SSL:** Enable certificate + **Force SSL** + **HTTP/2**
   - **Advanced tab** (prevents Nginx's 60s timeout from dropping idle VNC/WebView WebSockets):
     ```nginx
     proxy_read_timeout 3600s;
     proxy_send_timeout 3600s;
     ```

### Caddy example
```caddy
staging.wiredeck.example.com {
    reverse_proxy 127.0.0.1:8080
}
```
*(Caddy forwards `Host`, `X-Forwarded-*`, and WebSocket upgrades automatically.)*

---

## 6. Start & Upgrade Commands

**Production:**
```bash
docker compose -f docker-compose.prod.yml --env-file .env pull
docker compose -f docker-compose.prod.yml --env-file .env up -d
```

**Staging:**
```bash
docker compose -f docker-compose.staging.yml --env-file .env pull
docker compose -f docker-compose.staging.yml --env-file .env up -d
```
Staging includes **Watchtower** (`nickfedor/watchtower:1.24.1`, opt-in scoped to `wiredeck-staging` with `INCLUDE_STOPPED` + `REVIVE_STOPPED`). With `WIREDECK_VERSION=latest`, Watchtower polls GHCR every `WATCHTOWER_POLL_INTERVAL` seconds (default `300s`) and automatically pulls, runs/restarts in dependency order, and cleans up old images for all 7 WireDeck containers (`oltp-migrator`, `tsdb-migrator`, `frontend`, `core-iam`, `runner-orchestrator`, `webview-engine`, and `webvnc-proxy`) whenever GitHub Actions publishes new images — without touching Postgres, TimescaleDB, Traefik, or site runners. Set `DOCKER_CONFIG_DIR` in `.env` to the host `.docker` folder where you ran `docker login ghcr.io` if your GHCR packages are private.

**Local (builds from local source):**
```bash
docker compose -f deploy/docker-compose.local.yml --env-file deploy/.env.local up -d --build
# App: http://localhost:8080  |  Mailpit: http://localhost:18025
```
To test locally modified `WireRelay` or `WireGate` builds on the local stack, build them as local tags and point `deploy/.env.local` at them:
```bash
docker build -t wirerelay:local ../WireRelay
docker build -t wiregate:local ../WireGate
# Set WIRERELAY_IMAGE_URL=wirerelay:local and WIREGATE_IMAGE_URL=wiregate:local in deploy/.env.local, then recreate runner-orchestrator:
docker compose -f deploy/docker-compose.local.yml --env-file deploy/.env.local up -d runner-orchestrator
```

---

## 7. Database Backups (Prod, Staging & Orchestrator Nodes)

Automated local dumps are configured via `prodrigestivill/postgres-backup-local:18-alpine` (`pg_dump -Fc` custom format, `.dump` suffix) and stored in Docker named volumes (`postgres_oltp_backups`, `postgres_tsdb_backups`, and `postgres_node_backups` on remote orchestrator nodes) using hard-linked `last/`, `daily/`, `weekly/`, and `monthly/` rotation. Tune schedule and retention with `BACKUP_TZ`, `BACKUP_SCHEDULE` (default `@daily`), `BACKUP_ON_START`, `BACKUP_KEEP_MINS`, `BACKUP_KEEP_DAYS`, `BACKUP_KEEP_WEEKS`, and `BACKUP_KEEP_MONTHS` in `.env`.

```bash
# Trigger an immediate backup (replace wiredeck-* with wiredeck-staging-* for staging, or wiredeck-node-postgres-backup on a node)
docker exec wiredeck-postgres-oltp-backup /backup.sh
docker exec wiredeck-postgres-tsdb-backup /backup.sh

# List stored backups
docker exec wiredeck-postgres-oltp-backup ls -lh /backups/daily /backups/last
docker exec wiredeck-postgres-tsdb-backup ls -lh /backups/daily /backups/last

# Copy the latest dump out of the backup volume to the host (-L follows the -latest symlink)
docker cp -L wiredeck-postgres-oltp-backup:/backups/daily/wiredeck_oltp-latest.dump ./wiredeck_oltp.dump
docker cp -L wiredeck-postgres-tsdb-backup:/backups/daily/wiredeck_history-latest.dump ./wiredeck_history.dump
```
