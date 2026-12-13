import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { msg, type MessageKey } from '../../lib/i18n'
import type { InstanceSettings, InstanceSettingsUpdate } from '../../lib/types'
import { CopyButton } from '../CopyButton'
import { Button, Card, CardHeader, DocsLink, ErrorBox, Field, Input, Spinner } from '../ui'
import { Locked } from './Locked'

/** The callback registered with every provider; the app is served at RUALENS_PUBLIC_URL. */
const redirectURI = `${location.origin}/api/v1/oauth/callback`

type App = {
  group: 'google' | 'microsoft'
  title: MessageKey
  description: MessageKey
  /** Plain fields besides the client ID. */
  extra: { name: string; label: MessageKey; hint: MessageKey; placeholder: string }[]
}

const apps: App[] = [
  { group: 'google', title: msg('instance.apps.google'), description: msg('instance.apps.googleHelp'), extra: [] },
  {
    group: 'microsoft',
    title: msg('instance.apps.microsoft'),
    description: msg('instance.apps.microsoftHelp'),
    extra: [
      {
        name: 'tenant',
        label: msg('instance.apps.tenant'),
        hint: msg('instance.apps.tenantHelp'),
        placeholder: 'common', // i18n-ignore
      },
    ],
  },
]

/** MailboxApps holds the OAuth apps the Gmail and Microsoft 365 connectors authorize with. */
export function MailboxApps() {
  const { t } = useTranslation()
  return (
    <>
      <Card>
        <CardHeader title={t('instance.apps.redirect')} description={t('instance.apps.redirectHelp')} />
        <div className="flex flex-wrap items-center gap-2 px-5 pb-5">
          <code className="rounded bg-surface-2 px-2 py-1 text-sm break-all">{redirectURI}</code>
          <CopyButton text={redirectURI} />
          <span className="text-sm">
            <DocsLink path="/install/mailbox-connectors/">{t('instance.apps.docs')}</DocsLink>
          </span>
        </div>
      </Card>
      {apps.map((a) => (
        <AppCard key={a.group} app={a} />
      ))}
    </>
  )
}

function AppCard({ app }: { app: App }) {
  const { t } = useTranslation()
  const settings = useQuery({
    queryKey: ['instance-settings', app.group],
    queryFn: () => api.get<InstanceSettings>(`/instance/settings/${app.group}`),
  })
  return (
    <Card>
      <CardHeader title={t(app.title)} description={t(app.description)} />
      {settings.isPending ? (
        <Spinner />
      ) : settings.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={settings.error} />
        </div>
      ) : (
        <AppForm key={settings.data.updated_at ?? String(settings.data.locked)} app={app} s={settings.data} />
      )}
    </Card>
  )
}

function AppForm({ app, s }: { app: App; s: InstanceSettings }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const start: Record<string, string> = { client_id: String(s.values.client_id ?? '') }
  for (const f of app.extra) start[f.name] = String(s.values[f.name] ?? '')
  const [v, setV] = useState(start)
  // undefined keeps the stored secret; '' clears it.
  const [secret, setSecret] = useState<string | undefined>(undefined)
  const dirty = secret !== undefined || Object.keys(start).some((k) => v[k] !== start[k])
  const path = `/instance/settings/${app.group}`
  const refresh = (data?: InstanceSettings) => {
    if (data) qc.setQueryData(['instance-settings', app.group], data)
    else void qc.invalidateQueries({ queryKey: ['instance-settings', app.group] })
    void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
    // The connector kinds come with the public configuration.
    void qc.invalidateQueries({ queryKey: ['config'] })
  }
  const save = useMutation({
    mutationFn: () => {
      const u: InstanceSettingsUpdate = { values: Object.fromEntries(Object.entries(v).map(([k, x]) => [k, x.trim()])) }
      if (secret !== undefined) u.secrets = { client_secret: secret }
      return api.put<InstanceSettings>(path, u)
    },
    onSuccess: (data) => {
      refresh(data)
      toast.success(t('instance.apps.saved', { name: t(app.title) }))
    },
  })
  const reset = useMutation({
    mutationFn: () => api.delete(path),
    onSuccess: () => {
      refresh()
      toast.success(t('instance.apps.resetDone', { name: t(app.title) }))
    },
  })
  const confirm = useConfirm()

  const locked = s.locked
  const hint = (field: string) => (locked ? <code>{s.env[field]}</code> : undefined)
  const secretSet = s.secrets.client_secret && secret === undefined
  return (
    <form
      className="space-y-5 px-5 pb-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      {locked && <Locked names={s.lock} />}
      <fieldset disabled={locked} className="grid max-w-2xl gap-4 sm:grid-cols-2">
        <Field label={t('instance.apps.clientId')} hint={hint('client_id')}>
          <Input value={v.client_id} onChange={(e) => setV({ ...v, client_id: e.target.value })} autoComplete="off" />
        </Field>
        <Field
          label={t('instance.apps.clientSecret')}
          hint={locked ? hint('client_secret') : secretSet ? t('instance.apps.secretSet') : undefined}
        >
          <Input
            type="password"
            value={secret ?? ''}
            onChange={(e) => setSecret(e.target.value)}
            placeholder={secretSet ? '••••••••' : ''}
            required={!!v.client_id.trim() && !s.secrets.client_secret}
            autoComplete="new-password"
          />
        </Field>
        {app.extra.map((f) => (
          <Field key={f.name} label={t(f.label)} hint={hint(f.name) ?? t(f.hint)}>
            <Input value={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.value })} placeholder={f.placeholder} autoComplete="off" />
          </Field>
        ))}
      </fieldset>
      {save.error && <ErrorBox error={save.error} />}
      {!locked && (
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
                setSecret(undefined)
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
                title: t('confirm.title.resetApp'),
                message: t('instance.apps.resetConfirm', { name: t(app.title) }),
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
