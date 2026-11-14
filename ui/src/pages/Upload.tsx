import { useMutation, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { UploadCloud } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'react-router'

import { Badge, Button, Card, CardHeader, ErrorBox, PageHeader, Table, Td, Th, type Tone } from '../components/ui'
import { api } from '../lib/api'
import { fmtNumber } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { IngestOutcome, UploadResult } from '../lib/types'

const statusTone: Record<IngestOutcome['status'], Tone> = { imported: 'good', duplicate: 'neutral', invalid: 'critical' }

export default function UploadPage() {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [dragging, setDragging] = useState(false)

  const upload = useMutation({
    mutationFn: (files: File[]) => api.upload<UploadResult>(`${base}/uploads`, files),
    // Every report-derived view may have changed.
    onSuccess: () => qc.invalidateQueries({ predicate: (q) => q.queryKey[1] === orgId }),
  })
  const send = (list: FileList | null) => {
    if (list?.length) upload.mutate(Array.from(list))
  }

  const rows = upload.data?.files.flatMap((f) => f.outcomes.map((o) => ({ file: f.file, ...o }))) ?? []

  return (
    <>
      <PageHeader
        title="Upload reports"
        description="Import report files you already have: DMARC XML, TLS report JSON, .gz, .zip or whole .eml messages."
      />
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
          'flex flex-col items-center rounded-lg border-2 border-dashed px-6 py-14 text-center transition-colors',
          dragging ? 'border-accent bg-surface-2' : 'border-line bg-surface',
        )}
      >
        <UploadCloud className="mb-3 size-8 text-ink-3" aria-hidden />
        <p className="text-sm font-medium">Drop files here</p>
        <p className="mt-1 text-sm text-ink-3">Up to 50 files per upload</p>
        <Button className="mt-4" variant="primary" loading={upload.isPending} onClick={() => input.current?.click()}>
          Choose files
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
      </div>
      {upload.error && (
        <div className="mt-4">
          <ErrorBox error={upload.error} />
        </div>
      )}
      {rows.length > 0 && (
        <Card className="mt-5">
          <CardHeader
            title="Results"
            description={`${rows.filter((r) => r.status === 'imported').length} imported, ${
              rows.filter((r) => r.status === 'duplicate').length
            } already present, ${rows.filter((r) => r.status === 'invalid').length} invalid`}
          />
          <Table>
            <thead>
              <tr>
                <Th>File</Th>
                <Th>Report</Th>
                <Th>Status</Th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r, i) => (
                <tr key={i} className="align-top">
                  <Td className="max-w-64 truncate text-xs" >
                    <span title={r.file}>{r.file}</span>
                  </Td>
                  <Td className="text-xs text-ink-2">
                    {r.domain && (
                      <div>
                        {r.kind} · {r.domain}
                        {r.reporter && ` · ${r.reporter}`}
                        {r.kind === 'aggregate' &&
                          r.messages !== undefined &&
                          ` · ${fmtNumber(r.messages)} ${r.messages === 1 ? 'message' : 'messages'}`}
                        {r.kind === 'tls' &&
                          r.messages !== undefined &&
                          ` · ${fmtNumber(r.messages)} ${r.messages === 1 ? 'session' : 'sessions'}`}
                      </div>
                    )}
                    {r.error && <div className="text-critical-ink">{r.error}</div>}
                  </Td>
                  <Td>
                    {r.status === 'imported' && (r.kind === 'aggregate' || r.kind === 'tls') && r.report_id ? (
                      <Link to={`/o/${orgId}/${r.kind === 'tls' ? 'tls' : 'reports'}/${r.report_id}`}>
                        <Badge tone="good">imported</Badge>
                      </Link>
                    ) : (
                      <Badge tone={statusTone[r.status]}>{r.status}</Badge>
                    )}
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </Card>
      )}
    </>
  )
}
