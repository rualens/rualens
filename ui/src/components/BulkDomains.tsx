import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileUp } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { parseDomainList } from '../lib/domains'
import { useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'
import type { BulkDomainResult, BulkDomainsResult, BulkRecord, DNSConnection, Source } from '../lib/types'
import { CopyButton } from './CopyButton'
import { Badge, Button, ErrorBox, Field, Input, Modal, Table, Td, Th, type Tone } from './ui'

/** maxDomains is the most domains one request adds, as the API allows. */
const maxDomains = 1000

const lineStatus: Record<BulkDomainResult['status'], [MessageKey, Tone]> = {
  added: [msg('bulkDomains.status.added'), 'good'],
  exists: [msg('bulkDomains.status.exists'), 'neutral'],
  duplicate: [msg('bulkDomains.status.duplicate'), 'neutral'],
  invalid: [msg('bulkDomains.status.invalid'), 'critical'],
}

const recordStatus: Record<BulkRecord['status'], [MessageKey, Tone]> = {
  manual: [msg('bulkDomains.record.manual'), 'warning'],
  created: [msg('bulkDomains.record.created'), 'good'],
  updated: [msg('bulkDomains.record.updated'), 'good'],
  unchanged: [msg('bulkDomains.record.unchanged'), 'neutral'],
  failed: [msg('bulkDomains.record.failed'), 'critical'],
}

/** BulkDomainsModal adds many domains from pasted text or a CSV file, and publishes their DMARC records on request. */
export function BulkDomainsModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [text, setText] = useState('')
  const [rua, setRua] = useState<string>()
  const [publish, setPublish] = useState(true)
  const [result, setResult] = useState<BulkDomainsResult>()
  const sources = useQuery({ queryKey: ['sources', orgId], queryFn: () => api.get<Source[]>(`${base}/sources`), enabled: open })
  const conns = useQuery({ queryKey: ['dns-connections', orgId], queryFn: () => api.get<DNSConnection[]>(`${base}/dns-connections`), enabled: open })
  const addresses = [...new Set((sources.data ?? []).map((s) => s.mailbox_address).filter(Boolean))]
  const address = rua ?? addresses[0] ?? ''
  const domains = parseDomainList(text)
  const canPublish = (conns.data?.length ?? 0) > 0 && !!address

  const add = useMutation({
    mutationFn: () =>
      api.post<BulkDomainsResult>(`${base}/domains/bulk`, {
        domains,
        ...(address ? { rua: address } : {}),
        publish: canPublish && publish,
      }),
    onSuccess: (r) => {
      setResult(r)
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
      void qc.invalidateQueries({ queryKey: ['dns-connections', orgId] })
    },
  })
  const close = () => {
    setResult(undefined)
    setText('')
    onClose()
  }

  return (
    <Modal
      open={open}
      onClose={close}
      closeOnNavigate={false}
      wide="xl"
      title={t('bulkDomains.title')}
      description={result ? undefined : t('bulkDomains.description', { max: maxDomains })}
      footer={
        result ? (
          <Button variant="primary" onClick={close}>
            {t('common.close')}
          </Button>
        ) : (
          <>
            <Button onClick={close}>{t('common.cancel')}</Button>
            <Button
              variant="primary"
              form="bulk-domains"
              type="submit"
              loading={add.isPending}
              disabled={domains.length === 0 || domains.length > maxDomains}
            >
              {t('bulkDomains.add', { count: domains.length })}
            </Button>
          </>
        )
      }
    >
      {result ? (
        <Results result={result} />
      ) : (
        <form
          id="bulk-domains"
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate()
          }}
        >
          <Field
            label={t('bulkDomains.domains')}
            hint={
              domains.length > maxDomains
                ? t('bulkDomains.tooMany', { count: domains.length, max: maxDomains })
                : t('bulkDomains.domainsHint', { count: domains.length })
            }
          >
            <textarea
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={8}
              spellCheck={false}
              placeholder={'example.com\nexample.org'} // i18n-ignore
              className="w-full rounded-md border border-line bg-surface px-3 py-2 font-mono text-sm outline-none focus:border-accent focus:ring-1 focus:ring-accent"
            />
          </Field>
          <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-ink-2 hover:text-ink">
            <FileUp className="size-4" aria-hidden />
            {t('bulkDomains.file')}
            <input
              type="file"
              accept=".csv,.txt,text/csv,text/plain"
              className="sr-only"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) void f.text().then(setText)
                e.target.value = ''
              }}
            />
          </label>
          <Field label={t('bulkDomains.rua')} hint={t('bulkDomains.ruaHint')}>
            <Input
              value={address}
              onChange={(e) => setRua(e.target.value)}
              list="bulk-rua"
              placeholder="dmarc@example.com" // i18n-ignore
              type="email"
            />
            <datalist id="bulk-rua">
              {addresses.map((a) => (
                <option key={a} value={a} />
              ))}
            </datalist>
          </Field>
          {canPublish && (
            <label className="flex items-start gap-2 text-sm">
              <input type="checkbox" className="mt-1" checked={publish} onChange={(e) => setPublish(e.target.checked)} />
              <span>
                <b className="block font-medium">{t('bulkDomains.publish')}</b>
                <span className="text-ink-2">{t('bulkDomains.publishHint')}</span>
              </span>
            </label>
          )}
          {add.error && <ErrorBox error={add.error} />}
        </form>
      )}
    </Modal>
  )
}

