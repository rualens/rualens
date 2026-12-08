import { CheckIcon, ShieldCheckIcon, XMarkIcon } from "@heroicons/react/20/solid";

// Daily volumes of a made-up domain, passing and failing DMARC.
const days = [
  [62, 4],
  [70, 3],
  [66, 5],
  [74, 2],
  [58, 6],
  [80, 2],
  [77, 3],
  [84, 1],
  [79, 2],
  [88, 1],
  [83, 2],
  [91, 1],
  [86, 1],
  [94, 1],
];

const sources: { name: number; spf: boolean; dkim: boolean }[] = [
  { name: 132, spf: true, dkim: true },
  { name: 96, spf: true, dkim: true },
  { name: 118, spf: false, dkim: false },
];

function Result({ label, pass }: { label: string; pass: boolean }) {
  const Icon = pass ? CheckIcon : XMarkIcon;
  return (
    <span
      className={`inline-flex h-5.5 items-center gap-1 rounded-full px-2 text-[11px] font-medium ${
        pass ? "bg-good-soft text-good-ink" : "bg-critical-soft text-critical-ink"
      }`}
    >
      <Icon className="size-3.5" />
      {label}
    </span>
  );
}

/** ReportPreview is a decorative sketch of the RuaLens dashboard: DMARC results by day and by sending source. */
export function ReportPreview() {
  const max = Math.max(...days.map(([p, f]) => p + f));
  return (
    <div aria-hidden className="pointer-events-none relative mt-auto translate-y-8 pt-12 select-none">
      <div className="bg-surface rounded-lg p-6 shadow-[0_12px_32px_-8px_rgb(17_17_16/0.18),0_2px_6px_rgb(17_17_16/0.06)]">
        <div className="flex items-baseline gap-3">
          <span className="text-ink-2 text-xs font-medium">DMARC</span>
          <span className="text-ink text-[28px] leading-none font-semibold tracking-[-0.02em] tabular-nums">98.6%</span>
        </div>
        <div className="mt-5 flex h-28 items-end gap-1.5">
          {days.map(([pass, fail], i) => (
            <div
              key={i}
              className="flex flex-1 flex-col justify-end gap-px"
              style={{ height: `${((pass + fail) / max) * 100}%` }}
            >
              <div className="bg-critical rounded-t-[3px]" style={{ flexGrow: fail }} />
              <div className="bg-good rounded-b-[3px]" style={{ flexGrow: pass }} />
            </div>
          ))}
        </div>
        <div className="divide-line border-line mt-5 divide-y border-t">
          {sources.map((s, i) => (
            <div key={i} className="flex items-center gap-3 py-3">
              <span className={`size-2 rounded-full ${i === 0 ? "bg-series-1" : i === 1 ? "bg-series-3" : "bg-series-2"}`} />
              <span className="bg-surface-2 h-2 rounded-full" style={{ width: s.name }} />
              <span className="ml-auto flex gap-1.5">
                <Result label="SPF" pass={s.spf} />
                <Result label="DKIM" pass={s.dkim} />
              </span>
            </div>
          ))}
        </div>
      </div>
      <div className="bg-surface absolute top-0 left-10 flex items-center gap-2 rounded-md px-3 py-2 shadow-[0_12px_32px_-8px_rgb(17_17_16/0.18),0_2px_6px_rgb(17_17_16/0.06)]">
        <ShieldCheckIcon className="text-good size-4" />
        <span className="text-ink font-mono text-xs">p=reject</span>
      </div>
    </div>
  );
}
