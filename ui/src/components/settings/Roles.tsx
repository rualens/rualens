import { Check, Crown, Eye, UserCog } from 'lucide-react'

import type { Role } from '../../lib/types'
import { MenuItem, MenuLabel } from '../ui'

const roleIcons = { viewer: Eye, admin: UserCog, owner: Crown }
const roleNames: Record<Role, string> = { viewer: 'Viewer', admin: 'Admin', owner: 'Owner' }

/** RoleChip shows a role with its icon: Viewer eye, Admin user-cog, Owner crown. */
export function RoleChip({ role }: { role: Role }) {
  const Icon = roleIcons[role]
  return (
    <span className="inline-flex h-5.5 items-center gap-1 rounded-full bg-surface-2 px-2 text-xs font-medium whitespace-nowrap text-ink-2">
      <Icon className="size-3.5" aria-hidden />
      {roleNames[role]}
    </span>
  )
}

/** RoleItems are the role choices of a menu, with the current one checked. */
export function RoleItems({ current, roles, onPick }: { current: Role; roles: Role[]; onPick: (r: Role) => void }) {
  return (
    <>
      <MenuLabel>Role</MenuLabel>
      {roles.map((r) => {
        const Icon = roleIcons[r]
        return (
          <MenuItem key={r} icon={<Icon />} selected={r === current} onClick={() => onPick(r)}>
            <span className="flex items-center justify-between gap-2">
              {roleNames[r]}
              {r === current && <Check className="size-3.5" aria-hidden />}
            </span>
          </MenuItem>
        )
      })}
    </>
  )
}

/** RoleChoice picks a role in a form, with what each one can do. */
export function RoleChoice({ value, roles, onChange }: { value: Role; roles: Role[]; onChange: (r: Role) => void }) {
  const help: Record<Role, string> = {
    viewer: 'Read reports and statistics',
    admin: 'Manage domains, sources and alerts',
    owner: 'Everything, including members',
  }
  return (
    <div className="grid gap-2 sm:grid-cols-[repeat(auto-fit,minmax(0,1fr))]" role="radiogroup" aria-label="Role">
      {roles.map((r) => {
        const Icon = roleIcons[r]
        return (
          <button
            key={r}
            type="button"
            role="radio"
            aria-checked={r === value}
            onClick={() => onChange(r)}
            className={
              r === value
                ? 'flex items-start gap-2 rounded-lg border border-accent p-3 text-left ring-1 ring-accent'
                : 'flex items-start gap-2 rounded-lg border border-line p-3 text-left hover:border-line-strong'
            }
          >
            <Icon className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>
              <b className="block text-sm font-medium">{roleNames[r]}</b>
              <small className="block text-xs text-ink-3">{help[r]}</small>
            </span>
          </button>
        )
      })}
    </div>
  )
}
