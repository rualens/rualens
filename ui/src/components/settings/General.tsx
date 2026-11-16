import { useMutation, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Check, ImageUp, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { api } from '../../lib/api'
import { brandPresets, mix, useOrgLogo } from '../../lib/brand'
import { periodPresets } from '../../lib/filters'
import { useOrg } from '../../lib/hooks'
import type { Org, OrgUpdate } from '../../lib/types'
import { Button, Card, CardHeader, ErrorBox, Field, Input, Select } from '../ui'

/** The colour charts use when the organization sets none, as in index.css. */
const defaultBrand = '#1f9e55'

/** General holds the organization's name, logo, brand colour and defaults. */
export function General() {
  const { org, canAdmin } = useOrg()
  if (!org) return null
  return (
    <div className="space-y-4">
      <Identity key={`${org.name}${org.brand_color}`} />
      <Defaults key={`${org.default_period}${org.week_start}`} />
      {!canAdmin && <p className="text-sm text-ink-3">Only admins and owners can change these settings.</p>}
    </div>
  )
}

/** useSaveOrg patches the organization and refreshes it everywhere. */
function useSaveOrg(done: string) {
  const { base } = useOrg()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (u: OrgUpdate) => api.patch<Org>(base, u),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['me'] })
      toast.success(done)
    },
  })
}

function Identity() {
  const { org, canAdmin } = useOrg()
  const [name, setName] = useState(org!.name)
  const [color, setColor] = useState(org!.brand_color)
  const save = useSaveOrg('Organization saved')
  const dirty = name.trim() !== org!.name || color !== org!.brand_color
  return (
    <Card>
      <CardHeader title="Organization" description="The name appears in notifications; the logo and colour personalize the app for every member." />
      <form
        className="space-y-5 px-5 pb-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ name: name.trim(), brand_color: color })
        }}
      >
        <div className="max-w-md">
          <Field label="Name">
            <Input value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} disabled={!canAdmin} />
          </Field>
        </div>
        <Logo />
        <BrandColor value={color} onChange={setColor} disabled={!canAdmin} />
        {save.error && <ErrorBox error={save.error} />}
        {canAdmin && (
          <div className="flex gap-2">
            <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
              Save
            </Button>
            {dirty && (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setName(org!.name)
                  setColor(org!.brand_color)
                }}
              >
                Cancel
              </Button>
            )}
          </div>
        )}
      </form>
    </Card>
  )
}

