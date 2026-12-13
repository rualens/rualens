import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Network, Plus, RefreshCw, Trash2, TriangleAlert } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { Badge, Button, DocsLink, Dropdown, ErrorBox, Field, Input, MenuItem, Modal, PageHeader, Select, Spinner } from '../components/ui'
import { useConfirm } from '../lib/confirm'
import { api } from '../lib/api'
import { dnsFieldHelp, dnsFieldLabel } from '../lib/dnsFields'
import { dnsGroupLabel, dnsProviderName, parseZones } from '../lib/dns'
import { fmtRelative } from '../lib/format'
import { useDNSProviders, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import type { DNSConnection, DNSProvider, DNSProviderField, DNSProviderGroup } from '../lib/types'

export default function DNSProvidersPage() {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  // ?add opens the form for a new connection, ?add=<provider> with that provider chosen; ?edit=<id> an existing one.
  const addParam = useDialogParam('add')
  const editParam = useDialogParam('edit')
  const providers = useDNSProviders()
  const conns = useQuery({
    queryKey: ['dns-connections', orgId],
    queryFn: () => api.get<DNSConnection[]>(`${base}/dns-connections`),
  })
  const editing = conns.data?.find((c) => c.id === editParam.value)

  return (
    <>
      <PageHeader
        title={t('nav.dnsProviders')}
        description={
          <>
            {t('dnsPage.description')} <DocsLink path="/guide/dns-providers/">{t('dnsPage.docs')}</DocsLink>
          </>
        }
        actions={
          canAdmin && (
            <Button variant="primary" onClick={() => addParam.open()}>
              <Plus aria-hidden /> {t('dnsPage.add')}
            </Button>
          )
        }
      />
      {(conns.error || providers.error) && <ErrorBox error={conns.error ?? providers.error} />}
      {conns.isPending || providers.isPending ? (
        <Spinner />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {conns.data?.map((c) => (
            <ConnectionCard key={c.id} conn={c} providers={providers.data ?? []} onEdit={() => editParam.open(c.id)} />
          ))}
          {conns.data?.length === 0 && (
            <div className="flex flex-col items-start justify-center gap-3 rounded-xl border-[1.5px] border-dashed border-line-strong p-5 md:col-span-2">
              <span className="grid size-9.5 place-items-center rounded-[11px] border border-line bg-surface-2">
                <Network className="size-4.5" aria-hidden />
              </span>
              <b className="font-medium">{t('dnsPage.empty')}</b>
              <p className="text-sm text-ink-2">{t('dnsPage.emptyHelp')}</p>
              {canAdmin && (
                <Button size="sm" variant="primary" onClick={() => addParam.open()}>
                  <Plus className="size-3.5" aria-hidden /> {t('dnsPage.add')}
                </Button>
              )}
            </div>
          )}
        </div>
      )}
      {canAdmin && addParam.isOpen && providers.data && (
        <ConnectionForm key="new" providers={providers.data} initialKind={addParam.value ?? ''} onClose={addParam.close} />
      )}
      {canAdmin && editing && providers.data && (
        <ConnectionForm key={editing.id} providers={providers.data} conn={editing} onClose={editParam.close} />
      )}
    </>
  )
}

function CardItem({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-ink-3">{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  )
}

function ConnectionCard({ conn: c, providers, onEdit }: { conn: DNSConnection; providers: DNSProvider[]; onEdit: () => void }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const check = useMutation({
    mutationFn: () => api.post<DNSConnection>(`${base}/dns-connections/${c.id}/check`),
    onSuccess: (r) => {
      if (r.last_error) toast.error(t('dnsPage.checkFailed', { error: r.last_error }))
      else toast.success(t('dnsPage.checked', { count: r.zones.length }))
      void qc.invalidateQueries({ queryKey: ['dns-connections', orgId] })
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
    },
    onError: (e) => toast.error(e.message),
  })
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/dns-connections/${c.id}`),
    onSuccess: () => {
      toast.success(t('dnsPage.deleted', { name: c.name }))
      void qc.invalidateQueries({ queryKey: ['dns-connections', orgId] })
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
    },
  })
  const confirm = useConfirm()
  const shown = c.domains.slice(0, 6)
  return (
    <div className="flex min-w-0 flex-col gap-3.5 rounded-xl bg-surface p-5">
      <div className="flex items-center gap-3">
        <span className="grid size-9.5 shrink-0 place-items-center rounded-[11px] border border-line bg-surface-2">
          <Network className="size-4.5" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <div className="truncate font-medium">{c.name}</div>
          <div className="truncate text-xs text-ink-3">{dnsProviderName(providers, c.kind)}</div>
        </div>
        {c.last_error ? <Badge tone="critical">{t('dnsPage.failing')}</Badge> : <Badge tone="good">{t('dnsPage.connected')}</Badge>}
      </div>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-[13px]">
        <CardItem label={t('dnsPage.zones')}>
          <span title={c.zones.join('\n')}>
            {t('dnsPage.zoneCount', { count: c.zones.length })}
            {c.manual_zones && <span className="text-ink-3"> · {t('dnsPage.manualZones')}</span>}
          </span>
        </CardItem>
        <CardItem label={t('nav.domains')}>
          {c.domains.length === 0 ? (
            <span className="text-ink-3">{t('dnsPage.noDomains')}</span>
          ) : (
            <span className="flex flex-wrap gap-x-2 gap-y-0.5">
              {shown.map((d) => (
                <Link key={d.id} to={`/o/${orgId}/domains/${d.id}`} className="truncate underline decoration-line-strong underline-offset-2 hover:decoration-current">
                  {d.name}
                </Link>
              ))}
              {c.domains.length > shown.length && (
                <span className="text-ink-3">{t('dnsPage.moreDomains', { count: c.domains.length - shown.length })}</span>
              )}
            </span>
          )}
        </CardItem>
        <CardItem label={t('dnsPage.lastCheck')}>{c.checked_at ? fmtRelative(c.checked_at) : '–'}</CardItem>
        {c.last_error && (
          <CardItem label={t('alertsPage.ev.lastError')}>
            <span className="break-words text-critical-ink">{c.last_error}</span>
          </CardItem>
        )}
      </dl>
      {canAdmin && (
        <div className="mt-auto flex items-center gap-2">
          <Button size="sm" onClick={onEdit}>
            {t('dnsPage.edit')}
          </Button>
          <Button size="sm" variant="ghost" loading={check.isPending} onClick={() => check.mutate()}>
            <RefreshCw className="size-3.5" aria-hidden /> {t('dnsPage.check')}
          </Button>
          <Dropdown
            label={t('dnsPage.moreActions', { name: c.name })}
            align="end"
            triggerClassName="ml-auto size-8 justify-center hover:bg-surface-2"
            trigger={<Ellipsis className="size-4" aria-hidden />}
          >
            {(close) => (
              <MenuItem
                icon={<Trash2 />}
                tone="danger"
                onClick={() => {
                  close()
                  confirm({
                    title: t('confirm.title.removeDnsProvider'),
                    message: t('dnsPage.deleteConfirm', { name: c.name }),
                    confirmLabel: t('confirm.remove'),
                    action: () => remove.mutateAsync(),
                  })
                }}
              >
                {t('dnsPage.deleteMenu')}
              </MenuItem>
            )}
          </Dropdown>
        </div>
      )}
    </div>
  )
}

const groups: DNSProviderGroup[] = ['cloud', 'managed', 'hosting', 'registrar', 'self_hosted']

function ConnectionForm({
  providers,
  conn,
  initialKind = '',
  onClose,
}: {
  providers: DNSProvider[]
  conn?: DNSConnection
  initialKind?: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [kind, setKind] = useState(conn?.kind ?? (providers.some((p) => p.id === initialKind) ? initialKind : ''))
  const provider = providers.find((p) => p.id === kind)
  const [name, setName] = useState(conn?.name ?? '')
  const [values, setValues] = useState<Record<string, string>>(conn?.config ?? {})
  const [zones, setZones] = useState(conn?.zones.join('\n') ?? '')
  const set = (key: string, v: string) => setValues((x) => ({ ...x, [key]: v }))
  // A required select shows its default, or its first option, before the user picks one: use it as the value.
  const valueOf = (f: DNSProviderField) =>
    values[f.key] ?? (f.type === 'select' && !f.optional ? (f.default ?? f.options?.[0] ?? '') : '')

  const save = useMutation({
    mutationFn: () => {
      const p = provider!
      const config: Record<string, string> = {}
      const secret: Record<string, string> = {}
      for (const f of p.fields) {
        const v = valueOf(f).trim()
        if (f.secret) {
          if (v) secret[f.key] = v
        } else if (v) config[f.key] = v
      }
      const body = {
        name: name.trim() || p.name,
        config,
        secret,
        ...(p.lists_zones ? {} : { zones: parseZones(zones) }),
      }
      return conn
        ? api.patch<DNSConnection>(`${base}/dns-connections/${conn.id}`, body)
        : api.post<DNSConnection>(`${base}/dns-connections`, { ...body, kind })
    },
    onSuccess: (c) => {
      toast.success(conn ? t('dnsPage.saved') : t('dnsPage.added', { count: c.zones.length }))
      void qc.invalidateQueries({ queryKey: ['dns-connections', orgId] })
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
      onClose()
    },
  })
  const confirm = useConfirm()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/dns-connections/${conn!.id}`),
    onSuccess: () => {
      toast.success(t('dnsPage.deleted', { name: conn!.name }))
      void qc.invalidateQueries({ queryKey: ['dns-connections', orgId] })
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
      onClose()
    },
  })

  return (
    <Modal
      open
      onClose={onClose}
      closeOnNavigate={false}
      wide="lg"
      title={conn ? t('dnsPage.editName', { name: conn.name }) : t('dnsPage.add')}
      description={t('dnsPage.formHelp')}
      footer={
        <>
          {conn && (
            <Button
              variant="ghost"
              className="mr-auto text-critical-ink"
              loading={remove.isPending}
              onClick={() =>
                confirm({
                  title: t('confirm.title.removeDnsProvider'),
                  message: t('dnsPage.deleteConfirm', { name: conn.name }),
                  confirmLabel: t('confirm.remove'),
                  action: () => remove.mutateAsync(),
                })
              }
            >
              <Trash2 className="size-4" aria-hidden /> {t('dnsPage.delete')}
            </Button>
          )}
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" form="dns-form" type="submit" loading={save.isPending} disabled={!provider}>
            {conn ? t('dnsPage.save') : t('dnsPage.connect')}
          </Button>
        </>
      }
    >
      <form
        id="dns-form"
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <Field label={t('dnsPage.provider')}>
          <Select className="w-full" value={kind} disabled={!!conn} onChange={(e) => setKind(e.target.value)} required>
            {!kind && <option value="">{t('dnsPage.chooseProvider')}</option>}
            {groups.map((g) => {
              const list = providers.filter((p) => p.group === g)
              return (
                list.length > 0 && (
                  <optgroup key={g} label={dnsGroupLabel(g)}>
                    {list.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </optgroup>
                )
              )
            })}
          </Select>
        </Field>
        {provider && (
          <>
            <Field label={t('domains.name')}>
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={provider.name} maxLength={100} />
            </Field>
            {provider.fields.map((f) => {
              const id = `dns-${f.key}`
              const kept = !!conn && f.secret
              const fieldLabel = dnsFieldLabel(provider.id, f)
              const label = f.optional ? t('dnsPage.optional', { label: fieldLabel }) : fieldLabel
              const hint = kept ? t('dnsPage.secretKept') : dnsFieldHelp(provider.id, f)
              const props = {
                id,
                value: valueOf(f),
                required: !f.optional && !kept,
                placeholder: f.placeholder ?? f.default,
                autoComplete: 'off',
              }
              return (
                <Field key={f.key} label={label} hint={hint}>
                  {f.type === 'select' ? (
                    <Select className="w-full" {...props} onChange={(e) => set(f.key, e.target.value)}>
                      {f.optional && <option value="">{f.default ? t('dnsPage.defaultOption', { value: f.default }) : '–'}</option>}
                      {f.options?.map((o) => (
                        <option key={o} value={o}>
                          {o}
                        </option>
                      ))}
                    </Select>
                  ) : f.type === 'textarea' ? (
                    <textarea
                      {...props}
                      rows={5}
                      spellCheck={false}
                      onChange={(e) => set(f.key, e.target.value)}
                      className="w-full rounded-md border border-line bg-surface px-3 py-2 font-mono text-xs outline-none focus:border-accent focus:ring-1 focus:ring-accent"
                    />
                  ) : (
                    <Input {...props} type={f.type === 'password' ? 'password' : 'text'} onChange={(e) => set(f.key, e.target.value)} />
                  )}
                </Field>
              )
            })}
            {!provider.lists_zones && (
              <Field label={t('dnsPage.zones')} hint={t('dnsPage.zonesHelp')}>
                <textarea
                  value={zones}
                  onChange={(e) => setZones(e.target.value)}
                  rows={4}
                  required
                  spellCheck={false}
                  placeholder="example.com" // i18n-ignore
                  className="w-full rounded-md border border-line bg-surface px-3 py-2 font-mono text-sm outline-none focus:border-accent focus:ring-1 focus:ring-accent"
                />
              </Field>
            )}
            <p className="flex items-start gap-2 rounded-md bg-surface-2 p-3 text-xs text-ink-2">
              <TriangleAlert className="mt-px size-3.5 shrink-0" aria-hidden />
              <span>{t('dnsPage.permissions')}</span>
            </p>
          </>
        )}
        {(save.error || remove.error) && <ErrorBox error={save.error ?? remove.error} />}
      </form>
    </Modal>
  )
}
