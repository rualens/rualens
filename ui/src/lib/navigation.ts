import { useEffect, useRef } from 'react'
import { useLocation, useSearchParams } from 'react-router'

/** useOnNavigate calls cb after every navigation, including the browser back button, but not on mount. */
export function useOnNavigate(cb: () => void) {
  const { key } = useLocation()
  const last = useRef(key)
  const latest = useRef(cb)
  useEffect(() => {
    latest.current = cb
  })
  useEffect(() => {
    if (key === last.current) return
    last.current = key
    latest.current()
  }, [key])
}

/**
 * useDialogParam ties a dialog to a URL parameter, so the back button closes it and a link can open it.
 * open() pushes the parameter, close() removes it.
 */
export function useDialogParam(name: string) {
  const [params, setParams] = useSearchParams()
  const value = params.get(name)
  const open = (v = '1') =>
    setParams((p) => {
      p.set(name, v)
      return p
    })
  const close = () =>
    setParams(
      (p) => {
        p.delete(name)
        return p
      },
      { replace: true },
    )
  return { value, isOpen: value !== null, open, close }
}
