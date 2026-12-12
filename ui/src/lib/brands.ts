import type { Sender } from './types'

// Logos of known providers and services; sources and licenses are in assets/brands/ATTRIBUTION.md.
const logos = import.meta.glob<string>('../assets/brands/*.svg', { eager: true, query: '?url', import: 'default' })

/**
 * Brands with a logo, matched by catalog provider key or by reverse DNS domain. A mono logo is black only, and is
 * inverted on a dark page.
 */
const brands: { slug: string; providers?: string[]; domains: string[]; mono?: boolean }[] = [
  { slug: 'akamai', domains: ['akamai.com', 'linode.com'] },
  { slug: 'alibabacloud', domains: ['aliyun.com', 'alibaba.com'] },
  { slug: 'atlassian', domains: ['atlassian.net', 'atlassian.com'] },
  { slug: 'aws', providers: ['amazon-ses'], domains: ['amazonses.com', 'amazonaws.com'] },
  { slug: 'brevo', domains: ['brevo.com', 'sendinblue.com', 'sender-sib.com'] },
  { slug: 'cloudflare', domains: ['cloudflare.com', 'cloudflare.net'] },
  { slug: 'digitalocean', domains: ['digitalocean.com'] },
  { slug: 'dropbox', domains: ['dropbox.com'] },
  { slug: 'gandi', domains: ['gandi.net'] },
  { slug: 'github', domains: ['github.com', 'github.net'], mono: true },
  { slug: 'gitlab', domains: ['gitlab.com'] },
  { slug: 'godaddy', domains: ['godaddy.com', 'secureserver.net'], mono: true },
  { slug: 'google', providers: ['google'], domains: ['google.com', 'googlemail.com'] },
  { slug: 'google-cloud', domains: ['googleusercontent.com'] },
  { slug: 'heroku', domains: ['heroku.com'] },
  { slug: 'hetzner', domains: ['hetzner.com', 'hetzner.de', 'your-server.de'] },
  { slug: 'hubspot', providers: ['hubspot'], domains: ['hubspotemail.net', 'hubspot.com'] },
  { slug: 'ibm', domains: ['ibm.com'] },
  { slug: 'icloud', domains: ['icloud.com', 'me.com', 'apple.com'] },
  { slug: 'infomaniak', domains: ['infomaniak.ch', 'infomaniak.com'] },
  { slug: 'intercom', domains: ['intercom.io', 'intercom-mail.com'] },
  { slug: 'ionos', domains: ['ionos.com', 'ionos.de', '1and1.com', 'kundenserver.de'] },
  { slug: 'kit', domains: ['convertkit.com', 'kit.com'], mono: true },
  { slug: 'mailchimp', providers: ['mailchimp'], domains: ['mcsv.net', 'rsgsv.net', 'mandrillapp.com', 'mailchimpapp.net'] },
  { slug: 'mailgun', providers: ['mailgun'], domains: ['mailgun.net', 'mailgun.org'] },
  { slug: 'microsoft', providers: ['microsoft'], domains: ['outlook.com', 'microsoft.com', 'office365.us'] },
  { slug: 'namecheap', domains: ['namecheap.com', 'privateemail.com', 'web-hosting.com'] },
  { slug: 'netlify', domains: ['netlify.com'] },
  { slug: 'notion', domains: ['notion.so'], mono: true },
  { slug: 'ovh', domains: ['ovh.net', 'ovh.com', 'ovh.ca'] },
  { slug: 'paypal', domains: ['paypal.com'] },
  { slug: 'proton-mail', providers: ['proton'], domains: ['protonmail.ch', 'proton.ch'] },
  { slug: 'resend', domains: ['resend.com', 'resend.dev'], mono: true },
  { slug: 'salesforce', providers: ['salesforce'], domains: ['salesforce.com', 'exacttarget.com'] },
  { slug: 'scaleway', domains: ['scaleway.com', 'online.net'] },
  { slug: 'shopify', domains: ['shopify.com', 'myshopify.com'] },
  { slug: 'slack', domains: ['slack.com'] },
  { slug: 'sparkpost', providers: ['sparkpost'], domains: ['sparkpostmail.com'] },
  { slug: 'squarespace', domains: ['squarespace.com'], mono: true },
  { slug: 'stripe', domains: ['stripe.com'] },
  { slug: 'substack', domains: ['substack.com'] },
  { slug: 'twilio', providers: ['sendgrid'], domains: ['sendgrid.net', 'twilio.com'] },
  { slug: 'vultr', domains: ['vultr.com', 'vultrusercontent.com'] },
  { slug: 'wix', domains: ['wix.com'] },
  { slug: 'wordpress', domains: ['wordpress.com'] },
  { slug: 'yandex', domains: ['yandex.net', 'yandex.ru'], mono: true },
  { slug: 'zendesk', providers: ['zendesk'], domains: ['zendesk.com'] },
  { slug: 'zoho', providers: ['zoho'], domains: ['zoho.com', 'zoho.eu', 'zohomail.com'] },
  { slug: 'zoom', domains: ['zoom.us'] },
]

const byProvider = new Map(brands.flatMap((b) => (b.providers ?? []).map((p) => [p, b.slug])))
const byDomain = new Map(brands.flatMap((b) => b.domains.map((d) => [d, b.slug])))
const mono = new Set(brands.filter((b) => b.mono).map((b) => b.slug))

/** domainBrand finds the brand of a host name or of one of its parent domains. */
function domainBrand(host: string): string | undefined {
  const labels = host.toLowerCase().replace(/\.$/, '').split('.')
  for (let i = 0; i < labels.length - 1; i++) {
    const slug = byDomain.get(labels.slice(i).join('.'))
    if (slug) return slug
  }
}

/** serviceLogo returns the URL of the logo of a mailbox provider or chat service RuaLens connects to. */
export const serviceLogo = (slug: 'gmail' | 'microsoft' | 'slack' | 'microsoft-teams' | 'discord') => logos[`../assets/brands/${slug}.svg`]

/** brandLogo returns the URL of a sender's logo, if it is a known brand, and whether the logo is black only. */
export function brandLogo(s: Pick<Sender, 'kind' | 'key' | 'provider'>): { url: string; mono: boolean } | undefined {
  const slug = (s.provider && byProvider.get(s.provider)) || (s.kind === 'domain' ? domainBrand(s.key) : undefined)
  return slug ? { url: logos[`../assets/brands/${slug}.svg`], mono: mono.has(slug) } : undefined
}
