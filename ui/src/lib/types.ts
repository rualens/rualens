// Types mirroring the JSON returned by the RuaLens API (core/internal/api).

export type Role = 'owner' | 'admin' | 'viewer'

export interface PublicConfig {
  version: string
  oidc: { issuer: string; client_id: string; scopes: string }
  features: { org_creation: boolean; email: boolean; source_kinds: string[]; registration: 'open' | 'invited' | 'closed' }
}

export interface User {
  id: string
  email: string
  email_verified: boolean
  name: string
  /** The chosen language, one the UI ships; null follows the browser. */
  locale: string | null
}

/** PATCH /me: the language, or null to follow the browser. */
export interface MeUpdate {
  locale: string | null
}

export interface OrgSummary {
  id: string
  name: string
  role: Role
  /** #rrggbb, null for the default. Drives the charts. */
  brand_color: string | null
  /**
   * Serves the logo, null without one; it changes with the logo. The endpoint
   * needs the access token, so fetch it rather than using it as an <img> src.
   */
  logo_url: string | null
  /** The period preset pages open with, such as 30. */
  default_period: string
  /** The first day of the week in the date picker. */
  week_start: 'monday' | 'sunday'
}

export interface PendingInvitation {
  id: string
  org_id: string
  org_name: string
  role: Role
  /** The inviter's email, empty when unknown. */
  invited_by: string
  expires_at: string
}

/** MyOrg is an organization of the user, as /me lists it. */
export interface MyOrg extends OrgSummary {
  domains: number
}

export interface Me {
  user: User
  orgs: MyOrg[]
  invitations: PendingInvitation[]
  org_creation: boolean
  /** The user administers the instance. */
  instance_admin: boolean
  /** The console of the bundled Zitadel, for its administrator only. */
  zitadel_console_url?: string
}

/** GET /instance/admins */
export interface InstanceAdmins {
  /** RUALENS_ADMIN_EMAIL, always an administrator; empty when unset. */
  admin_email: string
  /** Whether the admin_email administrator receives the security update emails. */
  admin_email_security_emails: boolean
  /** The users added by an administrator. */
  admins: InstanceAdmin[]
  /** security_emails_env is set and decides who receives the security update emails. */
  security_emails_locked: boolean
  /** RUALENS_SECURITY_NOTIFY_EMAILS. */
  security_emails_env: string
}

/** GET /instance/settings/{group}: the settings every organization shares. */
export interface InstanceSettings {
  group: string
  /** The group's environment variable is set: the values come from the environment and cannot change here. */
  locked: boolean
  /** An administrator saved values. */
  stored: boolean
  values: Record<string, string | number | boolean | null>
  /** Which secrets are set; secrets are never returned. */
  secrets: Record<string, boolean>
  updated_at: string | null
  /** The environment variable of each field. */
  env: Record<string, string>
  /** The variables that lock the group when any of them is set. */
  lock: string[]
}

/** GET /instance/status: the health of the instance. */
export interface InstanceStatus {
  version: string
  /** The applied migration and the latest one the API embeds. */
  schema: { current: number; latest: number }
  /** Whether a process of each role is up. */
  roles: Record<'api' | 'worker' | 'scheduler', boolean>
  processes: {
    id: string
    role: 'api' | 'worker' | 'scheduler'
    host: string
    version: string
    started_at: string
    seen_at: string
    up: boolean
  }[]
  /** null when the queues could not be read; queues_error says why. */
  queues: QueueStatus[] | null
  queues_error?: string
  /** The sources of every organization, failing ones first. */
  sources: {
    id: string
    org_id: string
    org_name: string
    name: string
    kind: 'imap' | 'gmail' | 'msgraph'
    enabled: boolean
    last_status: 'pending' | 'ok' | 'error'
    last_error: string
    last_run_at: string | null
    last_success_at: string | null
    needs_reconnect: boolean
  }[]
}

export interface QueueStatus {
  name: string
  pending: number
  active: number
  scheduled: number
  /** Tasks waiting to be tried again after a failure. */
  retry: number
  /** Tasks that failed for good. */
  archived: number
  processed_today: number
  failed_today: number
  paused: boolean
}

