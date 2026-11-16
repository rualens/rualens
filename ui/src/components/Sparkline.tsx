/**
 * Sparkline draws daily values between 0 and 1 as a small line in the current text color. Days without a value
 * break the line; a lone day shows as a dot.
 */
export function Sparkline({ values, label, width = 88, height = 24 }: { values: (number | null)[]; label: string; width?: number; height?: number }) {
  const step = values.length > 1 ? (width - 2) / (values.length - 1) : 0
  const y = (v: number) => 1 + (1 - v) * (height - 2)
  const runs: [number, number][][] = []
  let run: [number, number][] = []
  values.forEach((v, i) => {
    if (v === null) {
      if (run.length) runs.push(run)
      run = []
    } else run.push([1 + i * step, y(v)])
  })
  if (run.length) runs.push(run)
  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} role="img" aria-label={label} className="block overflow-visible">
      {runs.map((r) =>
        r.length === 1 ? (
          <circle key={r[0][0]} cx={r[0][0]} cy={r[0][1]} r={1.5} fill="currentColor" />
        ) : (
          <polyline
            key={r[0][0]}
            points={r.map((p) => p.join(',')).join(' ')}
            fill="none"
            stroke="currentColor"
            strokeWidth={1.5}
            strokeLinejoin="round"
            strokeLinecap="round"
          />
        ),
      )}
    </svg>
  )
}
