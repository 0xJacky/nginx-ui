import type { UserRole } from '@/api/user'

export const userRoles: Record<UserRole, () => string> = {
  admin: () => $gettext('Administrator'),
  read_only: () => $gettext('Read-only'),
}