/** The severity of a security fix, from its advisory; unspecified when published without one. */
export type UpdateSeverity = 'critical' | 'high' | 'medium' | 'low' | 'unspecified'

/** A stable release newer than the running one. */
export interface AvailableRelease {
  version: string
  /** YYYY-MM-DD, or empty. */
  date: string
  /** Its notes on the RuaLens website, or empty. */
  url: string
  /** The highest severity of its security fixes; null without any. */
  severity: UpdateSeverity | null
  /** Security fixes, as plain text. */
  security: { severity: UpdateSeverity; text: string; url?: string }[]
}

/** GET /instance/update: the stable releases newer than the running one. */
export interface InstanceUpdate {
  /** The running version, such as v0.8.0, or dev. */
  current: string
  /** The instance checks for new releases (RUALENS_UPDATE_CHECK). */
  check: boolean
  latest: { version: string; url: string; checked_at: string } | null
  available: boolean
  /** The highest severity of the security fixes of the newer releases; null when they have none. */
  severity: UpdateSeverity | null
  /** Newest first. */
  releases: AvailableRelease[]
}

/** PUT /instance/settings/{group}: fields left out keep their value; an empty secret clears it. */
export interface InstanceSettingsUpdate {
  values?: Record<string, string | number | boolean>
  secrets?: Record<string, string>
}

export interface InstanceAdmin {
  user_id: string
  email: string
  name: string
  /** The email of who added them; empty when unknown. */
  added_by: string
  created_at: string
  /** Whether they receive an email about each security release. */
  security_emails: boolean
}

export interface Org extends OrgSummary {
  created_at: string
}

/** PATCH /orgs/{orgID}: fields left out keep their value; a null brand_color resets it. */
export interface OrgUpdate {
  name?: string
  brand_color?: string | null
  default_period?: string
  week_start?: 'monday' | 'sunday'
}

export type MembershipSource = 'manual' | 'idp'

export interface Member {
  user_id: string
  email: string
  name: string
  role: Role
  // idp: granted by a group mapping, follows the user's groups.
  source: MembershipSource
  created_at: string
}

export interface GroupMapping {
  id: string
  group: string
  role: Role
  created_at: string
}

export interface GroupMappingInput {
  group: string
  role: Role
}

export interface Invitation {
  id: string
  email: string
  role: Role
  created_at: string
  /** When it can no longer be accepted; inviting again or resending renews it. */
  expires_at: string
  /** The email of the member who sent it, empty when unknown. */
  invited_by: string
}

export interface Domain {
  id: string
  name: string
  created_at: string
  messages_30d: number
  compliant_30d: number
  last_report_at: string | null
  /** The p tag of the DMARC record at the last DNS check: empty when none is published, null before the first check. */
  policy: string | null
  dns_checked_at: string | null
  /** Messages of the last 30 days, per day with mail, oldest first. */
  daily: DomainDay[]
  /** The sources that receive the domain's reports; empty when none does. */
  sources: SourceLink[]
  /** The DNS provider connection serving the domain's zone; null when none does. */
  dns: DomainDNS | null
}

export interface DomainDNS {
  connection_id: string
  connection_name: string
  kind: string
  /** The zone holding the domain's records. */
  zone: string
}

export type DNSProviderGroup = 'cloud' | 'managed' | 'hosting' | 'registrar' | 'self_hosted'

/** A DNS provider RuaLens can connect to, with the fields of its credentials. */
export interface DNSProvider {
  id: string
  name: string
  group: DNSProviderGroup
  fields: DNSProviderField[]
  /** False for providers that cannot list the zones of an account, which are then given by hand. */
  lists_zones: boolean
}

export interface DNSProviderField {
  /** The name of the value in config or secret. */
  key: string
  label: string
  type: 'text' | 'password' | 'textarea' | 'select'
  /** Secret values go in secret and are never returned. */
  secret: boolean
  optional: boolean
  options?: string[]
  default?: string
  placeholder?: string
  /** Where to find the value, in English. */
  help?: string
}

