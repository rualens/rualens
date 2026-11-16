import { useQuery } from '@tanstack/react-query'
import { Command } from 'cmdk'
import { Dialog as DialogPrimitive } from 'radix-ui'
import { CornerDownLeft, Globe, Inbox, Monitor, Moon, Plus, ScrollText, Search, Send, Sun, Upload, type LucideIcon } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'

import { api, qs } from '../lib/api'
import { useConfig, useDomains, useFilters, useOrg } from '../lib/hooks'
import { nav, orgPath } from '../lib/nav'
import { useOnNavigate } from '../lib/navigation'
import { onOpenSearch } from '../lib/search'
import { sourceKindLabels } from '../lib/sources'
import { setThemePref } from '../lib/theme'
import type { Sender, Source } from '../lib/types'

// Matches whole substrings rather than scattered letters, ranking matches at the start of a word first.
function filter(value: string, search: string, keywords?: string[]) {
  const q = search.trim().toLowerCase()
  if (!q) return 1
  const v = `${value} ${keywords?.join(' ') ?? ''}`.toLowerCase()
  const i = v.indexOf(q)
  if (i < 0) return 0
  return i === 0 ? 1 : /[\s.@/:·-]/.test(v[i - 1]) ? 0.8 : 0.5
}

const typing = (t: EventTarget | null) => t instanceof HTMLElement && !!t.closest('input, textarea, select, [contenteditable]')

/**
 * CommandPalette searches pages, domains and senders and runs actions (import reports, add a domain or
 * a source, switch theme). It opens with Cmd/Ctrl+K, the sidebar search and openSearch(); "/" focuses
 * the page's own search field when there is one, and opens the palette otherwise.
 */
