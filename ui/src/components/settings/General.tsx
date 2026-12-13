import { useMutation, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Check, ImageUp, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { brandPresets, mix, useOrgLogo } from '../../lib/brand'
import { useChartTheme } from '../../lib/chartTheme'
import { periodPresets } from '../../lib/filters'
import { useOrg } from '../../lib/hooks'
import type { Org, OrgUpdate, TimeseriesPoint } from '../../lib/types'
import { RatesChart } from '../StatsCharts'
import { Button, Card, CardHeader, ErrorBox, Field, Input, Select } from '../ui'

/** The colour charts use when the organization sets none, as in index.css. */
const defaultBrand = '#1f9e55'

/** General holds the organization's name, logo, brand colour and defaults. */
export function General() {
  const { t } = useTranslation()
  const { org, canAdmin } = useOrg()
  if (!org) return null
  return (
    <div className="space-y-4">
      <Identity key={`${org.name}${org.brand_color}`} />
      <Defaults key={`${org.default_period}${org.week_start}`} />
      {!canAdmin && <p className="text-sm text-ink-3">{t('settings.adminOnly')}</p>}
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
  const { t } = useTranslation()
  const { org, canAdmin } = useOrg()
  const [name, setName] = useState(org!.name)
  const [color, setColor] = useState(org!.brand_color)
  const save = useSaveOrg(t('settings.general.orgSaved'))
  const dirty = name.trim() !== org!.name || color !== org!.brand_color
  return (
    <Card>
      <CardHeader title={t('settings.general.org')} description={t('settings.general.orgHelp')} />
      <form
        className="space-y-5 px-5 pb-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ name: name.trim(), brand_color: color })
        }}
      >
        <div className="max-w-md">
          <Field label={t('domains.name')}>
            <Input value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} disabled={!canAdmin} />
          </Field>
        </div>
        <Logo />
        <BrandColor value={color} onChange={setColor} disabled={!canAdmin} />
        {save.error && <ErrorBox error={save.error} />}
        {canAdmin && (
          <div className="-mx-5 flex gap-2 border-t border-line px-5 pt-4">
            <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
              {t('sourcesPage.save')}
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
                {t('common.cancel')}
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
  const { t } = useTranslation()
  const { org, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const logo = useOrgLogo(org)
  const input = useRef<HTMLInputElement>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: ['me'] })
  const upload = useMutation({
    mutationFn: (f: File) => api.putFile<Org>(`${base}/logo`, f),
    onSuccess: async () => {
      await refresh()
      toast.success(t('settings.general.logoSaved'))
    },
  })
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/logo`),
    onSuccess: async () => {
      await refresh()
      toast.success(t('settings.general.logoRemoved'))
    },
  })
  const confirm = useConfirm()
  return (
    <div className="space-y-2">
      <span className="text-sm font-medium">{t('settings.general.logo')}</span>
      <div className="flex flex-wrap items-center gap-4">
        <span className="grid size-16 shrink-0 place-items-center overflow-hidden rounded-xl border border-line bg-white">
          {logo ? (
            <img src={logo} alt={t('settings.general.logoAlt', { name: org?.name })} className="size-full object-contain p-1.5" />
          ) : (
            <span className="text-lg font-semibold text-neutral-500">{org?.name.slice(0, 2).toUpperCase()}</span>
          )}
        </span>
        <div className="min-w-0 space-y-2">
          {canAdmin && (
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" loading={upload.isPending} onClick={() => input.current?.click()}>
                <ImageUp className="size-3.5" aria-hidden /> {logo ? t('settings.general.replace') : t('settings.general.upload')}
              </Button>
              {logo && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  loading={remove.isPending}
                  onClick={() =>
                    confirm({
                      title: t('confirm.title.removeLogo'),
                      message: t('settings.general.removeLogoConfirm'),
                      confirmLabel: t('confirm.remove'),
                      action: () => remove.mutateAsync(),
                    })
                  }
                >
                  <Trash2 className="size-3.5" aria-hidden /> {t('settings.general.remove')}
                </Button>
              )}
            </div>
          )}
          <p className="text-xs text-ink-3">{t('settings.general.logoHelp')}</p>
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
            if (f.size > 512 << 10) toast.error(t('settings.general.logoTooLarge'))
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
  const { t } = useTranslation()
  const current = value ?? defaultBrand
  const custom = !!value && !brandPresets.includes(value)
  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <span className="text-sm font-medium">{t('settings.general.brand')}</span>
        <div className="flex flex-wrap items-center gap-3 py-1.5 pl-1" role="radiogroup" aria-label={t('settings.general.brand')}>
          {brandPresets.map((c) => (
            <button
              key={c}
              type="button"
              role="radio"
              aria-checked={current === c}
              aria-label={c === defaultBrand ? t('settings.general.defaultColour', { colour: c }) : c}
              disabled={disabled}
              onClick={() => onChange(c === defaultBrand ? null : c)}
              className={clsx(
                'grid size-7 place-items-center rounded-full text-white shadow-[inset_0_0_0_1px_rgb(0_0_0/0.12)] disabled:cursor-not-allowed',
                current === c && 'outline-2 outline-offset-2 outline-ink',
              )}
              style={{ background: c }}
            >
              {current === c && <Check className="size-3.5 stroke-3" aria-hidden />}
            </button>
          ))}
          <label
            className={clsx(
              'relative grid size-7 cursor-pointer place-items-center overflow-hidden rounded-full text-white shadow-[inset_0_0_0_1px_rgb(0_0_0/0.12)]',
              custom && 'outline-2 outline-offset-2 outline-ink',
            )}
            style={{ background: custom ? current : 'conic-gradient(#e0453f, #e39a12, #1f9e55, #2563eb, #7c3aed, #e0453f)' }}
            title={t('settings.general.customColour')}
          >
            {custom && <Check className="size-3.5 stroke-3" aria-hidden />}
            <input
              type="color"
              aria-label={t('settings.general.customColour')}
              value={current}
              disabled={disabled}
              onChange={(e) => onChange(e.target.value)}
              className="absolute inset-0 cursor-pointer opacity-0"
            />
          </label>
          <span className="ml-1 font-mono text-[12.5px] text-ink-3">{current.toUpperCase()}</span>
        </div>
        <p className="text-xs text-ink-3">
          {t('settings.general.brandHelp')} {!value && t('settings.general.defaultGreen')}
        </p>
      </div>
      <div className="space-y-2">
        <span className="text-sm font-medium">{t('settings.general.preview')}</span>
        <ChartPreview color={current} />
      </div>
    </div>
  )
}

/** Thirty days of made-up traffic, so the preview reads like the pass rate chart of the dashboard. */
const previewData: TimeseriesPoint[] = Array.from({ length: 30 }, (_, i) => {
  const day = new Date(Date.now() - (29 - i) * 86_400_000).toISOString().slice(0, 10)
  const messages = 100
  const compliant = Math.round(90 + 8 * Math.sin(i / 3) * Math.cos(i / 7) + i / 6)
  return { day, messages, compliant: Math.min(compliant, messages), dkim_aligned: 0, spf_aligned: 0, quarantined: 0, rejected: 0 }
})
const previewPrevious = previewData.map((_, i) => Math.round(88 + 6 * Math.cos(i / 4)))

/** ChartPreview draws the DMARC pass rate chart in a colour, lighter on a dark page as the brand colour is. */
function ChartPreview({ color }: { color: string }) {
  const { dark } = useChartTheme()
  return (
    <div className="rounded-xl bg-surface-2 px-2 pt-2">
      <RatesChart data={previewData} previous={previewPrevious} metric="dmarc" brand={dark ? mix(color, 0.25) : color} height={180} />
    </div>
  )
}

function Defaults() {
  const { t } = useTranslation()
  const { org, canAdmin } = useOrg()
  const [period, setPeriod] = useState(org!.default_period)
  const [week, setWeek] = useState(org!.week_start)
  const save = useSaveOrg(t('settings.general.defaultsSaved'))
  const dirty = period !== org!.default_period || week !== org!.week_start
  return (
    <Card>
      <CardHeader title={t('settings.general.defaults')} description={t('settings.general.defaultsHelp')} />
      <form
        className="space-y-4 px-5 pb-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ default_period: period, week_start: week })
        }}
      >
        <div className="grid max-w-xl gap-4 sm:grid-cols-2">
          <Field label={t('settings.general.period')} hint={t('settings.general.periodHelp')}>
            <Select className="w-full" value={period} onChange={(e) => setPeriod(e.target.value)} disabled={!canAdmin}>
              {periodPresets.map((p) => (
                <option key={p.key} value={p.key}>
                  {t(p.label)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('settings.general.week')} hint={t('settings.general.weekHelp')}>
            <Select className="w-full" value={week} onChange={(e) => setWeek(e.target.value as typeof week)} disabled={!canAdmin}>
              <option value="monday">{t('settings.general.monday')}</option>
              <option value="sunday">{t('settings.general.sunday')}</option>
            </Select>
          </Field>
        </div>
        {save.error && <ErrorBox error={save.error} />}
        {canAdmin && (
          <div className="-mx-5 border-t border-line px-5 pt-4">
            <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
              {t('sourcesPage.save')}
            </Button>
          </div>
        )}
      </form>
    </Card>
  )
}
