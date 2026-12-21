/**
 * Derives a short, deterministic, non-PII reference tag from a user UUID so entries
 * belonging to a deleted user remain distinguishable from each other without keeping
 * any personal information.
 */
export function deletedUserRef(userId?: string | null): string {
  const clean = (userId || '').replace(/-/g, '').slice(0, 8).toUpperCase()
  return clean || 'UNKNOWN'
}

export function formatUserActor(
  userEmail: string | undefined | null,
  userId: string | undefined | null,
  t: (key: string, params?: Record<string, unknown>) => string,
  usersResolved = true,
): string {
  const email = (userEmail || '').trim()
  if (email) return email
  const ref = deletedUserRef(userId)
  return usersResolved
    ? t('common.deletedUserRef', { ref })
    : t('common.unresolvedUserRef', { ref })
}

export function auditRoleLabel(
  role: string | undefined,
  t: (key: string, params?: Record<string, unknown>) => string,
): string {
  if (role === 'SITE_OPERATOR') return t('siteAdmin.auditLogs.roles.operator')
  if (role === 'SITE_MEMBER') return t('siteAdmin.auditLogs.roles.member')
  return ''
}

export function auditRoleBadgeClass(role: string | undefined): string {
  if (role === 'SITE_OPERATOR') {
    return 'border border-amber-500/30 bg-amber-500/15 text-amber-300'
  }
  return 'border border-sky-500/30 bg-sky-500/15 text-sky-300'
}