/** An account at a DNS provider, without its secrets. */
export interface DNSConnection {
  id: string
  name: string
  kind: string
  /** The values of the fields that are not secret. */
  config: Record<string, string>
  /** The zones the account serves, lowercase, without the final dot. */
  zones: string[]
  manual_zones: boolean
  checked_at: string | null
  /** The error of the last check; empty when it succeeded. */
  last_error: string
  created_at: string
  /** The organization's domains whose zone the connection serves. */
  domains: { id: string; name: string; zone: string }[]
}

export interface DomainDay {
  day: string
  messages: number
  compliant: number
}

/** Why a source is linked to a domain. */
export type SourceLinkReason =
  /** Reports of the domain arrived from the source in the last 30 days. */
  | 'reports'
  /** The rua address of the domain's DMARC record is the source's mailbox. */
  | 'rua'
  /** Linked by hand, for aliases and forwards. */
  | 'manual'

export interface SourceLink {
  source_id: string
  source_name: string
  domain_id: string
  domain_name: string
  reasons: SourceLinkReason[]
  /** Set for a domain linked by hand whose reports did not arrive from the source recently, in English. */
  warning?: string
  /** Names the warning for translation, with its params. */
  warning_code?: 'no_recent_reports'
  warning_params?: { domain: string; days: number }
}

export interface DNSFinding {
  severity: 'error' | 'warning' | 'info'
  /** Identifies the text, with params to fill it, for translations; empty on results stored before codes. */
  code?: string
  params?: Record<string, string>
  message: string
  /** The include or redirect of the SPF record the finding comes from, when not the domain's own. */
  term?: string
  // The corrected record, when the fix is mechanical.
  fix?: string
  /** The full name of the record the fix changes. */
  fix_name?: string
  /** The record the fix replaces; absent when it adds one. */
  fix_old?: string
  /** The type of the fixed record when it is not TXT, such as MX; only TXT fixes are applied through a provider. */
  fix_type?: string
}

/** A suggested fix applied at a DNS provider. */
export interface AppliedFix {
  name: string
  old: string
  new: string
  connection_id: string
  connection_name: string
  zone: string
}

// An SPF record and the records it includes, from /spf.
export interface SPFNode {
  domain: string
  // The include or redirect term that led here; absent for the domain's own record.
  term?: string
  record: string
  lookups: number
  total: number
  findings: DNSFinding[]
  children: SPFNode[]
}

export interface SPFAnalysis {
  domain: string
  lookups: number
  lookup_limit: number
  void_lookups: number
  void_lookup_limit: number
  findings: DNSFinding[]
  // Null when the domain has no single SPF record.
  root: SPFNode | null
}

export interface DNSRecordCheck {
  records: string[]
  tags?: Record<string, string>
  findings: DNSFinding[]
}

export interface DNSCheck {
  domain: string
  dmarc: DNSRecordCheck
  spf: DNSRecordCheck
  dkim: DKIMKey[]
  mta_sts: MTASTSCheck | null
  bimi: BIMICheck | null
  /** The MX records ("0 ." for a null MX), with the records to publish when the domain looks parked. */
  mx: DNSRecordCheck | null
}

// The DKIM key of a selector: seen in aggregate reports or added by hand.
export interface DKIMKey {
  selector: string
  source: 'reports' | 'manual'
  records: string[]
  key_type?: 'rsa' | 'ed25519' | string
  key_bits?: number
  testing: boolean
  revoked: boolean
  findings: DNSFinding[]
  /** Start of the first and end of the last aggregate report showing a signature with this selector. */
  first_seen: string | null
  last_seen: string | null
  /** When the current key was first seen published; null when none is published or not checked yet. */
  key_since: string | null
  /** key_since is a change of key; false when the key has not changed since RuaLens started checking it. */
  key_changed: boolean
}

export interface DKIMSelector {
  selector: string
  source: 'reports' | 'manual'
}

// MTA-STS and TLS-RPT: protection of inbound mail against TLS downgrades.
export interface MTASTSCheck {
  records: string[]
  id?: string
  policy_url?: string
  // Null when there is no record or the policy cannot be fetched.
  policy: { mode: string; max_age: number; mx: string[]; raw: string } | null
  tls_rpt: { records: string[]; rua: string[] }
  findings: DNSFinding[]
}

