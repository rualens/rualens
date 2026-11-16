import { useMutation } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { createElement } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import type { SecondaryAction } from '../components/ui'
import { api } from './api'
import { errorMessage } from './errors'

/**
 * useExportCSV downloads a list endpoint as CSV with the filters in use, as a page header action. It goes
 * through the API client, since the download needs the bearer token. query is the list's query string,
 * without pagination.
 */
export function useExportCSV(path: string, query: string, name: string): SecondaryAction {
  const { t } = useTranslation()
  const download = useMutation({
    mutationFn: () => api.download(`${path}${query ? `${query}&` : '?'}format=csv`, `rualens-${name}.csv`),
    onError: (err) => toast.error(t('export.failed'), { description: errorMessage(err) }),
  })
  return {
    label: t('export.csv'),
    icon: createElement(Download, { 'aria-hidden': true }),
    onSelect: () => download.mutate(),
    loading: download.isPending,
  }
}
