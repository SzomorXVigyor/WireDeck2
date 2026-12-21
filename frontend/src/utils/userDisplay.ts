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
): string {
  const email = (userEmail || '').trim()
  if (email) return email
  return t('common.deletedUserRef', { ref: deletedUserRef(userId) })
}