export interface BIMICheck {
  records: string[]
  logo_url?: string
  // Base64 SVG, set when the logo could be fetched and is small enough to preview.
  logo?: string
  certificate_url?: string
  certificate_expires?: string
  findings: DNSFinding[]
}

export interface IMAPConfig {
  host: string
  port: number
  security: 'tls' | 'starttls' | 'none'
  username: string
  folder?: string
  // Only messages with reports are moved; mark_read marks every processed
  // message; messages without reports can be deleted.
  move_to?: string
  mark_read?: boolean
  delete_non_reports?: boolean
  // Deletes every message read once imported, except unreadable reports;
  // excludes move_to, mark_read and delete_non_reports.
  delete_processed?: boolean
  skip_tls_verify?: boolean
}

export interface GraphConfig {
  // Shared mailbox address; empty reads the authorizing account's mailbox.
  mailbox?: string
  // Folder path such as "Inbox/DMARC"; defaults to Inbox.
  folder?: string
  move_to?: string
  mark_read?: boolean
  // Moves messages without reports to Deleted Items.
  delete_non_reports?: boolean
  // Moves every message read to Deleted Items once imported.
  delete_processed?: boolean
}

export interface GmailConfig {
  // Label to read, by name or id; defaults to INBOX.
  label?: string
  // Label reports get instead of the one they were read from.
  move_to?: string
  mark_read?: boolean
  // Moves messages without reports to the Trash.
  delete_non_reports?: boolean
  // Moves every message read to the Trash once imported.
  delete_processed?: boolean
}

interface SourceBase {
  id: string
  name: string
  has_secret: boolean
  enabled: boolean
  poll_interval_seconds: number
  next_poll_at: string
  running: boolean
  last_run_at: string | null
  last_success_at: string | null
  last_status: 'pending' | 'ok' | 'error'
  last_error: string
  // Set when the provider rejected the OAuth authorization.
  needs_reconnect: boolean
  created_at: string
  /** The account an OAuth source signed in with; empty when unknown. */
  account: string
  /** Aggregate, failure and TLS reports imported through the source. */
  reports_imported: number
  /** The domains whose reports the source receives, and why. */
  domains: SourceLink[]
  /** The domains linked by hand; replaced by sending manual_domain_ids. */
  manual_domain_ids: string[]
  /** The address of the mailbox the source reads, where reports are sent; empty when unknown. */
  mailbox_address: string
}

export type IMAPSource = SourceBase & { kind: 'imap'; config: IMAPConfig }
export type GraphSource = SourceBase & { kind: 'msgraph'; config: GraphConfig }
export type GmailSource = SourceBase & { kind: 'gmail'; config: GmailConfig }
export type Source = IMAPSource | GraphSource | GmailSource

// Starts the OAuth authorization of a new source, or of an existing one when
// source_id is set (the other fields are then ignored).
export interface OAuthStartInput {
  source_id?: string
  name?: string
  config?: Record<string, unknown>
  poll_interval_seconds?: number
}

export interface OAuthStartResult {
  authorization_url: string
}

export interface EmailChannelConfig {
  recipients: string[]
  // Opts the channel in to the weekly digest.
  digest?: boolean
  // Language of the channel's emails; absent for the instance's default (RUALENS_DEFAULT_LOCALE).
  language?: string
}

export interface WebhookChannelConfig {
  url: string
}

export type NotificationChannel = {
  id: string
  name: string
  has_secret: boolean
  // Last delivery attempt; test notifications do not count.
  last_delivery_at: string | null
  last_delivery_status: 'none' | 'ok' | 'error'
  last_delivery_error: string
  created_at: string
  updated_at: string
} & (
  | { kind: 'email'; config: EmailChannelConfig }
  | { kind: 'webhook'; config: WebhookChannelConfig }
  | { kind: 'slack' | 'teams' | 'discord'; config: ChatChannelConfig }
)

/** Settings of a Slack, Microsoft Teams or Discord channel; its incoming webhook URL is a secret. */
export interface ChatChannelConfig {
  language?: string
}

