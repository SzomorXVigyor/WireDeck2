import type { SiteLimits, VpnPeer, VpnPeerType } from '../types/iam'

/** Sub-sites allowed when the site has no own limit. Mirrors internalclient.DefaultMaxSubSites. */
export const DEFAULT_MAX_SUB_SITES = 1

/** Used and allowed VPN endpoints of a site. Extra interfaces of a router do not count. The ceilings mirror core-iam. */
export function vpnUsage(peers: VpnPeer[], limits?: SiteLimits) {
  const usage = (type: VpnPeerType, limit: number | undefined, ceiling: number) => ({
    used: peers.filter((p) => !p.isSystem && p.peerType === type && !p.parentPeerId).length,
    max: Math.min(ceiling, limit ?? ceiling),
  })
  return {
    siteRouters: usage('SITE', limits?.maxRouters, 500),
    mgmtRouters: usage('MANAGEMENT', limits?.maxRouters, 250),
    vpnUsers: usage('USER', limits?.maxVpnUsers, 200),
  }
}
