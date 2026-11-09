import clsx from 'clsx'
import { CornerDownLeft, Globe, Search as SearchIcon, ScrollText, type LucideIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { useNavigate } from 'react-router'

import { useDomains, useOrg } from '../lib/hooks'
import { nav, orgPath } from '../lib/nav'

interface Result {
  id: string
  group: string
  label: string
  hint?: string
  icon: LucideIcon
  to: string
}

const isMac = /Mac|iPhone|iPad/.test(navigator.userAgent)

/** Search is the topbar search box: a trigger that opens a palette over pages, domains and reporters. */
export function Search() {
  const { orgId, canAdmin } = useOrg()
  const domains = useDomains()
  const navigate = useNavigate()
  const dialog = useRef<HTMLDialogElement>(null)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)

  const open = () => {
    setQuery('')
    setActive(0)
    dialog.current?.showModal()
  }
  const close = () => dialog.current?.close()

  // Cmd/Ctrl+K anywhere, or "/" outside text fields.
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest('input, textarea, select, [contenteditable]')
      if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) {
        e.preventDefault()
        if (!dialog.current?.open) open()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  const results = useMemo(() => {
    const q = query.trim().toLowerCase()
    const match = (s: string) => s.toLowerCase().includes(q)
    const out: Result[] = []
    for (const n of nav) {
      if ((n.admin && !canAdmin) || !match(n.label)) continue
      out.push({ id: `page-${n.to}`, group: 'Pages', label: n.label, icon: n.icon, to: orgPath(orgId, n.to) })
    }
    const ds = (domains.data ?? []).filter((d) => match(d.name))
    for (const d of ds.slice(0, q ? 20 : 5)) {
      out.push({ id: `domain-${d.id}`, group: 'Domains', label: d.name, hint: 'Dashboard', icon: Globe, to: `${orgPath(orgId, '')}?domain=${d.id}` })
    }
    if (q) {
      out.push({
        id: 'reporter',
        group: 'Reports',
        label: `Reports from “${query.trim()}”`,
        hint: 'Reporter',
        icon: ScrollText,
        to: `${orgPath(orgId, 'reports')}?reporter=${encodeURIComponent(query.trim())}`,
      })
    }
    return out
  }, [query, domains.data, orgId, canAdmin])

  const go = (r: Result | undefined) => {
    if (!r) return
    close()
    navigate(r.to)
  }

  const onInputKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const step = e.key === 'ArrowDown' ? 1 : -1
      setActive((a) => (a + step + results.length) % Math.max(results.length, 1))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      go(results[active])
    }
  }

  return (
    <>
      <button
        type="button"
        onClick={open}
        aria-label="Search"
        className={clsx(
          'flex h-9 items-center gap-2 rounded-md text-sm text-ink-3 hover:text-ink-2',
          'focus-visible:outline-2 focus-visible:outline-accent',
          'w-9 justify-center md:w-full md:justify-start md:border md:border-line md:bg-surface-2 md:px-3',
        )}
      >
        <SearchIcon className="size-4 shrink-0" aria-hidden />
        <span className="hidden flex-1 text-left md:block">Search pages, domains, reporters…</span>
        <kbd className="hidden rounded border border-line bg-surface px-1.5 font-sans text-[11px] text-ink-3 md:block">
          {isMac ? '⌘K' : 'Ctrl K'}
        </kbd>
      </button>

      <dialog
        ref={dialog}
        aria-label="Search"
        onClick={(e) => e.target === dialog.current && close()}
        className="mx-auto mt-[12vh] w-[calc(100%-2rem)] max-w-xl rounded-lg border border-line bg-surface p-0 text-ink shadow-xl backdrop:bg-black/40"
      >
        <div className="flex items-center gap-2 border-b border-line px-3">
          <SearchIcon className="size-4 shrink-0 text-ink-3" aria-hidden />
          <input
            autoFocus
            role="combobox"
            aria-expanded
            aria-controls="search-results"
            aria-activedescendant={results[active] ? `search-${results[active].id}` : undefined}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setActive(0)
            }}
            onKeyDown={onInputKey}
            placeholder="Search pages, domains, reporters…"
            className="h-12 flex-1 bg-transparent text-sm text-ink placeholder:text-ink-3 focus:outline-none"
          />
          <kbd className="rounded border border-line px-1.5 text-[11px] text-ink-3">Esc</kbd>
        </div>
        <ul id="search-results" role="listbox" className="max-h-[60vh] overflow-y-auto py-1">
          {results.length === 0 && <li className="px-4 py-6 text-center text-sm text-ink-3">No results</li>}
          {results.map((r, i) => (
            <li key={r.id} role="presentation">
              {(i === 0 || results[i - 1].group !== r.group) && (
                <p className="px-4 pt-2 pb-1 text-xs font-medium text-ink-3">{r.group}</p>
              )}
              <div
                id={`search-${r.id}`}
                role="option"
                aria-selected={i === active}
                onPointerMove={() => setActive(i)}
                onClick={() => go(r)}
                className={clsx(
                  'mx-1 flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-sm',
                  i === active ? 'bg-surface-2 text-ink' : 'text-ink-2',
                )}
              >
                <r.icon className="size-4 shrink-0 text-ink-3" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{r.label}</span>
                {r.hint && <span className="text-xs text-ink-3">{r.hint}</span>}
                {i === active && <CornerDownLeft className="size-3.5 text-ink-3" aria-hidden />}
              </div>
            </li>
          ))}
        </ul>
      </dialog>
    </>
  )
}
