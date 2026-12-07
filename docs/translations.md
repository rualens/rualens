# Translations

The UI and the emails are written in English, which is the source language. Their text lives in translation catalogs, one per language, named by BCP 47 tag (`en`, `it`, `pt-BR`…): `ui/src/locales/<lang>.json` for the UI and `core/internal/notify/locales/<lang>.json` for the emails.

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

## Emails

Notification emails take their text from `core/internal/notify/locales/<lang>.json`, embedded in the binary. The templates in `core/internal/notify/templates` hold only markup and call `{{$.T "key" "name" value}}`.

- Messages name their values in braces, `"Opened at {time}."`, without the rest of ICU. A message that depends on a number is an object of plural forms chosen by its `count` value, with the categories the language needs:

  ```json
  "failingMessages": { "one": "{count} message", "other": "{count} messages" }
  ```

- Numbers are formatted for the language. Dates use `format.date`, `format.dateTime` and the month names under `format.month`, so a language sets their order and words.
- A key missing from a language falls back to English.
- Alert summaries in emails and digests are built from each alert's details in the email's language, by `alerts.LocalSummary`. Webhook payloads stay in English.

Each email has a language:

- an invitation is written in the inviter's language;
- alerts and the weekly digest are written in the language of their email channel, set in the channel's settings;
- otherwise, emails use the default language of the instance settings (`RUALENS_DEFAULT_LOCALE` when set).

## Glossary

Protocol names, DNS tags and their values stay in English in every language: DMARC, DMARCbis, SPF, DKIM, BIMI, MTA-STS, TLS-RPT, DANE, rua, ruf, p=none, p=quarantine, p=reject, pct, include, all, permerror, temperror, pass and fail. Labels and actions around them are translated.

| English | Italiano | Notes |
| --- | --- | --- |
| aggregate report | report aggregato | |
| failure report | report di errore | the forensic (ruf) reports |
| alert | avviso | |
| alert rule | regola di avviso | |
| weekly digest | riepilogo settimanale | |
| notification channel | canale di notifica | |
| approve / approved sender | approva / mittente approvato | |
| sender | mittente | the server or service that sends mail |
| receiver | destinatario | the mailbox provider that sends reports |
| reporter | segnalatore | the organization named in a report |
| source | sorgente | a mailbox RuaLens reads reports from |
| mailbox | casella | |
| pass / fail (DMARC) | supera / non supera; conforme / non conforme | |
| pass rate | tasso di superamento | |
| alignment, aligned | allineamento, allineato | |
| finding | rilievo | a result of the DNS checks |
| policy rollout | rollout della policy | |
| forwarding | inoltro | |
| spoofing | spoofing | |
| unverified | non verificato | |
| redaction, redact | oscuramento, oscura | |
| data retention | conservazione dei dati | |
| audit log | registro attività | |
| owner / admin / viewer | proprietario / amministratore / visualizzatore | |
| organization | organizzazione | |
| envelope from | mittente envelope | |
| DNS lookup | interrogazione DNS | |
| override | eccezione | a receiver's local policy override |

## Adding a language

1. Copy `ui/src/locales/en.json` to `ui/src/locales/<lang>.json` and translate the values. Keep the keys and the placeholders as they are.
2. Add the language to `languages` in `ui/src/lib/i18n.ts`, with its name in that language.
3. Add the tag to `Supported` in `core/internal/locale/locale.go`, so `PATCH /me` and email channels accept it.
4. Copy `core/internal/notify/locales/en.json` to `core/internal/notify/locales/<lang>.json` and translate it. Until then, emails in the language are written in English.
5. Run `pnpm i18n:check` in `ui/` and `go test ./internal/notify` in `core/`.

## Checks

`pnpm i18n:check` runs in CI. It fails when the code uses a key missing from the English catalog, when a message is not valid ICU, or when a source file shows English text outside the catalog (end a line with `// i18n-ignore` for text that is not language, such as a DNS record), and warns about keys a catalog lacks or has in excess, and English keys no code uses. A language can ship before every key is translated: missing keys fall back to English.
