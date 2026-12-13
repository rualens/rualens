import { useQuery } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { api } from '../lib/api'
import { useOrg } from '../lib/hooks'
import { normalizeAddress, reportAddressFix, validAddress } from '../lib/reportAddress'
import type { DNSFinding, Source } from '../lib/types'
import { SuggestedRecord } from './CopyButton'
import { ApplyFix } from './DNSFix'
import { Field, Input } from './ui'

/**
 * ReportAddressFix shows the DMARC record a missing record or one without rua should have, with a report address
 * field: filled in with the address of the organization's first source, and optional without sources. The record,
 * the authorization an address on another domain needs, and their Apply buttons follow the address entered.
 */
export function ReportAddressFix({ finding }: { finding: DNSFinding }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const listId = useId()
  const sources = useQuery({ queryKey: ['sources', orgId], queryFn: () => api.get<Source[]>(`${base}/sources`) })
  const addresses = [...new Set((sources.data ?? []).map((s) => normalizeAddress(s.mailbox_address)).filter(Boolean))]
  const [input, setInput] = useState<string>()
  const entered = input ?? addresses[0] ?? ''
  const address = normalizeAddress(entered)
  const invalid = address !== '' && !validAddress(address)
  const fix = reportAddressFix(finding, invalid ? '' : address)
  const rua = invalid ? '' : address

  return (
    <div className="space-y-2">
      <Field
        label={t('reportAddress.label')}
        hint={
          invalid ? (
            <span className="text-critical-ink">{t('reportAddress.invalid')}</span>
          ) : addresses.length > 0 ? (
            t('reportAddress.hint')
          ) : (
            <Trans i18nKey="reportAddress.noSources" components={{ sources: <Link to={`/o/${orgId}/sources`} className="underline" /> }} />
          )
        }
      >
        <Input
          type="email"
          value={entered}
          onChange={(e) => setInput(e.target.value)}
          placeholder={addresses.length ? undefined : t('reportAddress.placeholder')}
          list={addresses.length > 1 ? listId : undefined}
          autoComplete="off"
          spellCheck={false}
        />
        {addresses.length > 1 && (
          <datalist id={listId}>
            {addresses.map((a) => (
              <option key={a} value={a} />
            ))}
          </datalist>
        )}
      </Field>
      {!invalid && fix.record && (
        <SuggestedRecord
          name={finding.fix_name}
          value={fix.record}
          actions={<ApplyFix name={finding.fix_name!} old={finding.fix_old ?? ''} value={fix.record} rua={rua} />}
        />
      )}
      {fix.authorization && (
        <>
          <p className="text-sm text-ink-2">{t('reportAddress.authorization', { host: fix.host, domain: fix.domain })}</p>
          <SuggestedRecord
            name={fix.authorization}
            value="v=DMARC1"
            actions={<ApplyFix name={fix.authorization} old="" value="v=DMARC1" rua={rua} />}
          />
        </>
      )}
    </div>
  )
}
