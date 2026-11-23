import { useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { highlightJSON, highlightXML } from '../lib/highlight'
import { useOrg } from '../lib/hooks'
import { CopyButton } from './CopyButton'
import { Button, ErrorBox, Modal, Spinner } from './ui'

/** RawModal shows an original report file, an aggregate report's XML or a TLS report's JSON, with Copy and Download. */
export function RawModal({
  path,
  title,
  description,
  filename,
  open,
  onClose,
}: {
  /** The API path of the file, under the organization. */
  path: string
  title: string
  /** What the file is, such as who sent the report and for which period. */
  description?: string
  filename: string
  open: boolean
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const raw = useQuery({
    queryKey: ['raw', orgId, path],
    queryFn: async () => {
      const text = await api.text(path)
      // JSON arrives on one line; indent it to be read.
      if (!filename.endsWith('.json')) return text
      try {
        return JSON.stringify(JSON.parse(text), null, 2)
      } catch {
        return text
      }
    },
    enabled: open,
    staleTime: Infinity,
  })
  return (
    <Modal
      open={open}
      onClose={onClose}
      closeOnNavigate={false}
      wide="xl"
      title={title}
      description={description}
      footer={
        <>
          {raw.data && <CopyButton text={raw.data} />}
          <Button onClick={() => void api.download(path, filename)}>
            <Download className="size-4" aria-hidden /> {t('tlsReport.download')}
          </Button>
        </>
      }
    >
      {raw.isPending ? (
        <Spinner />
      ) : raw.error ? (
        <ErrorBox error={raw.error} />
      ) : (
        <pre className="code max-h-[60vh] overflow-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre">
          {(filename.endsWith('.json') ? highlightJSON : highlightXML)(raw.data).map((tok, i) =>
            tok.kind ? (
              <span key={i} className={`tok-${tok.kind}`}>
                {tok.text}
              </span>
            ) : (
              tok.text
            ),
          )}
        </pre>
      )}
    </Modal>
  )
}
