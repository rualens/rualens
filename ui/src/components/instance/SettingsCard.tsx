import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import type { InstanceSettings, InstanceSettingsUpdate } from '../../lib/types'
import { Button, Card, CardHeader, ErrorBox, Spinner } from '../ui'
import { Locked } from './Locked'

type Form = Record<string, string>

type Props = {
  /** The group of instance settings, such as organizations. */
  group: string
  title: string
  description: string
  /** The toast after a save or a reset. */
  saved: string
  /** Turns the form into the values to save; fields are strings in the form. */
  toValues: (v: Form) => NonNullable<InstanceSettingsUpdate['values']>
  /** Renders the fields; hint gives the variable of a field when the group is locked. */
  children: (v: Form, set: (name: string, value: string) => void, hint: (name: string) => ReactNode) => ReactNode
}

/**
 * SettingsCard edits a group of instance settings without secrets: it loads the group, shows it read-only
 * when environment variables lock it, and saves or resets it.
 */
export function SettingsCard(props: Props) {
  const settings = useQuery({
    queryKey: ['instance-settings', props.group],
    queryFn: () => api.get<InstanceSettings>(`/instance/settings/${props.group}`),
  })
  return (
    <Card>
      <CardHeader title={props.title} description={props.description} />
      {settings.isPending ? (
        <Spinner />
      ) : settings.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={settings.error} />
        </div>
      ) : (
        <SettingsForm key={settings.data.updated_at ?? String(settings.data.locked)} s={settings.data} {...props} />
      )}
    </Card>
  )
}

function SettingsForm({ s, group, saved, toValues, children }: Props & { s: InstanceSettings }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const start: Form = Object.fromEntries(Object.entries(s.values).map(([k, v]) => [k, v == null ? '' : String(v)]))
  const [v, setV] = useState(start)
  const dirty = Object.keys(start).some((k) => v[k] !== start[k])
  const path = `/instance/settings/${group}`
  const refresh = (data?: InstanceSettings) => {
    if (data) qc.setQueryData(['instance-settings', group], data)
    else void qc.invalidateQueries({ queryKey: ['instance-settings', group] })
    void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
    // Some settings come with the public configuration or the caller's profile.
    void qc.invalidateQueries({ queryKey: ['config'] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const save = useMutation({
    mutationFn: () => api.put<InstanceSettings>(path, { values: toValues(v) } satisfies InstanceSettingsUpdate),
    onSuccess: (data) => {
      refresh(data)
      toast.success(saved)
    },
  })
  const reset = useMutation({
    mutationFn: () => api.delete(path),
    onSuccess: () => {
      refresh()
      toast.success(saved)
    },
  })
  const confirm = useConfirm()
  const hint = (name: string) => (s.locked ? <code>{s.env[name]}</code> : undefined)
  return (
    <form
      className="space-y-5 px-5 pb-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      {s.locked && <Locked names={s.lock} />}
      <fieldset disabled={s.locked} className="space-y-4">
        {children(v, (name, value) => setV({ ...v, [name]: value }), hint)}
      </fieldset>
      {save.error && <ErrorBox error={save.error} />}
      {!s.locked && (
        <div className="-mx-5 flex flex-wrap items-center gap-2 border-t border-line px-5 pt-4">
          <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
            {t('sourcesPage.save')}
          </Button>
          {dirty && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setV(start)
                save.reset()
              }}
            >
              {t('common.cancel')}
            </Button>
          )}
          {s.stored && (
            <Button
              type="button"
              variant="ghost"
              loading={reset.isPending}
              onClick={() =>
              confirm({
                title: t('confirm.title.resetSettings'),
                message: t('instance.resetConfirm'),
                confirmLabel: t('confirm.reset'),
                action: () => reset.mutateAsync(),
              })
            }
            >
              {t('instance.reset')}
            </Button>
          )}
          {s.updated_at && <span className="ml-auto text-xs text-ink-3">{t('instance.updatedOn', { date: fmtDate(s.updated_at) })}</span>}
        </div>
      )}
    </form>
  )
}
