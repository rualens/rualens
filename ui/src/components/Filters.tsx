import { rangePresets, useDomains, useFilters } from '../lib/hooks'
import { Select } from './ui'

/** Filters renders the domain and date-range controls shared by list and chart views. */
export function Filters() {
  const f = useFilters()
  const domains = useDomains()
  return (
    <div className="flex flex-wrap items-center gap-2">
      <label className="sr-only" htmlFor="filter-domain">
        Domain
      </label>
      <Select id="filter-domain" value={f.domainId} onChange={(e) => f.update({ domain: e.target.value })}>
        <option value="">All domains</option>
        {domains.data?.map((d) => (
          <option key={d.id} value={d.id}>
            {d.name}
          </option>
        ))}
      </Select>
      <label className="sr-only" htmlFor="filter-range">
        Date range
      </label>
      <Select id="filter-range" value={f.days} onChange={(e) => f.update({ days: Number(e.target.value) })}>
        {rangePresets.map((p) => (
          <option key={p.days} value={p.days}>
            {p.label}
          </option>
        ))}
      </Select>
    </div>
  )
}