export interface WebhookChannelSecret {
  signing_secret: string
}

// Create and update responses carry the signing secret only when RuaLens
// generated it (new webhook without a secret, or rotate_secret); it is not
// shown again.
export type SavedNotificationChannel = NotificationChannel & { signing_secret?: string }

export interface ChannelTestResult {
  ok: boolean
  error?: string
}

export interface AlertRule {
  type: string
  enabled: boolean
  // Type-specific thresholds.
  params: Record<string, unknown>
  channel_ids: string[]
  updated_at: string
}

export type AlertState = 'open' | 'resolved'

/** A notification sent for an alert: the state notified, when, and the channels it went to. */
export interface AlertNotification {
  state: AlertState
  at: string
  channels: string[]
}

export interface Alert {
  id: string
  type: string
  // What the alert is about within its type (domain id, source id, IP…).
  subject: string
  summary: string
  details: Record<string, unknown>
  state: AlertState
  opened_at: string
  resolved_at: string | null
  /** Oldest first; empty when no channel was notified. */
  notifications: AlertNotification[]
}

/** A DKIM or SPF result reported for a sender's failing messages. */
export interface AuthResult {
  domain: string
  /** DKIM selector; absent for SPF and in alert details. */
  selector?: string
  result: string
  /** The domain matches the From domain under the policy's alignment mode, whatever the result. */
  aligned: boolean
  messages: number
}

/** Details of a new_failing_sender alert. */
export interface NewSenderDetails {
  ip: string
  day: string
  messages: number
  domains: string[]
  ptr: string
  asn: number | null
  as_org: string
  country: string
  /** The sender the IP belongs to on the senders page; absent on older alerts. */
  sender_key?: string
  /** Absent on alerts raised before authentication results were recorded. */
  dkim?: AuthResult[]
  spf?: AuthResult[]
}

export interface NewFailingSenderDetails {
  ip: string
  day: string
  messages: number
  domains: string[]
  ptr: string
  asn: number | null
  as_org: string
  country: string
}

export interface PassRateDropDetails {
  domain_id: string
  domain: string
  day: string
  messages: number
  // Percentages; the baseline covers the 7 days before and is weighted by volume.
  pass_rate: number
  baseline_messages: number
  baseline_rate: number
}

export interface DKIMRotationDetails {
  domain_id: string
  domain: string
  selector: string
  reason: 'key_old' | 'selector_gone'
  key_since?: string
  key_changed: boolean
  last_seen?: string
  months?: number
}

export interface FirstReportDetails {
  domain_id: string
  domain: string
  added_at: string
  /** Likely reasons, as onboarding problem codes; empty when every step looks right. */
  problems: OnboardingProblem[]
  /** External destinations to check. */
  hosts?: string[]
  /** Sources expected to receive the reports. */
  sources?: string[]
}

export type OnboardingStepName = 'dmarc_record' | 'report_address' | 'authorization' | 'source' | 'first_report'

export type OnboardingProblem =
  | 'dmarc_missing'
  | 'dmarc_multiple'
  | 'rua_missing'
  | 'rua_elsewhere'
  | 'destination_refused'
  | 'destination_unchecked'
  | 'no_source'
  | 'source_failing'

/** One step between adding a domain and receiving its first aggregate report. */
export interface OnboardingStep {
  step: OnboardingStepName
  /** unknown when the step could not be checked, such as a failed DNS lookup. */
  status: 'done' | 'pending' | 'problem' | 'unknown'
  problem?: OnboardingProblem
  /** The rua addresses; for rua_elsewhere, the addresses the sources read instead. */
  addresses?: string[]
  /** External destinations that refuse or could not be checked. */
  hosts?: string[]
  /** Sources expected to receive the reports. */
  sources?: string[]
}

export interface DomainOnboarding {
  /** The domain received an aggregate report. */
  complete: boolean
  domain: string
  added_at: string
  first_report_at: string | null
  steps: OnboardingStep[]
  /** Days to wait for the first report before the first_report_missing alert fires. */
  wait_days: number
  /** No report arrived within wait_days. */
  overdue: boolean
}

