export const ADMIN_PERMISSIONS = [
  'client.create',
  'client.edit',
  'client.reset',
  'client.delete',
  'shop.bots',
] as const;

export type AdminPermission = (typeof ADMIN_PERMISSIONS)[number];

// The server puts this account in the page only for a restricted admin, and enforces the
// same limits itself; the panel reads it to hide what would be refused.
export function restrictedAdmin() {
  return window.X_UI_RESTRICTED_ADMIN ?? null;
}

export function isRestrictedAdmin(): boolean {
  return restrictedAdmin() !== null;
}

export function can(permission: AdminPermission): boolean {
  const admin = restrictedAdmin();
  return admin === null || admin.permissions.includes(permission);
}