export function CommandPalette() {
  const { orgId, base, canAdmin } = useOrg()
  const kinds = useConfig().features.source_kinds as Source['kind'][]
  const f = useFilters()
  const domains = useDomains()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const q = qs(f.query)
  const senders = useQuery({
    queryKey: ['senders', orgId, q],
    queryFn: () => api.get<Sender[]>(`${base}/senders${q}`),
    enabled: open,
  })
  useOnNavigate(() => setOpen(false))

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'k' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        setOpen((o) => !o)
        return
      }
      // Compare the produced character, so "/" works on every keyboard layout.
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || typing(e.target)) return
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return
      e.preventDefault()
      const search = [...document.querySelectorAll<HTMLInputElement>('main input[type="search"]')].find((i) => i.offsetParent !== null)
      if (search) search.focus()
      else setOpen(true)
    }
    document.addEventListener('keydown', onKey)
    const off = onOpenSearch(() => setOpen(true))
    return () => {
      document.removeEventListener('keydown', onKey)
      off()
    }
  }, [])

  const run = (fn: () => void) => () => {
    setOpen(false)
    fn()
  }
  const go = (to: string) => run(() => void navigate(to))
  const withParam = (to: string, k: string, v: string) => `${to}${to.includes('?') ? '&' : '?'}${k}=${encodeURIComponent(v)}`

  return (
    <DialogPrimitive.Root
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) setQuery('')
      }}
    >
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="sheet-overlay fixed inset-0 z-50 bg-(--scrim)" />
        <DialogPrimitive.Content
          aria-describedby={undefined}
          className="fixed top-[12vh] left-1/2 z-50 w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 overflow-hidden rounded-lg bg-surface text-ink shadow-pop outline-none max-sm:top-3"
        >
          <DialogPrimitive.Title className="sr-only">Search and commands</DialogPrimitive.Title>
          <Command loop filter={filter} className="flex max-h-[min(70vh,560px)] flex-col">
            <div className="flex items-center gap-2 border-b border-line px-4">
              <Search className="size-4 shrink-0 text-ink-3" aria-hidden />
              <Command.Input
                value={query}
                onValueChange={setQuery}
                placeholder="Search pages, domains, senders or actions…"
                className="h-12 min-w-0 flex-1 bg-transparent text-[15px] text-ink placeholder:text-ink-3 focus:outline-none"
              />
              <kbd className="rounded border border-line-strong px-1.5 font-mono text-[11px] text-ink-3 max-sm:hidden">Esc</kbd>
            </div>
            <Command.List className="min-h-0 flex-1 overflow-y-auto p-1.5 [&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-xs [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-ink-3">
              <Command.Empty className="px-4 py-8 text-center text-sm text-ink-3">No results</Command.Empty>
              <Command.Group heading="Pages">
                {nav
                  .filter((n) => (!n.admin || canAdmin))
                  .map((n) => (
                    <Item key={n.label} icon={n.icon} value={n.label} onSelect={go(orgPath(orgId, n.to))}>
                      {n.label}
                    </Item>
                  ))}
              </Command.Group>
              {canAdmin && (
                <Command.Group heading="Actions">
                  <Item icon={Upload} value="Import reports" keywords={['upload', 'files']} onSelect={go(withParam(orgPath(orgId, 'reports'), 'import', '1'))}>
                    Import reports
                  </Item>
                  <Item icon={Plus} value="Add domain" onSelect={go(withParam(orgPath(orgId, 'domains'), 'add', '1'))}>
                    Add domain
                  </Item>
                  {kinds.map((k) => (
                    <Item key={k} icon={Inbox} value={`Add source: ${sourceKindLabels[k]}`} onSelect={go(withParam(orgPath(orgId, 'sources'), 'add', k))}>
                      Add source: {sourceKindLabels[k]}
                    </Item>
                  ))}
                </Command.Group>
              )}
              <Command.Group heading="Theme">
                <Item icon={Sun} value="Light theme" onSelect={run(() => setThemePref('light'))}>
                  Light theme
                </Item>
                <Item icon={Moon} value="Dark theme" onSelect={run(() => setThemePref('dark'))}>
                  Dark theme
                </Item>
                <Item icon={Monitor} value="System theme" onSelect={run(() => setThemePref('system'))}>
                  System theme
                </Item>
              </Command.Group>
              {!!domains.data?.length && (
                <Command.Group heading="Domains">
                  {domains.data.map((d) => (
                    <Item key={d.id} icon={Globe} value={d.name} keywords={['domain']} onSelect={go(orgPath(orgId, `domains/${d.id}`))}>
                      {d.name}
                    </Item>
                  ))}
                </Command.Group>
              )}
              {query.trim() && !!senders.data?.length && (
                <Command.Group heading="Senders">
                  {senders.data.slice(0, 200).map((s) => (
                    <Item key={s.key} icon={Send} value={`${s.name} · ${s.key}`} onSelect={go(withParam(orgPath(orgId, 'senders'), 'q', s.name))}>
                      {s.name}
                    </Item>
                  ))}
                </Command.Group>
              )}
              {query.trim() && (
                <Command.Group heading="Reports" forceMount>
                  <Item
                    icon={ScrollText}
                    value={`Reports from ${query}`}
                    forceMount
                    onSelect={go(withParam(orgPath(orgId, 'reports'), 'reporter', query.trim()))}
                  >
                    Reports from “{query.trim()}”
                  </Item>
                </Command.Group>
              )}
            </Command.List>
          </Command>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}

function Item({
  icon: Icon,
  value,
  keywords,
  onSelect,
  forceMount,
  children,
}: {
  icon: LucideIcon
  value: string
  keywords?: string[]
  onSelect: () => void
  forceMount?: boolean
  children: ReactNode
}) {
  return (
    <Command.Item
      value={value}
      keywords={keywords}
      onSelect={onSelect}
      forceMount={forceMount}
      className="group flex h-9.5 cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-sm text-ink-2 data-[selected=true]:bg-surface-2 data-[selected=true]:text-ink pointer-coarse:h-11"
    >
      <Icon className="size-4 shrink-0 text-ink-3" aria-hidden />
      <span className="min-w-0 flex-1 truncate">{children}</span>
      <CornerDownLeft className="size-3.5 text-ink-3 opacity-0 group-data-[selected=true]:opacity-100" aria-hidden />
    </Command.Item>
  )
}
