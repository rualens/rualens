// Checks the translation catalogs in src/locales:
// - every key the code uses is in the English catalog (error);
// - every message is valid ICU MessageFormat (error);
// - other catalogs miss no English key and add none (warning), and English has no unused key (warning);
// - the translated files show no English literal (error): JSX text, visible attributes and sentences in
//   strings. A line ending with `// i18n-ignore` is skipped, for text that is not language, like a DNS record.
// Keys are found in t('…'), tr('…'), i18n.t('…'), msg('…') and i18nKey="…"; t(`group.${code}`) uses every key of
// the group, for texts picked by a code from the API.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { IntlMessageFormat } from 'intl-messageformat'

const root = new URL('..', import.meta.url).pathname
const src = join(root, 'src')
const locales = join(src, 'locales')
const ci = !!process.env.GITHUB_ACTIONS
let errors = 0
const report = (level, message, file) => {
  if (level === 'error') errors++
  if (ci) console.log(`::${level}${file ? ` file=${relative(join(root, '..'), file)}` : ''}::${message}`)
  else console.log(`${level}: ${message}${file ? ` (${relative(root, file)})` : ''}`)
}

const flatten = (obj, prefix = '') =>
  Object.entries(obj).flatMap(([k, v]) => (typeof v === 'object' && v !== null ? flatten(v, `${prefix}${k}.`) : [[`${prefix}${k}`, v]]))

const catalog = (lang) => new Map(flatten(JSON.parse(readFileSync(join(locales, `${lang}.json`), 'utf8'))))

const files = (dir) =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    return statSync(p).isDirectory() ? files(p) : /\.(ts|tsx)$/.test(f) ? [p] : []
  })