export interface MissingReportsDetails {
  domain_id: string
  domain: string
  // End of the period covered by the latest report.
  last_report_end: string
}

export interface SourceFailureDetails {
  source_id: string
  name: string
  kind: Source['kind']
  last_error: string
  last_run_at: string
  last_success_at: string | null
}

export interface TokenExpiryDetails {
  token_id: string
  name: string
  prefix: string
  expires_at: string
}

export interface DNSChangeDetails {
  domain_id: string
  domain: string
  record_type: string
  // Tells apart records of one type, e.g. DKIM selectors.
  name?: string
  // Empty when no record was or is published.
  previous: string[]
  current: string[]
  changed_at: string
}

export interface RolloutStep {
  policy: 'none' | 'quarantine' | 'reject'
  pct: number
}

export interface DNSRecordSuggestion {
  type: string
  name: string
  value: string
}

export interface RolloutReadyDetails {
  domain_id: string
  domain: string
  step: number
  next: RolloutStep
  record: DNSRecordSuggestion | null
}

// Where a domain stands in the policy rollout, from /domains/{id}/rollout.
export interface RolloutStatus {
  domain: string
  records: string[]
  steps: RolloutStep[]
  // Index in steps; -1 without a valid DMARC record.
  step: number
  since: string | null
  days_at_step: number
  done: boolean
  // Totals of the last 30 days.
  messages: number
  approved_messages: number
  approved_compliant: number
  legit_failures: number
  ready: boolean
  blockers: { code: string; params: Record<string, string>; message: string }[]
  next: RolloutStep | null
  next_record: DNSRecordSuggestion | null
}

// A change of a tracked DNS record of a domain, from /dns/history.
export interface DNSChange {
  id: number
  record_type: string
  label: string
  name: string
  // Null for the first value seen; empty when no record was or is published.
  previous: string[] | null
  current: string[]
  changed_at: string
}

/** A DNS change of one of the organization's domains. */
export interface OrgDNSChange extends DNSChange {
  domain_id: string
  domain: string
}

export interface Page<T> {
  items: T[]
  total: number
}

export interface ReportSummary {
  id: string
  domain: string
  domain_id: string
  reporter_org: string
  report_id: string
  date_begin: string
  date_end: string
  policy_p: string
  record_count: number
  message_count: number
  compliant_count: number
  created_at: string
}

export interface AuthResultDKIM {
  domain: string
  selector?: string
  result: string
  human_result?: string
}

export interface AuthResultSPF {
  domain: string
  scope?: string
  result: string
}

export interface ReportRecord {
  source_ip: string
  ptr: string
  asn: number | null
  as_org: string
  country: string
  count: number
  disposition: string
  dkim_aligned: boolean
  spf_aligned: boolean
  header_from: string
  envelope_from: string
  envelope_to: string
  reasons: { type: string; comment?: string }[]
  dkim_results: AuthResultDKIM[]
  spf_results: AuthResultSPF[]
  /** Catalog provider of the source IP, empty when unknown. */
  provider: string
  /** An approved sender covers the source for the report's domain. */
  approved: boolean
}

export interface ReportDetail extends ReportSummary {
  reporter_email: string
  reporter_extra: string
  policy_domain: string
  policy_adkim: string
  policy_aspf: string
  policy_sp: string
  policy_np: string
  policy_pct: number | null
  policy_fo: string
  errors: string[]
  source_id: string | null
  /** False once data retention deleted the original report. */
  raw_available: boolean
  records: ReportRecord[]
}

export interface ForensicSummary {
  id: string
  domain: string
  reporter: string
  feedback_type: string
  arrival_date: string | null
  source_ip: string | null
  original_mail_from: string
  original_from: string
  original_subject: string
  auth_failure: string
  delivery_result: string
  /** Stored without personal data: masked addresses, no subject or body. */
  redacted: boolean
  created_at: string
  /** The likely cause, as the senders page classifies failing mail. */
  verdict: ForensicVerdict
}

export type ForensicVerdict = 'misconfigured' | 'forwarding' | 'spoofing' | 'unverified'

