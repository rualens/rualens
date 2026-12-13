import { useQuery } from '@tanstack/react-query'

import { api } from './api'
import { useMe } from './hooks'
import type { InstanceStatus, InstanceUpdate } from './types'
import { sameVersion, uiVersion } from './version'

/** useInstanceStatus reads the health of the instance; instance administrators only. */
export function useInstanceStatus({ enabled = true, refetchInterval = 30_000 } = {}) {
  return useQuery({
    queryKey: ['instance-status'],
    queryFn: () => api.get<InstanceStatus>('/instance/status'),
    enabled,
    refetchInterval,
  })
}

/** useInstanceUpdate reads whether a newer release exists; instance administrators only. */
export function useInstanceUpdate(enabled = true) {
  return useQuery({
    queryKey: ['instance-update'],
    queryFn: () => api.get<InstanceUpdate>('/instance/update'),
    enabled,
    staleTime: 60 * 60_000,
  })
}

/** failingSources are the enabled sources whose last fetch failed or that must be connected again. */
export const failingSources = (s: InstanceStatus) =>
  s.sources.filter((src) => src.enabled && (src.last_status === 'error' || src.needs_reconnect))

/** InstanceHealth counts what the status page flags: problems stop work, warnings ask for an update or a look. */
export interface InstanceHealth {
  problems: number
  warnings: number
}

export function instanceHealth(s?: InstanceStatus, u?: InstanceUpdate): InstanceHealth {
  const h = { problems: 0, warnings: 0 }
  if (s) {
    h.problems += Object.values(s.roles).filter((up) => !up).length
    h.problems += failingSources(s).length
    if (!s.queues) h.problems++
    if (s.queues?.some((q) => q.paused)) h.warnings++
    if (s.schema.current !== s.schema.latest) h.warnings++
    if (!sameVersion(uiVersion, s.version)) h.warnings++
  }
  // A critical or high security update is a problem; any other update a warning.
  if (u?.available) {
    if (u.severity === 'critical' || u.severity === 'high') h.problems++
    else h.warnings++
  }
  return h
}

/** useInstanceHealth gives instance administrators what needs attention, checked every five minutes. */
export function useInstanceHealth(): InstanceHealth {
  const me = useMe()
  const admin = !!me.data?.instance_admin
  const status = useInstanceStatus({ enabled: admin, refetchInterval: 5 * 60_000 })
  const update = useInstanceUpdate(admin)
  return instanceHealth(status.data, update.data)
}
