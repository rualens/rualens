import { useMutation, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { CheckCircle2, CircleSlash, FileText, UploadCloud, XCircle } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import type { IngestOutcome, UploadResult } from '../lib/types'
import { Button, ErrorBox, Modal } from './ui'

const status: Record<IngestOutcome['status'], { label: MessageKey; icon: typeof CheckCircle2; className: string }> = {
  imported: { label: msg('import.imported'), icon: CheckCircle2, className: 'text-good-ink' },
  duplicate: { label: msg('import.duplicate'), icon: CircleSlash, className: 'text-ink-3' },
  invalid: { label: msg('import.invalid'), icon: XCircle, className: 'text-critical-ink' },
}

const kindLabels: Record<string, MessageKey> = {
  aggregate: msg('import.kind.aggregate'),
  forensic: msg('import.kind.forensic'),
  tls: msg('import.kind.tls'),
}

/**
 * ImportDialog uploads report files: a drop zone, then the outcome of every report found in them.
 * It opens with the `import` URL parameter, so pages, the command palette and /upload can link to it.
 */
export function ImportDialog() {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const dialog = useDialogParam('import')
  const input = useRef<HTMLInputElement>(null)
  const [dragging, setDragging] = useState(false)
  const upload = useMutation({
    mutationFn: (files: File[]) => api.upload<UploadResult>(`${base}/uploads`, files),
    // Every report-derived view may have changed.
    onSuccess: () => qc.invalidateQueries({ predicate: (q) => q.queryKey[1] === orgId }),
  })
  // Start afresh every time the dialog opens, also after leaving it through a report link.
  const { reset } = upload
  useEffect(() => {
    if (!dialog.isOpen) reset()
  }, [dialog.isOpen, reset])
  const send = (list: FileList | null) => {
    if (list?.length) upload.mutate(Array.from(list))
  }
  const close = () => dialog.close()
  const rows = upload.data?.files.flatMap((f) => f.outcomes.map((o) => ({ file: f.file, ...o }))) ?? []
  const count = (s: IngestOutcome['status']) => rows.filter((r) => r.status === s).length

  if (!canAdmin) return null
  return (
    <Modal
      open={dialog.isOpen}
      onClose={close}
      closeOnNavigate={false}
      wide="lg"
      title={t('import.title')}
      description={t('import.description')}
      footer={
        rows.length > 0 ? (
          <>
            <Button onClick={() => upload.reset()}>{t('import.more')}</Button>
            <Button variant="primary" onClick={close}>
              {t('notif.done')}
            </Button>
          </>
        ) : undefined
      }
    >
      {rows.length === 0 ? (
        <div
          onDragOver={(e) => {
            e.preventDefault()
            setDragging(true)
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={(e) => {
            e.preventDefault()
            setDragging(false)
            send(e.dataTransfer.files)
          }}
          className={clsx(
            'flex flex-col items-center rounded-lg border-2 border-dashed px-6 py-12 text-center transition-colors',
            dragging ? 'border-ink bg-surface-2' : 'border-line-strong',
          )}
        >
          <UploadCloud className="mb-3 size-8 text-ink-3" aria-hidden />
          <p className="text-sm font-medium">{t('import.drop')}</p>
          <p className="mt-1 text-sm text-ink-3">{t('import.pick')}</p>
          <Button className="mt-4" variant="primary" loading={upload.isPending} onClick={() => input.current?.click()}>
            {t('import.choose')}
          </Button>
          <input
            ref={input}
            type="file"
            multiple
            accept=".xml,.json,.gz,.zip,.eml,application/xml,application/json,application/gzip,application/zip,message/rfc822"
            className="hidden"
            onChange={(e) => {
              send(e.target.files)
              e.target.value = ''
            }}
          />
          {upload.error && (
            <div className="mt-4 w-full text-left">
              <ErrorBox error={upload.error} />
            </div>
          )}
        </div>
      ) : (
        <>
          <p className="mb-3 text-sm text-ink-2" role="status">
            {t('import.summary', { imported: count('imported'), duplicate: count('duplicate'), invalid: count('invalid') })}
          </p>
          <ul className="divide-y divide-line rounded-md border border-line">
            {rows.map((r, i) => {
              const s = status[r.status]
              const link =
                r.status === 'imported' && (r.kind === 'aggregate' || r.kind === 'tls') && r.report_id
                  ? `/o/${orgId}/${r.kind === 'tls' ? 'tls' : 'reports'}/${r.report_id}`
                  : null
              return (
                <li key={i} className="flex items-start gap-3 px-3 py-2.5 text-sm">
                  <FileText className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium" title={r.file}>
                      {r.file}
                    </p>
                    {r.domain && (
                      <p className="text-xs text-ink-2">
                        {t(kindLabels[r.kind ?? 'aggregate'])} · {r.domain}
                        {r.reporter && ` · ${r.reporter}`}
                        {r.messages !== undefined &&
                          (r.kind === 'aggregate' || r.kind === 'tls') &&
                          ` · ${r.kind === 'tls' ? t('import.sessions', { count: r.messages }) : t('dashboard.messages', { count: r.messages })}`}
                      </p>
                    )}
                    {r.error && <p className="text-xs text-critical-ink">{r.error}</p>}
                  </div>
                  {link ? (
                    <Link to={link} className={clsx('inline-flex shrink-0 items-center gap-1 text-xs font-medium underline-offset-2 hover:underline', s.className)}>
                      <s.icon className="size-3.5" aria-hidden />
                      {t(s.label)}
                    </Link>
                  ) : (
                    <span className={clsx('inline-flex shrink-0 items-center gap-1 text-xs font-medium', s.className)}>
                      <s.icon className="size-3.5" aria-hidden />
                      {t(s.label)}
                    </span>
                  )}
                </li>
              )
            })}
          </ul>
        </>
      )}
    </Modal>
  )
}
