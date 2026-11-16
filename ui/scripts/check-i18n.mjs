// Checks the translation catalogs in src/locales:
// - every key the code uses is in the English catalog (error);
// - every message is valid ICU MessageFormat (error);
// - other catalogs miss no English key and add none (warning), and English has no unused key (warning).
// Keys are found in t('…'), tr('…'), i18n.t('…'), msg('…') and i18nKey="…".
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
const keyPattern = /\b(?:t|tr|i18n\.t|msg)\(\s*['"]([\w.]+)['"]|i18nKey=["']([\w.]+)["']/g
for (const file of files(src)) {
  for (const m of readFileSync(file, 'utf8').matchAll(keyPattern)) {
    const key = m[1] ?? m[2]
    if (!used.has(key)) used.set(key, file)
  }
}
for (const [key, file] of used) {
  if (!en.has(key)) report('error', `"${key}" is used but missing from the English catalog`, file)
}
for (const key of en.keys()) {
  if (!used.has(key)) report('warning', `"${key}" is in the English catalog but not used`)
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

console.log(errors ? `${errors} error(s) in the translation catalogs` : `Translation catalogs OK: ${en.size} keys`)
process.exit(errors ? 1 : 0)
