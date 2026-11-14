import { useMutation } from '@tanstack/react-query'
import { Download, XCircle } from 'lucide-react'

import { api } from '../lib/api'
import { Button } from './ui'

/**
 * ExportCSV downloads a list endpoint as CSV with the filters in use. It goes through the API client, since the
 * download needs the bearer token. query is the list's query string, without pagination.
 */
export function ExportCSV({ path, query, name }: { path: string; query: string; name: string }) {
  const download = useMutation({
    mutationFn: () => api.download(`${path}${query ? `${query}&` : '?'}format=csv`, `rualens-${name}.csv`),
  })
  return (
    <span className="inline-flex items-center gap-2">
      <Button onClick={() => download.mutate()} loading={download.isPending}>
        {!download.isPending && <Download className="size-4" aria-hidden />} Export CSV
      </Button>
      {download.error && (
        <span role="alert" className="inline-flex items-center gap-1 text-xs text-critical-ink">
          <XCircle className="size-3.5 text-critical" aria-hidden /> Export failed
        </span>
      )}
    </span>
  )
}
