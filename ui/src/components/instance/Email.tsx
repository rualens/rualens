import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { useMe } from '../../lib/hooks'
import type { ChannelTestResult, InstanceSettings, InstanceSettingsUpdate } from '../../lib/types'
import { Button, Card, CardHeader, ErrorBox, Field, Input, Select, Spinner } from '../ui'
import { Locked } from './Locked'

const path = '/instance/settings/smtp'
const key = ['instance-settings', 'smtp']

/** Email holds the SMTP server RuaLens sends invitations, alerts and digests through. */
export function Email() {
  const { t } = useTranslation()
  const settings = useQuery({ queryKey: key, queryFn: () => api.get<InstanceSettings>(path) })
  return (
    <Card>
      <CardHeader title={t('instance.smtp.title')} description={t('instance.smtp.description')} />
      {settings.isPending ? (
        <Spinner />
      ) : settings.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={settings.error} />
        </div>
      ) : (
        <Form key={settings.data.updated_at ?? String(settings.data.locked)} s={settings.data} />
      )}
    </Card>
  )
}

type Values = { host: string; port: string; tls: string; username: string; from: string }

function initial(s: InstanceSettings): Values {
  const str = (k: string) => (s.values[k] == null ? '' : String(s.values[k]))
  return {
    host: str('host'),
    port: s.values.port ? String(s.values.port) : '',
    tls: str('tls') || 'starttls',
    username: str('username'),
    from: str('from'),
  }
}

function Form({ s }: { s: InstanceSettings }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const me = useMe()
  const [v, setV] = useState(() => initial(s))
  // undefined keeps the stored password; '' clears it.
  const [password, setPassword] = useState<string | undefined>(undefined)
  const start = initial(s)
  const dirty = password !== undefined || (Object.keys(v) as (keyof Values)[]).some((k) => v[k] !== start[k])
  const configured = !!start.host
  const set = (k: keyof Values) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value })
  const refresh = (data?: InstanceSettings) => {
    if (data) qc.setQueryData(key, data)
    else void qc.invalidateQueries({ queryKey: key })
    void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
    // Whether email is on comes with the public configuration.
    void qc.invalidateQueries({ queryKey: ['config'] })
  }

  const save = useMutation({
    mutationFn: () => {
      const u: InstanceSettingsUpdate = {
        values: { host: v.host.trim(), port: v.port ? Number(v.port) : 0, tls: v.tls, username: v.username.trim(), from: v.from.trim() },
      }
      if (password !== undefined) u.secrets = { password }
      return api.put<InstanceSettings>(path, u)
    },
    onSuccess: (data) => {
      refresh(data)
      toast.success(t('instance.smtp.saved'))
    },
  })
  const reset = useMutation({
    mutationFn: () => api.delete(path),
    onSuccess: () => {
      refresh()
      toast.success(t('instance.smtp.resetDone'))
    },
  })
  const confirm = useConfirm()
  const test = useMutation({
    mutationFn: () => api.post<ChannelTestResult>(`${path}/test`),
    onSuccess: (r) =>
      r.ok
        ? toast.success(t('instance.smtp.testSent', { email: me.data?.user.email ?? '' }))
        : toast.error(t('instance.smtp.testFailed', { error: r.error ?? '' })),
    onError: (e) => toast.error(e.message),
  })

  const locked = s.locked
  const hint = (field: string) => (locked ? <code>{s.env[field]}</code> : undefined)
  return (
    <form
      className="space-y-5 px-5 pb-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      {locked && <Locked names={s.lock} />}
      <fieldset disabled={locked} className="grid max-w-2xl gap-4 sm:grid-cols-[1fr_8rem_10rem]">
        <Field label={t('instance.smtp.host')} hint={hint('host')}>
          <Input value={v.host} onChange={set('host')} placeholder={'smtp.example.com'} autoComplete="off" />
        </Field>
        <Field label={t('instance.smtp.port')} hint={hint('port')}>
          <Input type="number" min={1} max={65535} value={v.port} onChange={set('port')} placeholder={t('instance.smtp.portAuto')} />
        </Field>
        <Field label={t('instance.smtp.tls')} hint={hint('tls')}>
          <Select value={v.tls} onChange={set('tls')} className="w-full">
            <option value="starttls">{'STARTTLS'}</option>
            <option value="tls">{'TLS'}</option>
            <option value="none">{t('instance.smtp.tlsNone')}</option>
          </Select>
        </Field>
      </fieldset>
      <fieldset disabled={locked} className="grid max-w-2xl gap-4 sm:grid-cols-2">
        <Field label={t('instance.smtp.username')} hint={hint('username')}>
          <Input value={v.username} onChange={set('username')} autoComplete="off" />
        </Field>
        <Field
          label={t('instance.smtp.password')}
          hint={locked ? hint('password') : s.secrets.password && password === undefined ? t('instance.smtp.passwordSet') : undefined}
        >
          <Input
            type="password"
            value={password ?? ''}
            onChange={(e) => setPassword(e.target.value)}
            placeholder={s.secrets.password && password === undefined ? '••••••••' : ''}
            autoComplete="new-password"
          />
        </Field>
        <div className="sm:col-span-2">
          <Field label={t('instance.smtp.from')} hint={hint('from') ?? t('instance.smtp.fromHelp')}>
            <Input value={v.from} onChange={set('from')} placeholder={'RuaLens <dmarc@example.com>'} required={!!v.host.trim()} />
          </Field>
        </div>
      </fieldset>
      {save.error && <ErrorBox error={save.error} />}
      <div className="-mx-5 flex flex-wrap items-center gap-2 border-t border-line px-5 pt-4">
        {!locked && (
          <>
            <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
              {t('sourcesPage.save')}
            </Button>
            {dirty && (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setV(start)
                  setPassword(undefined)
                  save.reset()
                }}
              >
                {t('common.cancel')}
              </Button>
            )}
            {s.secrets.password && password === undefined && (
              <Button type="button" variant="ghost" onClick={() => setPassword('')}>
                {t('instance.smtp.clearPassword')}
              </Button>
            )}
          </>
        )}
        <Button type="button" loading={test.isPending} disabled={!configured || dirty} onClick={() => test.mutate()}>
          <Send className="size-3.5" aria-hidden /> {t('instance.smtp.test')}
        </Button>
        {!locked && s.stored && (
          <Button
            type="button"
            variant="ghost"
            loading={reset.isPending}
            onClick={() =>
              confirm({
                title: t('confirm.title.resetEmail'),
                message: t('instance.smtp.resetConfirm'),
                confirmLabel: t('confirm.reset'),
                action: () => reset.mutateAsync(),
              })
            }
          >
            {t('instance.reset')}
          </Button>
        )}
        {s.updated_at && !locked && (
          <span className="ml-auto text-xs text-ink-3">{t('instance.updatedOn', { date: fmtDate(s.updated_at) })}</span>
        )}
      </div>
    </form>
  )
}
