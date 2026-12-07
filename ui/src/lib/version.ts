import { locale } from './i18n'

/** uiVersion is the release this UI was built for, such as 0.8.0, or dev for local builds. */
export const uiVersion: string = import.meta.env.VITE_RUALENS_VERSION || 'dev'

const websiteUrl = 'https://www.rualens.app'

/** websiteLanguages are the languages the website has besides English, which it serves under /<language>. */
const websiteLanguages = ['it']

/** changelogUrl returns the website's changelog entry of a release, such as v0.8.0, in the user's language when the site has it. */
export const changelogUrl = (release: string) => {
  const lang = locale().split('-')[0]
  const prefix = websiteLanguages.includes(lang) ? `/${lang}` : ''
  return `${websiteUrl}${prefix}/changelog#v${release.replace(/^v/, '')}`
}

/** sameVersion compares versions with or without the v of tags. */
export const sameVersion = (a: string, b: string) => a.replace(/^v/, '') === b.replace(/^v/, '')
