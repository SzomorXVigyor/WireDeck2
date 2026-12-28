/** Services a site can have. Add a future service here: every service list and switch reads this. */
export const SITE_SERVICES = [
  {
    key: 'vncEnabled',
    parentKey: 'parentVncEnabled',
    name: 'WebVNC',
    textClass: 'text-emerald-300',
    siteDescKey: 'platformAdmin.sites.services.vncDesc',
    subSiteDescKey: 'siteAdmin.settings.subSite.services.vncDesc',
  },
  {
    key: 'webviewEnabled',
    parentKey: 'parentWebviewEnabled',
    name: 'WebView',
    textClass: 'text-sky-300',
    siteDescKey: 'platformAdmin.sites.services.webviewDesc',
    subSiteDescKey: 'siteAdmin.settings.subSite.services.webviewDesc',
  },
] as const

export type SiteService = (typeof SITE_SERVICES)[number]
export type ServiceKey = SiteService['key']
