import { Check, Crown, Eye, UserCog } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { roleLabels } from '../../lib/roles'
import type { Role } from '../../lib/types'
import { MenuItem, MenuLabel } from '../ui'

const roleIcons = { viewer: Eye, admin: UserCog, owner: Crown }

/** RoleChip shows a role with its icon: Viewer eye, Admin user-cog, Owner crown. */
export function RoleChip({ role }: { role: Role }) {
  const { t } = useTranslation()
  const Icon = roleIcons[role]
  return (
    <span className="inline-flex h-5.5 items-center gap-1 rounded-full bg-surface-2 px-2 text-xs font-medium whitespace-nowrap text-ink-2">
      <Icon className="size-3.5" aria-hidden />
      {t(roleLabels[role])}
    </span>
  )
}

/** RoleItems are the role choices of a menu, with the current one checked. */
export function RoleItems({ current, roles, onPick }: { current: Role; roles: Role[]; onPick: (r: Role) => void }) {
  const { t } = useTranslation()
  return (
    <>
      <MenuLabel>{t('roles.role')}</MenuLabel>
      {roles.map((r) => {
        const Icon = roleIcons[r]
        return (
          <MenuItem key={r} icon={<Icon />} selected={r === current} onClick={() => onPick(r)}>
            <span className="flex items-center justify-between gap-2">
              {t(roleLabels[r])}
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
  const { t } = useTranslation()
  const help = { viewer: t('roles.help.viewer'), admin: t('roles.help.admin'), owner: t('roles.help.owner') }
  return (
    <div className="grid gap-2 sm:grid-cols-[repeat(auto-fit,minmax(0,1fr))]" role="radiogroup" aria-label={t('roles.role')}>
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
              <b className="block text-sm font-medium">{t(roleLabels[r])}</b>
              <small className="block text-xs text-ink-3">{help[r]}</small>
            </span>
          </button>
        )
      })}
    </div>
  )
}
