# Translations

The UI is written in English, which is the source language. Its text lives in translation catalogs under `ui/src/locales/<lang>.json`, one per language, named by BCP 47 tag (`en`, `it`, `pt-BR`…).

## How it works

- `ui/src/lib/i18n.ts` sets up [i18next](https://www.i18next.com/) with the [ICU plugin](https://github.com/i18next/i18next-icu). English ships in the bundle; other catalogs load when a user picks the language.
- The language is the one the user chose in the user menu, saved with `PATCH /api/v1/me`. Without a choice it is the first of the browser's languages that RuaLens ships, else English.
- Numbers, dates, percentages and relative times are formatted for the language by `ui/src/lib/format.ts`, and `<html lang>` follows it.
- Components read text with `useTranslation()`: `t('nav.dashboard')`. Text defined outside components, such as the labels of a table of options, holds the key wrapped in `msg('…')` and is translated where it is shown. TypeScript rejects a key that is not in the English catalog.

## Writing messages

Messages use [ICU MessageFormat](https://formatjs.github.io/docs/core-concepts/icu-syntax):

```json
{
  "orgSwitcher": {
    "domains": "{count, plural, one {# domain} other {# domains}}",
    "label": "Organization: {name}"
  }
}
```

- Put every value in a placeholder instead of joining strings, so translators can move it.
- Use plurals for counts; each language lists the plural categories it needs (`one`, `few`, `many`, `other`…).
- Numbers passed as placeholders are formatted for the language. Format dates before passing them, with the helpers of `lib/format.ts`.
- Keys are grouped by where they appear (`nav`, `filters`, `pagination`…) and sorted alphabetically.
- Use typographic apostrophes (’): a straight one can start a quoted section in ICU.
- Do not write `<` in a message: ICU reads `<name>` as a tag. Pass text such as `_smtp._tls.<domain>` as a placeholder.

## Messages from the API

Text the API generates, such as DNS findings, rollout blockers and sender explanations, comes with a stable `code` and the `params` that fill it, next to the English `message`. The UI translates it from the code, with the params as placeholders, and shows the English message when the catalog has no text for the code (for example results stored before the code existed). In core, the English texts live next to the code that produces them, e.g. `core/internal/dnscheck/texts.go`.

## Adding a language

1. Copy `ui/src/locales/en.json` to `ui/src/locales/<lang>.json` and translate the values. Keep the keys and the placeholders as they are.
2. Add the language to `languages` in `ui/src/lib/i18n.ts`, with its name in that language.
3. Add the tag to `Supported` in `core/internal/locale/locale.go`, so `PATCH /me` accepts it.
4. Run `pnpm i18n:check` in `ui/`.

## Checks

`pnpm i18n:check` runs in CI. It fails when the code uses a key missing from the English catalog, when a message is not valid ICU, or when a source file shows English text outside the catalog (end a line with `// i18n-ignore` for text that is not language, such as a DNS record), and warns about keys a catalog lacks or has in excess, and English keys no code uses. A language can ship before every key is translated: missing keys fall back to English.