/** A DKIM or SPF result of a failure report's Authentication-Results header. */
export interface ForensicAuth {
  domain: string
  selector?: string
  result: string
  /** Aligned with the From domain in relaxed mode. */
  aligned: boolean
}

export interface ForensicDetail extends ForensicSummary {
  user_agent: string
  report_date: string | null
  original_rcpt_to: string
  dkim_domain: string
  dkim_selector: string
  spf_dns: string
  identity_alignment: string
  auth_results: string
  original_headers: string
  ptr: string
  asn: number | null
  as_org: string
  country: string
  dkim: ForensicAuth[]
  spf: ForensicAuth[]
}

export type TLSPolicyType = 'sts' | 'tlsa' | 'no-policy-found'

export interface TLSReportSummary {
  id: string
  domain: string
  domain_id: string
  reporter_org: string
  report_id: string
  date_begin: string
  date_end: string
  successful: number
  failed: number
  policy_types: TLSPolicyType[]
  created_at: string
}

export interface TLSFailure {
  /** e.g. certificate-expired, starttls-not-supported, validation-failure. */
  result_type: string
  sending_mta_ip: string | null
  receiving_mx: string
  receiving_helo: string
  receiving_ip: string | null
  sessions: number
  reason_code: string
  additional_info: string
}

export interface TLSPolicy {
  type: TLSPolicyType
  domain: string
  strings: string[]
  mx_hosts: string[]
  successful: number
  failed: number
  failures: TLSFailure[]
}

export interface TLSReportDetail extends TLSReportSummary {
  contact_info: string
  source_id: string | null
  raw_available: boolean
  policies: TLSPolicy[]
}

export interface TLSCount {
  key: string
  sessions: number
}

export interface TLSStats {
  successful: number
  failed: number
  reports: number
  timeseries: { day: string; successful: number; failed: number }[]
  /** Failed sessions by result type; "unspecified" counts failures reported without details. */
  by_result: TLSCount[]
  /** Failed sessions by receiving MX host. */
  by_mx: TLSCount[]
  /** All sessions by policy type. */
  by_policy: TLSCount[]
}

export interface TLSFailureDetails {
  domain_id: string
  domain: string
  day: string
  sessions: number
  failed: number
  failure_rate: number
  results: { result_type: string; sessions: number }[]
}

export interface StatsSummary {
  messages: number
  compliant: number
  dkim_aligned: number
  spf_aligned: number
  quarantined: number
  rejected: number
  sources: number
  reports: number
  reporters: number
  forensic: number
  failures: FailureClasses
}

// Messages failing DMARC by likely cause.
export interface FailureClasses {
  // Approved senders, or known providers authenticating for their own domain only.
  misconfiguration: number
  // Forwarded or mailing list mail, or relayed by a forwarding service.
  forwarding: number
  // Unapproved, unknown servers passing neither DKIM nor SPF.
  spoofing: number
  unknown: number
}

export interface TimeseriesPoint {
  day: string
  messages: number
  compliant: number
  dkim_aligned: number
  spf_aligned: number
  quarantined: number
  rejected: number
}

export interface SourceStat {
  ip: string
  ptr: string
  asn: number | null
  as_org: string
  country: string
  // Key and name of the known sending provider; empty when unknown.
  provider: string
  provider_name: string
  messages: number
  compliant: number
  dkim_aligned: number
  spf_aligned: number
  failures: FailureClasses
}

export interface DomainStat {
  domain_id: string
  domain: string
  messages: number
  compliant: number
  rejected: number
  sources: number
}

export interface IngestOutcome {
  kind?: 'aggregate' | 'forensic' | 'tls'
  name?: string
  status: 'imported' | 'duplicate' | 'invalid'
  report_id?: string
  domain?: string
  error?: string
  messages?: number
  reporter?: string
}

export interface UploadResult {
  files: { file: string; outcomes: IngestOutcome[] }[]
}

export interface SenderCounts {
  messages: number
  compliant: number
  dkim_aligned: number
  spf_aligned: number
  // Messages from approved servers.
  approved: number
  failures: FailureClasses
}