const en = catalog('en')
const used = new Map()
const groups = new Set()
const groupPattern = /\b(?:t|tr|i18n\.t|i18n\.exists)\(\s*`([\w.]+)\.\$\{/g
const keyPattern = /\b(?:t|tr|i18n\.t|msg)\(\s*['"]([\w.]+)['"]|i18nKey=["']([\w.]+)["']/g
for (const file of files(src)) {
  for (const m of readFileSync(file, 'utf8').matchAll(keyPattern)) {
    const key = m[1] ?? m[2]
    if (!used.has(key)) used.set(key, file)
  }
  for (const m of readFileSync(file, 'utf8').matchAll(groupPattern)) groups.add(m[1])
  // Keys picked by a condition, as in t(ok ? 'a.ok' : 'a.failed').
  for (const m of readFileSync(file, 'utf8').matchAll(/'([\w]+(?:\.[\w]+)+)'/g)) {
    if (en.has(m[1]) && !used.has(m[1])) used.set(m[1], file)
  }
}
for (const [key, file] of used) {
  if (!en.has(key)) report('error', `"${key}" is used but missing from the English catalog`, file)
}
for (const key of en.keys()) {
  if (!used.has(key) && ![...groups].some((g) => key.startsWith(`${g}.`))) report('warning', `"${key}" is in the English catalog but not used`)
}

for (const lang of readdirSync(locales).filter((f) => f.endsWith('.json')).map((f) => f.slice(0, -5))) {
  const messages = catalog(lang)
  const file = join(locales, `${lang}.json`)
  for (const [key, value] of messages) {
    try {
      new IntlMessageFormat(String(value), lang)
    } catch (err) {
      report('error', `${lang}: "${key}" is not valid ICU MessageFormat: ${err.message}`, file)
    }
  }
  if (lang === 'en') continue
  for (const key of en.keys()) if (!messages.has(key)) report('warning', `${lang}: "${key}" is not translated`, file)
  for (const key of messages.keys()) if (!en.has(key)) report('warning', `${lang}: "${key}" is not in the English catalog`, file)
}

// The files moved to the catalog, checked for English literals. Grows until it covers src.
const translated = [
  'App.tsx',
  'components/CommandPalette.tsx',
  'components/CopyButton.tsx',
  'components/DNSCards.tsx',
  'components/DataTable.tsx',
  'components/FailureBreakdown.tsx',
  'components/Filters.tsx',
  'components/Findings.tsx',
  'components/Layout.tsx',
  'components/PolicyTag.tsx',
  'components/RatesPanel.tsx',
  'components/RawModal.tsx',
  'components/RolloutCard.tsx',
  'components/SPFTree.tsx',
  'components/SenderStatus.tsx',
  'components/Sidebar.tsx',
  'components/StatsCharts.tsx',
  'components/TLSCard.tsx',
  'components/TopSenders.tsx',
  'components/ui/dialog.tsx',
  'components/ui/index.tsx',
  'components/ui/sheet.tsx',
  'lib/alerts.ts',
  'lib/attention.ts',
  'lib/domains.ts',
  'lib/errors.ts',
  'lib/export.ts',
  'lib/failures.ts',
  'lib/filters.ts',
  'lib/forensic.ts',
  'lib/format.ts',
  'lib/nav.ts',
  'lib/rates.ts',
  'lib/roles.ts',
  'lib/senders.ts',
  'lib/sources.ts',
  'lib/tls.ts',
  'main.tsx',
  'pages/Alerts.tsx',
  'pages/Dashboard.tsx',
  'pages/DomainDetail.tsx',
  'pages/Domains.tsx',
  'pages/Forensic.tsx',
  'pages/ForensicDetail.tsx',
  'pages/ReportDetail.tsx',
  'pages/Reports.tsx',
  'pages/Senders.tsx',
  'pages/Sources.tsx',
  'pages/TLS.tsx',
  'pages/TLSReportDetail.tsx',
]
const literals = [
  // Text between JSX tags, on one line or alone on its line. Words followed by a closing tag, or
  // phrases followed by any tag, so generics such as api.get<T> are not text.
  />\s*([A-Za-z][^<>{}=;]*?)\s*<\//g,
  />\s*((?!new |await |return )[A-Za-z][^<>{}=;()]* [^<>{}=;()]*)\s*<[a-zA-Z]/g,
  /^\s+([A-Z][a-z]+(?:[ ,][A-Za-z…'’.]+)*[.…:?!]?)$/gm,
  /\/>\s*([A-Za-z][^<>{}=;]*[A-Za-z.…:?!])\s*$/g,
  // Visible attributes with literal text.
  /\b(?:title|label|placeholder|aria-label|description|heading|alt|hint|caption)=["']([^"']*[A-Za-z]{2,}[^"']*)["']/g,
  // Visible properties of objects, such as column headers and option labels.
  /\b(?:header|label|title|description|text|help|caption|heading|placeholder|message):\s*['"`]([^'"`]*[A-Za-z]{2,}[^'"`]*)['"`]/g,
  // Sentences in strings: a capital, a word and a space.
  /['"`]([A-Z][a-z]+ [a-z][^'"`]*)['"`]/g,
]
for (const name of translated) {
  const file = join(src, name)
  const lines = readFileSync(file, 'utf8').split('\n')
  lines.forEach((line, i) => {
    const code = line
      .replace(/\/\/.*$/, '')
      .replace(/^\s*(\*|\/\*).*$/, '')
      .replace(/className=(\{`[^`]*`\}|"[^"]*")/g, '')
    if (line.trimEnd().endsWith('// i18n-ignore') || /^\s*import\b/.test(line)) return
    for (const re of literals) {
      for (const m of code.matchAll(re)) {
        // Templates made only of placeholders and punctuation are not text.
        if (!/[A-Za-z]{2,}/.test(m[1].replace(/\$\{[^}]*\}/g, ''))) continue
        report('error', `English literal on line ${i + 1}: ${m[1].trim()}`, file)
      }
    }
  })
}

console.log(errors ? `${errors} error(s) in the translation catalogs` : `Translation catalogs OK: ${en.size} keys`)
process.exit(errors ? 1 : 0)
