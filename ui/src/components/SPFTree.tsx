import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, Network, RefreshCw } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { useOrg } from '../lib/hooks'
import type { SPFAnalysis, SPFNode } from '../lib/types'
import { Findings } from './Findings'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Spinner, type Tone } from './ui'

/** SPFCard shows a domain's SPF record, when given, and how many DNS lookups a domain's SPF record needs, with the tree of its includes. */
export function SPFCard({ domainId, record }: { domainId: string; record?: ReactNode }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const spf = useQuery({
    queryKey: ['spf', orgId, domainId],
    queryFn: () => api.get<SPFAnalysis>(`${base}/domains/${domainId}/spf`),
    staleTime: 5 * 60_000,
  })
  return (
    <Card>
      <CardHeader
        title={'SPF'}
        description={t('domain.spfHelp')}
        actions={
          <Button size="sm" loading={spf.isFetching} onClick={() => void spf.refetch()}>
            <RefreshCw className="size-4" /> {t('spfTree.checkAgain')}
          </Button>
        }
      />
      {record && <div className="px-4 pt-1">{record}</div>}
      {spf.isPending ? (
        <Spinner label={t('spfTree.resolving')} />
      ) : spf.error ? (
        <div className="p-4">
          <ErrorBox error={spf.error} />
        </div>
      ) : !spf.data.root ? (
        <>
          <Findings findings={spf.data.findings} className="px-4 pt-4" />
          <EmptyState icon={<Network className="size-8" />} title={t('spfTree.none')} />
        </>
      ) : (
        <div className="space-y-4 p-4">
          <div>
            <h3 className="text-sm font-medium">{t('spfTree.title')}</h3>
            <p className="mt-0.5 text-[13px] text-ink-3">{t('spfTree.description')}</p>
          </div>
          <div className="flex flex-wrap items-center gap-x-8 gap-y-3">
            <Meter label={t('spfTree.lookups')} value={spf.data.lookups} limit={spf.data.lookup_limit} />
            <Meter label={t('spfTree.voidLookups')} value={spf.data.void_lookups} limit={spf.data.void_lookup_limit} />
          </div>
          <Findings findings={spf.data.findings} />
          <ul className="rounded-md border border-line">
            <TreeNode node={spf.data.root} depth={0} counted={0} limit={spf.data.lookup_limit} />
          </ul>
        </div>
      )}
    </Card>
  )
}

function meterTone(value: number, limit: number): Tone {
  return value > limit ? 'critical' : value >= limit - 1 && limit > 2 ? 'warning' : 'good'
}

function Meter({ label, value, limit }: { label: string; value: number; limit: number }) {
  const tone = meterTone(value, limit)
  return (
    <div className="min-w-48">
      <div className="mb-1 flex items-center justify-between gap-3 text-sm">
        <span className="text-ink-2">{label}</span>
        <Badge tone={tone}>
          <span className="tabular">
            {value} / {limit}
          </span>
        </Badge>
      </div>
      <div
        className="h-1.5 overflow-hidden rounded-full bg-surface-2"
        role="meter"
        aria-label={label}
        aria-valuenow={value}
        aria-valuemin={0}
        aria-valuemax={limit}
      >
        <div
          className={clsx(
            'h-full rounded-full',
            tone === 'critical' ? 'bg-critical' : tone === 'warning' ? 'bg-warning' : 'bg-good',
          )}
          style={{ width: `${Math.min(100, (value / limit) * 100)}%` }}
        />
      </div>
    </div>
  )
}

const hasErrors = (n: SPFNode): boolean => n.findings.some((f) => f.severity === 'error') || n.children.some(hasErrors)

/**
 * TreeNode renders a record and its includes. counted is the number of lookups receivers have made when they
 * reach this record, including the include that leads to it, so records reached after the limit can be marked.
 */
function TreeNode({ node, depth, counted, limit }: { node: SPFNode; depth: number; counted: number; limit: number }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(depth < 2 || hasErrors(node))
  // Each include term counts when receivers reach it; the other lookups of a record are counted first. The
  // order of terms is not kept, so this is an estimate of where the limit is reached.
  const ownLookups = node.lookups - node.children.length
  const overLimit = counted > limit || counted + ownLookups > limit
  const starts: number[] = []
  for (let i = 0, at = counted + ownLookups; i < node.children.length; i++) {
    at += 1
    starts.push(at)
    at += node.children[i].total
  }
  const Toggle = open ? ChevronDown : ChevronRight
  return (
    <li className={clsx(depth > 0 && 'border-t border-line')}>
      <div className="flex items-start gap-2 px-3 py-2" style={{ paddingLeft: `${0.75 + depth * 1.25}rem` }}>
        {node.children.length > 0 ? (
          <button
            type="button"
            className="mt-0.5 rounded text-ink-3 hover:text-ink"
            aria-expanded={open}
            aria-label={t(open ? 'spfTree.collapse' : 'spfTree.expand', { domain: node.domain })}
            onClick={() => setOpen(!open)}
          >
            <Toggle className="size-4" />
          </button>
        ) : (
          <span className="size-4 shrink-0" />
        )}
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs font-semibold break-all">{node.term ?? node.domain}</span>
            <span className="tabular text-xs text-ink-3">
              {t('spfTree.nodeLookups', { count: node.lookups })}
              {node.total !== node.lookups && ` · ${t('spfTree.withIncludes', { count: node.total })}`}
            </span>
            {overLimit && <Badge tone="critical">{t('spfTree.beyondLimit')}</Badge>}
          </div>
          {node.record && <p className="mt-1 font-mono text-xs break-all text-ink-3">{node.record}</p>}
          <Findings findings={node.findings} name={node.term ? undefined : node.domain} className="mt-1.5" />
        </div>
      </div>
      {open && node.children.length > 0 && (
        <ul>
          {node.children.map((c, i) => (
            <TreeNode key={c.term ?? c.domain} node={c} depth={depth + 1} counted={starts[i]} limit={limit} />
          ))}
        </ul>
      )}
    </li>
  )
}
