import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { fmtDate, fmtRelative } from '../../lib/format'
import { msg, type MessageKey } from '../../lib/i18n'
import type { InstanceStatus } from '../../lib/types'
import { failingSources, useInstanceStatus, useInstanceUpdate } from '../../lib/instanceHealth'
import { updateLevel } from '../../lib/updates'
import { changelogUrl, sameVersion, uiVersion } from '../../lib/version'
import { SeverityChip } from '../UpdateSeverity'
import { Badge, Card, CardHeader, ErrorBox, Spinner, Table, Td, Th } from '../ui'

const roles: { role: keyof InstanceStatus['roles']; label: MessageKey }[] = [
  { role: 'api', label: msg('instance.status.api') },
  { role: 'worker', label: msg('instance.status.worker') },
  { role: 'scheduler', label: msg('instance.status.scheduler') },
]

const kindNames: Record<InstanceStatus['sources'][number]['kind'], string> = {
  imap: 'IMAP', // i18n-ignore
  gmail: 'Gmail', // i18n-ignore
  msgraph: 'Microsoft 365', // i18n-ignore
}

/** Status shows the health of the instance: its processes, task queues, schema and mailbox sources. */
export function Status() {
  const { t } = useTranslation()
  const status = useInstanceStatus()
  if (status.isPending) return <Spinner />
  if (status.error) return <ErrorBox error={status.error} />
  const s = status.data
  const failing = failingSources(s)
  return (
    <>
      <Card>
        <CardHeader title={t('instance.status.services')} description={t('instance.status.servicesHelp')} />
        <div className="grid gap-4 px-5 pb-5 sm:grid-cols-3">
          {roles.map((r) => (
            <div key={r.role} className="flex items-center justify-between gap-2 rounded-md bg-surface-2 px-3 py-2.5">
              <span className="text-sm font-medium">{t(r.label)}</span>
              {s.roles[r.role] ? (
                <Badge tone="good">{t('instance.status.up')}</Badge>
              ) : (
                <Badge tone="critical">{t('instance.status.down')}</Badge>
              )}
            </div>
          ))}
        </div>
        {s.processes.length > 0 && (
          <Table>
            <thead>
              <tr>
                <Th>{t('instance.status.process')}</Th>
                <Th>{t('instance.status.version')}</Th>
                <Th>{t('instance.status.started')}</Th>
                <Th>{t('instance.status.lastSeen')}</Th>
              </tr>
            </thead>
            <tbody>
              {s.processes.map((p) => (
                <tr key={p.id}>
                  <Td>
                    <span className="flex items-center gap-2">
                      {p.up ? <Badge tone="good">{t('instance.status.up')}</Badge> : <Badge tone="critical">{t('instance.status.down')}</Badge>}
                      <span className="font-mono text-xs">{p.id}</span>
                    </span>
                  </Td>
                  <Td>{p.version}</Td>
                  <Td>{fmtRelative(p.started_at)}</Td>
                  <Td>{fmtRelative(p.seen_at)}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      <Card>
        <CardHeader title={t('instance.status.queues')} description={t('instance.status.queuesHelp')} />
        {s.queues ? (
          <Table>
            <thead>
              <tr>
                <Th>{t('instance.status.queue')}</Th>
                <Th className="text-right">{t('instance.status.pending')}</Th>
                <Th className="text-right">{t('instance.status.active')}</Th>
                <Th className="text-right">{t('instance.status.scheduled')}</Th>
                <Th className="text-right">{t('instance.status.retry')}</Th>
                <Th className="text-right">{t('instance.status.archived')}</Th>
                <Th className="text-right">{t('instance.status.today')}</Th>
              </tr>
            </thead>
            <tbody>
              {s.queues.map((q) => (
                <tr key={q.name}>
                  <Td>
                    <span className="flex items-center gap-2">
                      {q.name}
                      {q.paused && <Badge tone="warning">{t('instance.status.paused')}</Badge>}
                    </span>
                  </Td>
                  <Td className="text-right tabular-nums">{q.pending}</Td>
                  <Td className="text-right tabular-nums">{q.active}</Td>
                  <Td className="text-right tabular-nums">{q.scheduled}</Td>
                  <Td className="text-right tabular-nums">{q.retry}</Td>
                  <Td className="text-right tabular-nums">{q.archived}</Td>
                  <Td className="text-right tabular-nums">
                    {t('instance.status.todayCounts', { processed: q.processed_today, failed: q.failed_today })}
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        ) : (
          <div className="px-5 pb-5">
            <ErrorBox error={new Error(s.queues_error || t('instance.status.queuesUnavailable'))} />
          </div>
        )}
      </Card>

      <Versions s={s} />
      <AvailableUpdates />

      <Card>
        <CardHeader
          title={t('instance.status.sources')}
          description={
            failing.length > 0 ? t('instance.status.sourcesFailing', { count: failing.length }) : t('instance.status.sourcesHelp')
          }
        />
        {s.sources.length === 0 ? (
          <p className="px-5 pb-5 text-sm text-ink-3">{t('instance.status.noSources')}</p>
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>{t('instance.status.organization')}</Th>
                <Th>{t('instance.status.source')}</Th>
                <Th>{t('instance.status.state')}</Th>
                <Th>{t('instance.status.lastSuccess')}</Th>
                <Th>{t('instance.status.error')}</Th>
              </tr>
            </thead>
            <tbody>
              {s.sources.map((src) => (
                <tr key={src.id} className="align-top">
                  <Td>{src.org_name}</Td>
                  <Td>
                    <div className="font-medium">{src.name}</div>
                    <div className="text-xs text-ink-3">{kindNames[src.kind]}</div>
                  </Td>
                  <Td>
                    {!src.enabled ? (
                      <Badge>{t('instance.status.disabled')}</Badge>
                    ) : src.needs_reconnect ? (
                      <Badge tone="warning">{t('instance.status.reconnect')}</Badge>
                    ) : src.last_status === 'error' ? (
                      <Badge tone="critical">{t('instance.status.failing')}</Badge>
                    ) : src.last_status === 'ok' ? (
                      <Badge tone="good">{t('instance.status.ok')}</Badge>
                    ) : (
                      <Badge>{t('instance.status.notYet')}</Badge>
                    )}
                  </Td>
                  <Td className="whitespace-nowrap">{src.last_success_at ? fmtRelative(src.last_success_at) : t('instance.status.never')}</Td>
                  <Td className="max-w-md text-xs break-words text-ink-2">{src.last_error}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </>
  )
}

/** AvailableUpdates lists the releases newer than the running one, each with its severity and security fixes. */
function AvailableUpdates() {
  const { t } = useTranslation()
  const update = useInstanceUpdate()
  const releases = update.data?.releases ?? []
  if (releases.length === 0) return null
  return (
    <Card>
      <div id="updates" className="scroll-mt-4">
        <CardHeader title={t('instance.status.updates')} description={t('instance.status.updatesHelp')} />
      </div>
      <ol className="divide-y divide-line border-t border-line">
        {releases.map((r) => (
          <li key={r.version} className="space-y-2 px-5 py-4">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="font-mono text-sm font-medium">{r.version}</span>
              <SeverityChip level={updateLevel(r.severity)} />
              {r.date && <span className="text-xs text-ink-3">{fmtDate(r.date)}</span>}
              <a
                href={changelogUrl(r.version)}
                target="_blank"
                rel="noreferrer noopener"
                className="ml-auto text-xs underline underline-offset-2"
              >
                {t('update.notes')}
                <span className="sr-only"> ({t('common.newTab')})</span>
              </a>
            </div>
            {r.security.length > 0 && (
              <ul className="space-y-1.5 text-sm text-ink-2">
                {r.security.map((f, i) => (
                  <li key={i} className="flex items-start gap-2">
                    <SeverityChip level={f.severity} />
                    <span className="min-w-0">
                      {f.text}
                      {f.url && (
                        <>
                          {' '}
                          <a href={f.url} target="_blank" rel="noreferrer noopener" className="underline underline-offset-2">
                            {t('instance.status.advisory')}
                            <span className="sr-only"> ({t('common.newTab')})</span>
                          </a>
                        </>
                      )}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ol>
    </Card>
  )
}

/** Versions shows the versions of the API, the UI and the database schema, with what needs updating. */
function Versions({ s }: { s: InstanceStatus }) {
  const { t } = useTranslation()
  const update = useInstanceUpdate()
  const latest = update.data?.latest
  return (
    <Card>
      <CardHeader title={t('instance.status.versions')} description={t('instance.status.versionsHelp')} />
      <div className="grid gap-x-6 gap-y-5 px-5 pb-5 sm:grid-cols-3">
        <Version label={t('instance.status.app')} value={s.version}>
          {update.data?.available && latest ? (
            <>
              <SeverityChip level={updateLevel(update.data.severity)} />
              <span className="text-xs">{t('instance.status.updateAvailable', { version: latest.version })}</span>
              <a href={changelogUrl(latest.version)} target="_blank" rel="noreferrer noopener" className="text-xs underline underline-offset-2">
                {t('update.notes')}
                <span className="sr-only"> ({t('common.newTab')})</span>
              </a>
            </>
          ) : update.data && !update.data.check ? (
            <span className="text-xs text-ink-3">{t('instance.status.updateCheckOff')}</span>
          ) : latest ? (
            <Badge tone="good">{t('instance.status.upToDate')}</Badge>
          ) : null}
        </Version>
        <Version label={t('instance.status.ui')} value={uiVersion}>
          {sameVersion(uiVersion, s.version) ? (
            <Badge tone="good">{t('instance.status.matchesApp')}</Badge>
          ) : (
            <>
              <Badge tone="warning">{t('instance.status.differsFromApp')}</Badge>
              <span className="text-xs text-ink-3">{t('instance.status.differsHelp')}</span>
            </>
          )}
        </Version>
        <Version label={t('instance.status.database')} value={t('instance.status.schemaValue', { version: s.schema.current })}>
          {s.schema.current === s.schema.latest ? (
            <Badge tone="good">{t('instance.status.migrated')}</Badge>
          ) : (
            <Badge tone="warning">{t('instance.status.schemaBehind', { current: s.schema.current, latest: s.schema.latest })}</Badge>
          )}
        </Version>
      </div>
    </Card>
  )
}

function Version({ label, value, children }: { label: string; value: string; children?: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="text-xs text-ink-3">{label}</div>
      <div className="mt-0.5 truncate text-lg font-medium tabular-nums">{value}</div>
      {children && <div className="mt-1.5 flex flex-wrap items-center gap-2">{children}</div>}
    </div>
  )
}
