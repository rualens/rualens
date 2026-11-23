import type { EChartsCoreOption } from 'echarts/core'
import { useEffect, useState } from 'react'

/** Chart colors resolved from the CSS tokens of the current color scheme. */
export interface ChartTheme {
  dark: boolean
  surface: string
  ink: string
  ink2: string
  ink3: string
  grid: string
  border: string
  borderStrong: string
  bar: string
  brand: string
  good: string
  warning: string
  critical: string
  series: [string, string, string]
}

function readTheme(): ChartTheme {
  const s = getComputedStyle(document.documentElement)
  const v = (name: string) => s.getPropertyValue(name).trim()
  return {
    dark: document.documentElement.dataset.theme === 'dark',
    surface: v('--surface'),
    ink: v('--ink'),
    ink2: v('--ink-2'),
    ink3: v('--ink-3'),
    grid: v('--grid'),
    border: v('--border'),
    borderStrong: v('--border-strong'),
    bar: v('--bar'),
    brand: v('--brand'),
    good: v('--good'),
    warning: v('--warning'),
    critical: v('--critical'),
    series: [v('--series-1'), v('--series-2'), v('--series-3')],
  }
}

/** useChartTheme re-reads the tokens when the theme or the brand color on <html> changes. */
export function useChartTheme(): ChartTheme {
  const [theme, setTheme] = useState(readTheme)
  useEffect(() => {
    const mo = new MutationObserver(() => setTheme(readTheme()))
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'style'] })
    return () => mo.disconnect()
  }, [])
  return theme
}

/** withAlpha turns a #rrggbb color into rgba() with the given opacity. */
export function withAlpha(hex: string, alpha: number): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex)
  if (!m) return hex
  const n = parseInt(m[1], 16)
  return `rgba(${n >> 16},${(n >> 8) & 255},${n & 255},${alpha})`
}

/** fadedArea fills under a line with its color, fading to transparent. */
export function fadedArea(color: string) {
  return {
    color: {
      type: 'linear',
      x: 0,
      y: 0,
      x2: 0,
      y2: 1,
      colorStops: [
        { offset: 0, color: withAlpha(color, 0.2) },
        { offset: 1, color: withAlpha(color, 0) },
      ],
    },
  }
}

const mono = "'Geist Mono Variable', ui-monospace, monospace"

/** Shared axis and tooltip styling: light dashed grid, mono labels, tooltips on a panel. */
export function baseOption(t: ChartTheme): EChartsCoreOption {
  return {
    animationDuration: 300,
    textStyle: { fontFamily: "'Geist Variable', ui-sans-serif, system-ui, sans-serif", color: t.ink2 },
    grid: { left: 4, right: 12, top: 36, bottom: 4, containLabel: true },
    tooltip: {
      trigger: 'axis',
      // Tap opens the tooltip on touch screens.
      triggerOn: 'mousemove|click',
      backgroundColor: t.surface,
      borderColor: t.borderStrong,
      borderWidth: 1,
      padding: [8, 10],
      extraCssText: 'border-radius:10px;box-shadow:var(--pop-shadow);',
      textStyle: { color: t.ink, fontSize: 12, fontFamily: mono },
      axisPointer: { type: 'line', lineStyle: { color: t.ink3, width: 1, type: [3, 3] } },
    },
    legend: {
      top: 0,
      left: 0,
      icon: 'circle',
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 14,
      textStyle: { color: t.ink2, fontSize: 12 },
    },
  }
}

/** Axis styling shared by the time series: no axis lines, mono labels, dashed grid. */
export function axisStyle(t: ChartTheme) {
  return {
    axisLine: { show: false },
    axisTick: { show: false },
    axisLabel: { color: t.ink3, fontFamily: mono, fontSize: 11, hideOverlap: true, margin: 10 },
    splitLine: { lineStyle: { color: t.grid, type: [3, 4] } },
  }
}