function Results({ result: r }: { result: BulkDomainsResult }) {
  const { t } = useTranslation()
  const s = r.summary
  const problems = r.results.filter((x) => x.status === 'invalid' || x.dmarc?.status === 'failed' || x.authorization?.status === 'failed')
  const manual = r.results.filter((x) => x.dmarc?.status === 'manual' || x.authorization?.status === 'manual')
  return (
    <div className="space-y-4">
      <p className="text-sm">
        {[
          t('bulkDomains.summary.added', { count: s.added }),
          s.exists > 0 && t('bulkDomains.summary.exists', { count: s.exists }),
          s.invalid > 0 && t('bulkDomains.summary.invalid', { count: s.invalid }),
          s.published > 0 && t('bulkDomains.summary.published', { count: s.published }),
          s.failed > 0 && t('bulkDomains.summary.failed', { count: s.failed }),
        ]
          .filter(Boolean)
          .join(' · ')}
      </p>
      {problems.length > 0 && <p className="text-sm text-critical-ink">{t('bulkDomains.problems', { count: problems.length })}</p>}
      {manual.length > 0 && <p className="text-sm text-ink-2">{t('bulkDomains.manualHelp')}</p>}
      <div className="max-h-[50vh] overflow-auto rounded-md border border-line">
        <Table>
          <thead>
            <tr>
              <Th>{t('forensic.list.domain')}</Th>
              <Th>{t('topSenders.status')}</Th>
              <Th>{t('bulkDomains.records')}</Th>
            </tr>
          </thead>
          <tbody>
            {[...problems, ...r.results.filter((x) => !problems.includes(x))].map((x) => {
              const [label, tone] = lineStatus[x.status]
              return (
                <tr key={x.line} className="align-top">
                  <Td>
                    <span className="font-mono text-xs break-all">{x.name || x.input}</span>
                  </Td>
                  <Td>
                    <Badge tone={tone}>{t(label)}</Badge>
                    {x.error && <p className="mt-1 text-xs text-critical-ink">{x.error}</p>}
                  </Td>
                  <Td>
                    <div className="space-y-2">
                      {[x.dmarc, x.authorization]
                        .filter((rec): rec is BulkRecord => !!rec)
                        .map((rec) => (
                          <RecordLine key={rec.name} rec={rec} />
                        ))}
                    </div>
                  </Td>
                </tr>
              )
            })}
          </tbody>
        </Table>
      </div>
    </div>
  )
}

function RecordLine({ rec }: { rec: BulkRecord }) {
  const { t } = useTranslation()
  const [label, tone] = recordStatus[rec.status]
  return (
    <div className="min-w-0 space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <Badge tone={tone}>{t(label)}</Badge>
        {rec.connection && rec.status !== 'manual' && <span className="text-xs text-ink-3">{rec.connection}</span>}
      </div>
      <div className="flex items-center gap-1">
        <p className="min-w-0 flex-1 font-mono text-xs break-all text-ink-2">
          TXT {rec.name} · {rec.record}
        </p>
        {rec.status === 'manual' && <CopyButton text={rec.record} />}
      </div>
      {rec.error && <p className="text-xs text-critical-ink">{rec.error}</p>}
    </div>
  )
}
