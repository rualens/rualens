import { createContext, use } from 'react'

/** ConfirmOptions describe one confirmation: what it asks, and the action that runs once confirmed. */
export type ConfirmOptions = {
  title: string
  message: string
  confirmLabel: string
  /** danger for deletions, revocations and resets; primary for the rest. */
  tone?: 'danger' | 'primary'
  /**
   * action runs when the user confirms. The dialog shows progress while its promise is pending,
   * closes when it resolves and shows the error when it rejects.
   */
  action: () => unknown
}

export const ConfirmContext = createContext<((options: ConfirmOptions) => void) | null>(null)

/** useConfirm returns a function that asks for a confirmation in the app's own dialog. */
export function useConfirm() {
  const ask = use(ConfirmContext)
  if (!ask) throw new Error('useConfirm needs a ConfirmProvider')
  return ask
}