export interface SenderIP extends SenderCounts {
  ip: string
  ptr: string
  asn: number | null
  as_org: string
  country: string
}

// A group of servers sending as the organization's domains, from /senders.
export interface Sender extends SenderCounts {
  key: string
  kind: 'provider' | 'domain' | 'network' | 'ip'
  name: string
  provider?: string
  forwards: boolean
  is_approved: boolean
  first_seen: string
  last_seen: string
  ip_count: number
  // The busiest IPs, at most 50.
  ips: SenderIP[]
  // What fails, why, and what to do; empty when nothing fails.
  explanations: Explanation[]
}

/** A sender's mail sent as one domain. */
export interface SenderDomain extends SenderCounts {
  id: string
  name: string
}

/** GET /senders/{key}: a sender with its domains and reported DKIM and SPF results. */
export interface SenderDetails extends Sender {
  domains: SenderDomain[]
  dkim: AuthResult[]
  spf: AuthResult[]
}

export type FailureClass = keyof FailureClasses

export interface Explanation {
  class: FailureClass
  // Identifies the text, with params to fill it, for translations.
  code: string
  params: Record<string, string>
  title: string
  text: string
  link?: string
  // A DNS record to publish, when the fix is mechanical.
  record?: { type: string; name: string; value: string }
}

// A provider or IP range the organization approved, for one domain or all (domain_id null).
export interface ApprovedSender {
  id: string
  kind: 'provider' | 'ip_range' | 'ptr_domain'
  domain_id: string | null
  provider?: string
  ip_range?: string
  /** Covers every IP whose reverse DNS is this domain or a subdomain of it. */
  ptr_domain?: string
  note: string
  created_at: string
}

export interface ApprovedSenderInput {
  domain_id?: string | null
  provider?: string
  ip_range?: string
  ptr_domain?: string
  note?: string
}

/** Days each kind of data is kept; null keeps it forever. */
export interface RetentionSettings {
  aggregate_days: number | null
  forensic_days: number | null
  raw_days: number | null
  stats_days: number | null
  audit_days: number | null
}

export interface RetentionStatus extends RetentionSettings {
  /** Date of the oldest data of each kind still stored. */
  oldest: {
    aggregate: string | null
    forensic: string | null
    raw: string | null
    stats: string | null
    audit: string | null
  }
}

export interface AuditEvent {
  id: number
  actor_user_id: string | null
  actor_token_id: string | null
  /** The user's email or the token's name when the event was recorded. */
  actor_name: string
  action: string
  target_type: string
  target_id: string
  details: Record<string, unknown>
  ip: string | null
  created_at: string
}

export interface AuditPage {
  items: AuditEvent[]
  /** Fetches the next, older page; empty at the end. */
  next_cursor: string
}

export interface PrivacySettings {
  forensic_redaction: boolean
}

export interface PrivacyStatus extends PrivacySettings {
  /** Failure reports stored before redaction was turned on and not yet redacted. */
  unredacted_reports: number
}

export interface APIToken {
  id: string
  name: string
  /** Identifies the token without revealing it: the token starts with rl_<prefix>_. */
  prefix: string
  role: 'viewer' | 'admin'
  created_by: string | null
  created_by_email: string
  created_at: string
  expires_at: string | null
  last_used_at: string | null
}

/** A token just created, with its value, which is shown only once. */
export interface APITokenCreated extends APIToken {
  token: string
}

/** What became of a record in a bulk domain request. */
export interface BulkRecord {
  name: string
  record: string
  /** manual: publish it by hand, as no DNS connection serves its zone or publishing was not asked. */
  status: 'manual' | 'created' | 'updated' | 'unchanged' | 'failed'
  connection?: string
  error?: string
}

export interface BulkDomainResult {
  /** The index of the domain in the request, from 0. */
  line: number
  input: string
  name: string
  status: 'added' | 'exists' | 'duplicate' | 'invalid'
  error?: string
  domain_id: string | null
  dmarc: BulkRecord | null
  authorization: BulkRecord | null
}

export interface BulkDomainsResult {
  summary: { added: number; exists: number; duplicate: number; invalid: number; published: number; failed: number }
  results: BulkDomainResult[]
}
