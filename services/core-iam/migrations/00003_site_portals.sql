-- +goose Up
-- Sub-sites (portals) provide isolated, aliased, browser-only 3rd-party views over a physical site.
-- Physical sites, VPN servers, and internal site_memberships remain untouched.
CREATE TABLE IF NOT EXISTS site_portals (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  site_id      UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  name         TEXT NOT NULL,
  slug         TEXT NOT NULL UNIQUE,
  description  TEXT NOT NULL DEFAULT '',
  is_active    BOOLEAN NOT NULL DEFAULT TRUE,
  expires_at   TIMESTAMPTZ,
  capabilities JSONB NOT NULL DEFAULT '{}'::jsonb,
  max_streams  INT NOT NULL DEFAULT 16 CHECK (max_streams BETWEEN 1 AND 64),
  max_bps      BIGINT NOT NULL DEFAULT 0 CHECK (max_bps >= 0),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (site_id, name)
);
CREATE INDEX IF NOT EXISTS site_portals_site_idx ON site_portals (site_id);

-- Attached VPN endpoints bound to a sub-site; WireRelay enforces that the sub-site's scoped token
-- can dial ONLY literal IPs within these CIDRs.
CREATE TABLE IF NOT EXISTS site_portal_endpoints (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  portal_id   UUID NOT NULL REFERENCES site_portals(id) ON DELETE CASCADE,
  site_id     UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  vpn_peer_id UUID REFERENCES site_vpn_peers(id) ON DELETE CASCADE,
  cidr        TEXT NOT NULL,
  label       TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (portal_id, cidr)
);
CREATE INDEX IF NOT EXISTS site_portal_endpoints_portal_idx ON site_portal_endpoints (portal_id);
CREATE INDEX IF NOT EXISTS site_portal_endpoints_peer_idx ON site_portal_endpoints (vpn_peer_id) WHERE vpn_peer_id IS NOT NULL;

-- External 3rd-party user memberships scoped strictly to a sub-site portal.
CREATE TABLE IF NOT EXISTS site_portal_members (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  portal_id  UUID NOT NULL REFERENCES site_portals(id) ON DELETE CASCADE,
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (portal_id, user_id)
);
CREATE INDEX IF NOT EXISTS site_portal_members_user_idx ON site_portal_members (user_id);
CREATE INDEX IF NOT EXISTS site_portal_members_portal_idx ON site_portal_members (portal_id);

-- +goose Down
DROP TABLE IF EXISTS site_portal_members;
DROP TABLE IF EXISTS site_portal_endpoints;
DROP TABLE IF EXISTS site_portals;