/** Logo uploads the organization's logo, saved right away, or removes it. */
function Logo() {
  const { org, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const logo = useOrgLogo(org)
  const input = useRef<HTMLInputElement>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: ['me'] })
  const upload = useMutation({
    mutationFn: (f: File) => api.putFile<Org>(`${base}/logo`, f),
    onSuccess: async () => {
      await refresh()
      toast.success('Logo saved')
    },
  })
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/logo`),
    onSuccess: async () => {
      await refresh()
      toast.success('Logo removed')
    },
  })
  return (
    <div className="space-y-2">
      <span className="text-sm font-medium">Logo</span>
      <div className="flex flex-wrap items-center gap-4">
        <span className="grid size-16 shrink-0 place-items-center overflow-hidden rounded-xl border border-line bg-white">
          {logo ? (
            <img src={logo} alt={`${org?.name} logo`} className="size-full object-contain p-1.5" />
          ) : (
            <span className="text-lg font-semibold text-neutral-500">{org?.name.slice(0, 2).toUpperCase()}</span>
          )}
        </span>
        <div className="min-w-0 space-y-2">
          {canAdmin && (
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" loading={upload.isPending} onClick={() => input.current?.click()}>
                <ImageUp className="size-3.5" aria-hidden /> {logo ? 'Replace' : 'Upload'}
              </Button>
              {logo && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  loading={remove.isPending}
                  onClick={() => confirm('Remove the logo? Members see the initials of the organization instead.') && remove.mutate()}
                >
                  <Trash2 className="size-3.5" aria-hidden /> Remove
                </Button>
              )}
            </div>
          )}
          <p className="text-xs text-ink-3">PNG, JPEG or SVG up to 512 KB. A square image works best; it is shown in the sidebar.</p>
        </div>
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg,image/svg+xml"
          className="hidden"
          onChange={(e) => {
            const f = e.target.files?.[0]
            e.target.value = ''
            if (!f) return
            if (f.size > 512 << 10) toast.error('The logo is larger than 512 KB.')
            else upload.mutate(f)
          }}
        />
      </div>
      {(upload.error || remove.error) && <ErrorBox error={upload.error ?? remove.error} />}
    </div>
  )
}

/** BrandColor picks a preset or custom colour, with a chart drawn in it. */
function BrandColor({ value, onChange, disabled }: { value: string | null; onChange: (c: string | null) => void; disabled?: boolean }) {
  const current = value ?? defaultBrand
  const custom = !!value && !brandPresets.includes(value)
  return (
    <div className="space-y-2">
      <span className="text-sm font-medium">Brand colour</span>
      <div className="flex flex-wrap items-start gap-6">
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2" role="radiogroup" aria-label="Brand colour">
            {brandPresets.map((c) => (
              <button
                key={c}
                type="button"
                role="radio"
                aria-checked={current === c}
                aria-label={c === defaultBrand ? `${c} (default)` : c}
                disabled={disabled}
                onClick={() => onChange(c === defaultBrand ? null : c)}
                className={clsx(
                  'grid size-8 place-items-center rounded-full text-white ring-offset-2 ring-offset-surface disabled:cursor-not-allowed',
                  current === c && 'ring-2 ring-ink',
                )}
                style={{ background: c }}
              >
                {current === c && <Check className="size-4" aria-hidden />}
              </button>
            ))}
            <label
              className={clsx(
                'relative grid size-8 cursor-pointer place-items-center overflow-hidden rounded-full border border-dashed border-line-strong text-xs text-ink-3 ring-offset-2 ring-offset-surface',
                custom && 'ring-2 ring-ink',
              )}
              style={custom ? { background: current, borderStyle: 'solid' } : undefined}
              title="Custom colour"
            >
              {!custom && '+'}
              <input
                type="color"
                aria-label="Custom colour"
                value={current}
                disabled={disabled}
                onChange={(e) => onChange(e.target.value)}
                className="absolute inset-0 cursor-pointer opacity-0"
              />
            </label>
          </div>
          <p className="max-w-sm text-xs text-ink-3">
            Used for chart series. Status colours stay green, amber and red. {value ? <span className="font-mono">{value}</span> : 'Default green.'}
          </p>
        </div>
        <ChartPreview color={current} />
      </div>
    </div>
  )
}

const previewPoints = [62, 66, 64, 71, 69, 75, 78, 74, 81, 84, 82, 88]

/** ChartPreview draws a small pass-rate chart in a colour, as on a light and a dark page. */
function ChartPreview({ color }: { color: string }) {
  const pts = previewPoints.map((v, i) => `${(i / (previewPoints.length - 1)) * 200},${60 - ((v - 55) / 40) * 56}`).join(' ')
  return (
    <div className="grid w-full max-w-84 grid-cols-2 gap-2 sm:w-84" aria-hidden>
      {[
        ['#ffffff', color, '#e5e5e5'],
        ['#171717', mix(color, 0.25), '#333333'],
      ].map(([bg, stroke, grid]) => (
        <svg key={bg} viewBox="0 0 200 64" className="h-16 w-full rounded-lg border border-line" style={{ background: bg }}>
          {[16, 32, 48].map((y) => (
            <line key={y} x1="0" x2="200" y1={y} y2={y} stroke={grid} strokeWidth="1" />
          ))}
          <polygon points={`0,64 ${pts} 200,64`} fill={stroke} opacity="0.15" />
          <polyline points={pts} fill="none" stroke={stroke} strokeWidth="2.5" strokeLinejoin="round" />
        </svg>
      ))}
    </div>
  )
}

function Defaults() {
  const { t } = useTranslation()
  const { org, canAdmin } = useOrg()
  const [period, setPeriod] = useState(org!.default_period)
  const [week, setWeek] = useState(org!.week_start)
  const save = useSaveOrg('Defaults saved')
  const dirty = period !== org!.default_period || week !== org!.week_start
  return (
    <Card>
      <CardHeader title="Defaults" description="Apply to every member and page." />
      <form
        className="space-y-4 px-5 pb-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ default_period: period, week_start: week })
        }}
      >
        <div className="grid max-w-xl gap-4 sm:grid-cols-2">
          <Field label="Default period" hint="Pages open with it unless a link sets another one.">
            <Select className="w-full" value={period} onChange={(e) => setPeriod(e.target.value)} disabled={!canAdmin}>
              {periodPresets.map((p) => (
                <option key={p.key} value={p.key}>
                  {t(p.label)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Week starts on" hint="In the date picker.">
            <Select className="w-full" value={week} onChange={(e) => setWeek(e.target.value as typeof week)} disabled={!canAdmin}>
              <option value="monday">Monday</option>
              <option value="sunday">Sunday</option>
            </Select>
          </Field>
        </div>
        {save.error && <ErrorBox error={save.error} />}
        {canAdmin && (
          <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
            Save
          </Button>
        )}
      </form>
    </Card>
  )
}
