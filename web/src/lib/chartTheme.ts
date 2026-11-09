import type { EChartsCoreOption } from 'echarts/core'
import { useEffect, useState } from 'react'

/** Chart colors resolved from the CSS tokens of the current color scheme. */
export interface ChartTheme {
  surface: string
  ink: string
  ink2: string
  ink3: string
  grid: string
  border: string
  series: [string, string, string]
}

function readTheme(): ChartTheme {
  const s = getComputedStyle(document.documentElement)
  const v = (name: string) => s.getPropertyValue(name).trim()
  return {
    surface: v('--surface'),
    ink: v('--ink'),
    ink2: v('--ink-2'),
    ink3: v('--ink-3'),
    grid: v('--grid'),
    border: v('--border'),
    series: [v('--series-1'), v('--series-2'), v('--series-3')],
  }
}

/** useChartTheme re-reads the tokens when the color scheme changes. */
export function useChartTheme(): ChartTheme {
  const [theme, setTheme] = useState(readTheme)
  useEffect(() => {
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const update = () => setTheme(readTheme())
    mq.addEventListener('change', update)
    return () => mq.removeEventListener('change', update)
  }, [])
  return theme
}

/** Shared axis and tooltip styling: recessive grid, text in ink tokens. */
export function baseOption(t: ChartTheme): EChartsCoreOption {
  return {
    animationDuration: 300,
    textStyle: { fontFamily: 'inherit', color: t.ink2 },
    grid: { left: 8, right: 16, top: 36, bottom: 8, containLabel: true },
    tooltip: {
      trigger: 'axis',
      backgroundColor: t.surface,
      borderColor: t.border,
      textStyle: { color: t.ink, fontSize: 12 },
      axisPointer: { type: 'line', lineStyle: { color: t.ink3, width: 1 } },
    },
    legend: {
      top: 0,
      left: 0,
      icon: 'roundRect',
      itemWidth: 10,
      itemHeight: 10,
      textStyle: { color: t.ink2, fontSize: 12 },
    },
  }
}
