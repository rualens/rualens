import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleCheck, Wand2 } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { connectionFor } from '../lib/dns'
import { DNSFixContext, fixKey, useDNSFix } from '../lib/dnsFix'
import { useOrg } from '../lib/hooks'
import type { AppliedFix, DNSConnection } from '../lib/types'
import { Button, ErrorBox, Modal } from './ui'

/** DNSFixProvider lets the findings below it apply their fixes, for organization admins. */
export function DNSFixProvider({ domainId, children }: { domainId: string; children: ReactNode }) {
  const { orgId, base, canAdmin } = useOrg()
  const conns = useQuery({
    queryKey: ['dns-connections', orgId],
    queryFn: () => api.get<DNSConnection[]>(`${base}/dns-connections`),
    enabled: canAdmin,
  })
  const [applied, setApplied] = useState(() => new Set<string>())
  const value = useMemo(
    () => ({
      domainId,
      connections: canAdmin ? (conns.data ?? []) : [],
      applied,
      markApplied: (key: string) => setApplied((s) => new Set(s).add(key)),
    }),
    [domainId, canAdmin, conns.data, applied],
  )
  return <DNSFixContext.Provider value={value}>{children}</DNSFixContext.Provider>
}

/**
 * ApplyFix offers to apply a suggested record through the DNS provider serving its name, after showing the change.
 * It shows nothing when no connection serves the name or the user cannot apply fixes.
 */
export function ApplyFix({ name, old, value }: { name: string; old: string; value: string }) {
  const { t } = useTranslation()
  const ctx = useDNSFix()
  const [open, setOpen] = useState(false)
  const target = ctx && connectionFor(ctx.connections, name)
  if (!ctx || !target) return null
  const key = fixKey(name, old, value)
  if (ctx.applied.has(key))
    return (
      <span className="flex items-center gap-1 px-2 text-xs text-good-ink">
        <CircleCheck className="size-3.5" aria-hidden /> {t('dnsFix.applied')}
      </span>
    )
  return (
    <>
      <Button size="sm" variant="ghost" onClick={() => setOpen(true)}>
        <Wand2 className="size-4" aria-hidden /> {t('dnsFix.apply')}
      </Button>
      {open && (
        <ApplyDialog
          name={name}
          old={old}
          value={value}
          connection={target.conn.name}
          zone={target.zone}
          onDone={() => ctx.markApplied(key)}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  )
}

function ApplyDialog({
  name,
  old,
  value,
  connection,
  zone,
  onDone,
  onClose,
}: {
  name: string
  old: string
  value: string
  connection: string
  zone: string
  onDone: () => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const ctx = useDNSFix()!
  const qc = useQueryClient()
  const apply = useMutation({
    mutationFn: () => api.post<AppliedFix>(`${base}/domains/${ctx.domainId}/dns/apply`, { name, old, new: value }),
    onSuccess: (r) => {
      toast.success(t('dnsFix.done', { connection: r.connection_name }))
      onDone()
      void qc.invalidateQueries({ queryKey: ['dns', orgId, ctx.domainId] })
      void qc.invalidateQueries({ queryKey: ['spf', orgId, ctx.domainId] })
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title={t('dnsFix.title')}
      description={t('dnsFix.description', { connection, zone })}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={apply.isPending} onClick={() => apply.mutate()}>
            {t('dnsFix.confirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <p className="font-mono text-xs break-all text-ink-3">TXT {name}</p>
        <div className="overflow-hidden rounded-md border border-line font-mono text-xs">
          {old ? (
            <div className="flex gap-2 bg-critical-soft px-3 py-2 text-critical-ink">
              <span aria-hidden>−</span>
              <span className="sr-only">{t('dnsFix.removed')}</span>
              <span className="break-all whitespace-pre-wrap">{old}</span>
            </div>
          ) : (
            <div className="px-3 py-2 font-sans text-ink-3">{t('dnsFix.newRecord')}</div>
          )}
          <div className="flex gap-2 border-t border-line bg-good-soft px-3 py-2 text-good-ink">
            <span aria-hidden>+</span>
            <span className="sr-only">{t('dnsFix.added')}</span>
            <span className="break-all whitespace-pre-wrap">{value}</span>
          </div>
        </div>
        <p className="text-xs text-ink-2">{t('dnsFix.others')}</p>
        <p className="text-xs text-ink-2">{t('dnsFix.propagation')}</p>
        {apply.error && <ErrorBox error={apply.error} />}
      </div>
    </Modal>
  )
}
