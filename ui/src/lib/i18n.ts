import i18n, { type ParseKeys } from 'i18next'
import ICU from 'i18next-icu'
import { initReactI18next } from 'react-i18next'

import en from '../locales/en.json'

/**
 * The languages the UI ships, by BCP 47 tag, each named in itself. Core lists the same tags in
 * internal/locale, which PATCH /me accepts.
 */
export const languages = [
  { code: 'en', name: 'English' },
  { code: 'it', name: 'Italiano' },
] as const

export type Language = (typeof languages)[number]['code']

/** The language the code is written in, and the fallback for keys a catalog lacks. */
export const sourceLanguage: Language = 'en'

// English ships in the bundle; other catalogs load when chosen.
const catalogs = import.meta.glob<{ default: Record<string, unknown> }>(['../locales/*.json', '!../locales/en.json'])

declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'translation'
    resources: { translation: typeof en }
  }
}

/** A key of the English catalog. */
export type MessageKey = ParseKeys

/**
 * msg marks a key that is translated later, e.g. a label in a table defined outside components;
 * the catalog check finds the keys through it.
 */
export const msg = (key: MessageKey) => key

/** matchLanguage returns the shipped language a tag names, en-GB naming en, if any. */
export function matchLanguage(tag: string | null | undefined): Language | undefined {
  const base = tag?.toLowerCase().split('-')[0]
  return languages.find((l) => l.code === base)?.code
}

// The language last applied, so the next visit starts in it before /me answers.
const storageKey = 'rualens.language'

function storedLanguage(): Language | undefined {
  try {
    return matchLanguage(localStorage.getItem(storageKey))
  } catch {
    // Storage can be unavailable (private mode, blocked site data).
    return undefined
  }
}

/** browserLanguage is the first shipped language among the browser's, else the source language. */
export const browserLanguage = (): Language =>
  navigator.languages.map(matchLanguage).find((l) => l !== undefined) ?? sourceLanguage

/** setLanguage loads the catalog of a language if needed and switches the UI to it. */
export async function setLanguage(lang: Language) {
  if (!i18n.hasResourceBundle(lang, 'translation')) {
    const load = catalogs[`../locales/${lang}.json`]
    if (load) i18n.addResourceBundle(lang, 'translation', (await load()).default)
  }
  try {
    localStorage.setItem(storageKey, lang)
  } catch {
    // The language still applies to this page view.
  }
  await i18n.changeLanguage(lang)
}

/** initI18n starts in the language of the last visit, else the browser's. */
export async function initI18n() {
  i18n.on('languageChanged', (lang) => {
    document.documentElement.lang = lang
  })
  await i18n
    .use(ICU)
    .use(initReactI18next)
    .init({
      lng: sourceLanguage,
      fallbackLng: sourceLanguage,
      resources: { en: { translation: en } },
      interpolation: { escapeValue: false },
      returnEmptyString: false,
    })
  await setLanguage(storedLanguage() ?? browserLanguage())
}

/** locale is the language formatting follows. */
export const locale = () => i18n.language || sourceLanguage

/** localized makes a value once per language, such as an Intl formatter. */
export function localized<T>(make: (lang: string) => T): () => T {
  let lang: string | undefined
  let value: T
  return () => {
    if (locale() !== lang) {
      lang = locale()
      value = make(lang)
    }
    return value
  }
}

export default i18n
