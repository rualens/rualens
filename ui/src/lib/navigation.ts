import { useEffect, useRef } from 'react'
import { useLocation } from 'react-router'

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
