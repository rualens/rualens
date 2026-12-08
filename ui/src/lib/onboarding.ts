import { fmtList } from './format'
import i18n, { msg, type MessageKey } from './i18n'
import type { OnboardingProblem, OnboardingStep, OnboardingStepName } from './types'

const stepLabels: Record<OnboardingStepName, MessageKey> = {
  dmarc_record: msg('onboarding.step.dmarc_record'),
  report_address: msg('onboarding.step.report_address'),
  authorization: msg('onboarding.step.authorization'),
  source: msg('onboarding.step.source'),
  first_report: msg('onboarding.step.first_report'),
}

/** onboardingStepLabel names an onboarding step. */
export const onboardingStepLabel = (s: OnboardingStepName) => i18n.t(stepLabels[s])

const problemTexts: Record<OnboardingProblem, MessageKey> = {
  dmarc_missing: msg('onboarding.problem.dmarc_missing'),
  dmarc_multiple: msg('onboarding.problem.dmarc_multiple'),
  rua_missing: msg('onboarding.problem.rua_missing'),
  rua_elsewhere: msg('onboarding.problem.rua_elsewhere'),
  destination_refused: msg('onboarding.problem.destination_refused'),
  destination_unchecked: msg('onboarding.problem.destination_unchecked'),
  no_source: msg('onboarding.problem.no_source'),
  source_failing: msg('onboarding.problem.source_failing'),
}

interface ProblemFacts {
  domain: string
  addresses?: string[]
  hosts?: string[]
  sources?: string[]
}

/** onboardingProblem says what is wrong and what to do, in the UI language. */
export function onboardingProblem(p: OnboardingProblem, f: ProblemFacts): string {
  return i18n.t(problemTexts[p], {
    domain: f.domain,
    addresses: fmtList(f.addresses ?? []),
    hosts: fmtList(f.hosts ?? []),
    sources: fmtList(f.sources ?? []),
    records: fmtList((f.hosts ?? []).map((h) => `${f.domain}._report._dmarc.${h}`)),
  })
}

/** onboardingDetail is the line under a step: the problem, or what was found when it is done. */
export function onboardingDetail(s: OnboardingStep, domain: string): string {
  if (s.problem) return onboardingProblem(s.problem, { domain, ...s })
  if (s.status === 'unknown' && s.step === 'dmarc_record') return i18n.t('onboarding.problem.lookup')
  if (s.status !== 'done') return ''
  switch (s.step) {
    case 'report_address':
      return i18n.t('onboarding.done.report_address', { addresses: (s.addresses ?? []).join(', ') })
    case 'authorization':
      return i18n.t('onboarding.done.authorization')
    case 'source':
      return i18n.t('onboarding.done.source', { sources: fmtList(s.sources ?? []) })
  }
  return ''
}

/** Where a step's problem is fixed: the DNS tab of the domain, or the sources. */
export const onboardingFixAt = (s: OnboardingStepName): 'dns' | 'sources' | null =>
  s === 'source' ? 'sources' : s === 'first_report' ? null : 'dns'
