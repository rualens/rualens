import { useTranslation } from 'react-i18next'

import { languages, msg, type MessageKey } from '../../lib/i18n'
import { Field, Input, Select } from '../ui'
import { SettingsCard } from './SettingsCard'
import { ZitadelConsole } from './ZitadelConsole'

const retentionFields: { name: string; label: MessageKey; help: MessageKey }[] = [
  { name: 'aggregate_days', label: msg('retention.kind.aggregate'), help: msg('retention.help.aggregate') },
  { name: 'forensic_days', label: msg('retention.kind.forensic'), help: msg('retention.help.forensic') },
  { name: 'raw_days', label: msg('retention.kind.raw'), help: msg('retention.help.raw') },
  { name: 'stats_days', label: msg('retention.kind.stats'), help: msg('retention.help.stats') },
  { name: 'audit_days', label: msg('settings.tabs.audit'), help: msg('instance.general.auditHelp') },
]

const registrationHelp: Record<string, MessageKey> = {
  open: msg('instance.general.registrationOpenHelp'),
  invited: msg('instance.general.registrationInvitedHelp'),
  closed: msg('instance.general.registrationClosedHelp'),
}

const int = (s: string) => (s.trim() === '' ? 0 : Number(s))

/** General holds the instance settings about organizations: who creates them, their defaults and limits. */
export function General() {
  const { t } = useTranslation()
  return (
    <>
      <SettingsCard
        group="organizations"
        title={t('instance.general.creation')}
        description={t('instance.general.creationHelp')}
        saved={t('instance.general.saved')}
        toValues={(v) => ({ creation: v.creation })}
      >
        {(v, set, hint) => (
          <div className="max-w-md">
            <Field label={t('instance.general.creationWho')} hint={hint('creation')}>
              <Select value={v.creation} onChange={(e) => set('creation', e.target.value)} className="w-full">
                <option value="everyone">{t('instance.general.everyone')}</option>
                <option value="admins">{t('instance.general.admins')}</option>
                <option value="nobody">{t('instance.general.nobody')}</option>
              </Select>
            </Field>
          </div>
        )}
      </SettingsCard>
      <SettingsCard
        group="registration"
        title={t('instance.general.registration')}
        description={t('instance.general.registrationHelp')}
        saved={t('instance.general.saved')}
        toValues={(v) => ({ mode: v.mode })}
      >
        {(v, set, hint) => (
          <div className="max-w-md">
            <Field label={t('instance.general.registrationWho')} hint={hint('mode') ?? t(registrationHelp[v.mode as string] ?? 'instance.general.registrationOpenHelp')}>
              <Select value={v.mode} onChange={(e) => set('mode', e.target.value)} className="w-full">
                <option value="open">{t('instance.general.registrationOpen')}</option>
                <option value="invited">{t('instance.general.registrationInvited')}</option>
                <option value="closed">{t('instance.general.registrationClosed')}</option>
              </Select>
            </Field>
          </div>
        )}
      </SettingsCard>
      <ZitadelConsole />
      <SettingsCard
        group="language"
        title={t('instance.general.language')}
        description={t('instance.general.languageHelp')}
        saved={t('instance.general.saved')}
        toValues={(v) => ({ default: v.default })}
      >
        {(v, set, hint) => (
          <div className="max-w-md">
            <Field label={t('instance.general.defaultLanguage')} hint={hint('default')}>
              <Select value={v.default} onChange={(e) => set('default', e.target.value)} className="w-full">
                {languages.map((l) => (
                  <option key={l.code} value={l.code}>
                    {l.name}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
        )}
      </SettingsCard>
      <SettingsCard
        group="retention"
        title={t('instance.general.retention')}
        description={t('instance.general.retentionHelp')}
        saved={t('instance.general.saved')}
        toValues={(v) => Object.fromEntries(retentionFields.map((f) => [f.name, int(v[f.name])]))}
      >
        {(v, set, hint) => (
          <div className="grid max-w-3xl gap-4 sm:grid-cols-2">
            {retentionFields.map((f) => (
              <Field key={f.name} label={t(f.label)} hint={hint(f.name) ?? t(f.help)}>
                <Input type="number" min={0} max={36500} value={v[f.name]} onChange={(e) => set(f.name, e.target.value)} />
              </Field>
            ))}
          </div>
        )}
      </SettingsCard>
      <SettingsCard
        group="uploads"
        title={t('instance.general.uploads')}
        description={t('instance.general.uploadsHelp')}
        saved={t('instance.general.saved')}
        toValues={(v) => ({ max_mb: int(v.max_mb) })}
      >
        {(v, set, hint) => (
          <div className="max-w-xs">
            <Field label={t('instance.general.maxMB')} hint={hint('max_mb')}>
              <Input type="number" min={1} max={1024} required value={v.max_mb} onChange={(e) => set('max_mb', e.target.value)} />
            </Field>
          </div>
        )}
      </SettingsCard>
    </>
  )
}
