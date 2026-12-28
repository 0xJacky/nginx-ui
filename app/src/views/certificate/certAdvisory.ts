import type { RouteLocationRaw } from 'vue-router'
import type { AutoCertOptions } from '@/api/auto_cert'
import type { Cert } from '@/api/cert'
import type {
  CertAdvisoryCA,
  CertAdvisoryFinding,
  CertAdvisoryIgnore,
  CertAdvisoryIgnorePayload,
  CertAdvisoryRule,
  CertAdvisoryRuleId,
  CertAdvisorySeverity,
} from '@/api/cert_advisory'
import { CERT_ADVISORY_RULE_ALL } from '@/api/cert_advisory'
import { collectChangedPaths } from '@/utils/changedPaths'
import { recordIssueOptions } from './issueOptions'

// Pure helpers of the certificate migration guide: ordering, texts, links and
// the ignore scopes. Components stay thin so these can be tested on their own.

// ---- Ordering --------------------------------------------------------------

const severityRank: Record<CertAdvisorySeverity, number> = {
  error: 0,
  warning: 1,
}

function rankOf(severity: CertAdvisorySeverity) {
  return severityRank[severity] ?? 2
}

/** Sorts the more urgent severity first. */
export function compareSeverity(a: CertAdvisorySeverity, b: CertAdvisorySeverity): number {
  return rankOf(a) - rankOf(b)
}

/** The most urgent severity among the findings, undefined when there are none. */
export function worstSeverity(findings: Pick<CertAdvisoryFinding, 'severity'>[]): CertAdvisorySeverity | undefined {
  let worst: CertAdvisorySeverity | undefined
  for (const finding of findings) {
    if (!worst || rankOf(finding.severity) < rankOf(worst))
      worst = finding.severity
  }
  return worst
}

export interface CertAdvisoryGroup {
  ruleId: CertAdvisoryRuleId
  /** Undefined for a rule this version of the UI does not know. */
  rule?: CertAdvisoryRule
  severity: CertAdvisorySeverity
  findings: CertAdvisoryFinding[]
}

function compareFindings(a: CertAdvisoryFinding, b: CertAdvisoryFinding) {
  if (a.state !== b.state) {
    return a.state === 'active'
      ? -1
      : 1
  }
  return (a.cert_name || '').localeCompare(b.cert_name || '')
}

/**
 * Groups the findings no ignore covers by rule. Errors come first, then rules
 * that already apply, then the order the backend lists its rules in.
 */
export function groupFindings(findings: CertAdvisoryFinding[], rules: CertAdvisoryRule[]): CertAdvisoryGroup[] {
  const groups = new Map<CertAdvisoryRuleId, CertAdvisoryGroup>()
  for (const finding of findings) {
    if (finding.ignored)
      continue
    let group = groups.get(finding.rule_id)
    if (!group) {
      group = {
        ruleId: finding.rule_id,
        rule: rules.find(rule => rule.id === finding.rule_id),
        severity: finding.severity,
        findings: [],
      }
      groups.set(finding.rule_id, group)
    }
    group.findings.push(finding)
    if (rankOf(finding.severity) < rankOf(group.severity))
      group.severity = finding.severity
  }

  const order = (ruleId: CertAdvisoryRuleId) => {
    const index = rules.findIndex(rule => rule.id === ruleId)
    return index < 0
      ? rules.length
      : index
  }
  const hasActive = (group: CertAdvisoryGroup) => group.findings.some(f => f.state === 'active')

  return [
    ...groups.values(),
  ]
    .map(group => ({
      ...group,
      findings: [...group.findings].sort(compareFindings),
    }))
    .sort((a, b) => compareSeverity(a.severity, b.severity)
      || Number(hasActive(b)) - Number(hasActive(a))
      || order(a.ruleId) - order(b.ruleId))
}

// ---- Dates and links -------------------------------------------------------

/** BCP 47 tag of an app language such as zh_CN. */
function localeOf(language: string) {
  return (language || 'en').replace('_', '-')
}

/**
 * A date of an advisory, e.g. "May 7, 2025". The dates are calendar days in
 * UTC, so they are formatted in UTC to keep the day.
 */
export function formatAdvisoryDate(value: string | null | undefined, language: string): string {
  if (!value)
    return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime()))
    return value
  try {
    return new Intl.DateTimeFormat(localeOf(language), { dateStyle: 'medium', timeZone: 'UTC' }).format(date)
  }
  catch {
    return new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeZone: 'UTC' }).format(date)
  }
}

// The documentation is translated into these languages; others read English.
const DOCS_LANGUAGE_PREFIXES: Record<string, string> = {
  zh_CN: '/zh_CN',
  zh_TW: '/zh_TW',
}

/** The section of the migration guide in the documentation about a rule. */
export function advisoryDocsUrl(ruleId: string, language: string): string {
  const prefix = DOCS_LANGUAGE_PREFIXES[language] ?? ''
  return `https://nginxui.com${prefix}/guide/cert-migration#${ruleId.replaceAll('_', '-')}`
}

// ---- Texts -----------------------------------------------------------------

export function advisorySeverityLabel(severity: CertAdvisorySeverity): string {
  return severity === 'error'
    ? $gettext('Error')
    : $gettext('Warning')
}

export function certificateAuthorityLabel(ca?: CertAdvisoryCA): string {
  switch (ca) {
    case 'letsencrypt':
      return 'Let\'s Encrypt'
    case 'zerossl':
      return 'ZeroSSL'
    case 'google_trust_services':
      return 'Google Trust Services'
    case 'buypass':
      return 'Buypass'
    default:
      return $gettext('Other certificate authority')
  }
}

export function advisoryTitle(ruleId: string): string {
  switch (ruleId) {
    case 'must_staple_unsupported':
      return $gettext('OCSP Must Staple is no longer issued')
    case 'ca_discontinued':
      return $gettext('Buypass no longer issues certificates')
    case 'auto_renewal_disabled':
      return $gettext('Automatic renewal is off')
    case 'client_auth_eku_removed':
      return $gettext('Client authentication usage is no longer issued')
    case 'validation_unavailable':
      return $gettext('DNS-01 validation is unavailable')
    case 'renewal_interval_too_long':
      return $gettext('Renewal threshold is too long for shorter lifetimes')
    case 'renew_after_issuance_too_short':
      return $gettext('Certificates renew too soon after they were issued')
    default:
      return ruleId
  }
}

export interface AdvisoryTextParams {
  /** Formatted date the change takes or took effect. */
  date?: string
  /** renewal_interval_too_long: certificate lifetime from that date on. */
  validityDays?: number
  /** renewal_interval_too_long: the highest threshold that still fits. */
  maxThresholdDays?: number
  /** renew_after_issuance_too_short: the configured days after issuance. */
  renewAfterDays?: number
  /** renew_after_issuance_too_short: the lowest value without an advisory. */
  minRenewAfterDays?: number
}

/** Why the advisory exists, in plain words. */
export function advisoryWhy(ruleId: string, params: AdvisoryTextParams = {}): string {
  const { date = '' } = params
  switch (ruleId) {
    case 'must_staple_unsupported':
      return date
        ? $gettext('Let\'s Encrypt has rejected certificate requests that ask for OCSP Must Staple since %{date}, so renewing such a certificate fails.', { date })
        : $gettext('Let\'s Encrypt rejects certificate requests that ask for OCSP Must Staple, so renewing such a certificate fails.')
    case 'ca_discontinued':
      return date
        ? $gettext('Buypass stopped issuing certificates on %{date}, so renewing a certificate through it fails.', { date })
        : $gettext('Buypass stopped issuing certificates, so renewing a certificate through it fails.')
    case 'auto_renewal_disabled':
      return $gettext('Nginx UI does not renew the certificate, so it expires unless it is renewed another way.')
    case 'client_auth_eku_removed':
      return $gettext('Public certificate authorities stop including TLS client authentication in the certificates they issue. Upstream servers that check it may reject the certificate after its next renewal.')
    case 'validation_unavailable':
      return $gettext('The certificate is validated through DNS, but its DNS credential is missing or no enabled plugin provides its DNS provider, so the next renewal fails.')
    case 'renewal_interval_too_long':
      return date && params.validityDays
        ? $gettext('Let\'s Encrypt certificates issued from %{date} are valid for %{days} days. A renewal threshold above half of that renews them far earlier than needed.', {
            date,
            days: String(params.validityDays),
          })
        : $gettext('Let\'s Encrypt is shortening certificate lifetimes. A renewal threshold above half of the lifetime renews certificates far earlier than needed.')
    case 'renew_after_issuance_too_short':
      return params.renewAfterDays
        ? $gettext('Certificates renew %{days} days after they were issued. Let\'s Encrypt issues at most 5 certificates for the same domains in 7 days, so renewals this frequent can be refused.', {
            days: String(params.renewAfterDays),
          })
        : $gettext('Let\'s Encrypt issues at most 5 certificates for the same domains in 7 days, so very frequent renewals can be refused.')
    default:
      return ''
  }
}

/** What to do about the advisory. */
export function advisoryTodo(ruleId: string, params: AdvisoryTextParams = {}): string {
  switch (ruleId) {
    case 'must_staple_unsupported':
      return $gettext('Turn off OCSP Must Staple and issue the certificate again.')
    case 'ca_discontinued':
      return $gettext('Choose an ACME user of another certificate authority for the certificate, then issue it again.')
    case 'auto_renewal_disabled':
      return $gettext('Turn automatic renewal back on, or ignore this advisory if the certificate is renewed elsewhere.')
    case 'client_auth_eku_removed':
      return $gettext('Make the upstream servers accept a certificate without client authentication, or use a client certificate from a private CA in these configurations.')
    case 'validation_unavailable':
      return $gettext('Add the DNS credential again and select it in the certificate, or enable the plugin that provides the DNS provider.')
    case 'renewal_interval_too_long':
      return params.maxThresholdDays
        ? $gettext('Set the certificate renewal threshold in Preferences to %{days} days or less.', {
            days: String(params.maxThresholdDays),
          })
        : $gettext('Lower the certificate renewal threshold in Preferences.')
    case 'renew_after_issuance_too_short':
      return $gettext('Set Renew After Issuance in Preferences to %{days} days or more, or to 0 to turn it off.', {
        days: String(params.minRenewAfterDays ?? 7),
      })
    default:
      return ''
  }
}

/** Text parameters of a finding, for its own explanation. */
export function findingTextParams(finding: CertAdvisoryFinding, language: string): AdvisoryTextParams {
  if (finding.rule_id === 'renewal_interval_too_long') {
    return {
      date: formatAdvisoryDate(finding.details?.stage_date ?? finding.effective_from, language),
      validityDays: finding.details?.validity_days,
      maxThresholdDays: finding.details?.max_threshold_days,
    }
  }
  if (finding.rule_id === 'renew_after_issuance_too_short') {
    return {
      renewAfterDays: finding.details?.renew_after_days,
      minRenewAfterDays: finding.details?.min_renew_after_days,
    }
  }
  return {
    date: formatAdvisoryDate(finding.effective_from, language),
  }
}

/** "Active since May 7, 2025" or "Takes effect on Feb 11, 2026". */
export function findingStateLabel(finding: Pick<CertAdvisoryFinding, 'state' | 'effective_from'>, language: string): string {
  const date = formatAdvisoryDate(finding.effective_from, language)
  if (finding.state === 'upcoming') {
    return date
      ? $gettext('Takes effect on %{date}', { date })
      : $gettext('Upcoming')
  }
  return date
    ? $gettext('Active since %{date}', { date })
    : $gettext('Active')
}

// ---- Actions ---------------------------------------------------------------

/** Label of the automatic fix button. */
export function fixActionLabel(ruleId: string): string {
  switch (ruleId) {
    case 'must_staple_unsupported':
      return $gettext('Turn off and reissue')
    case 'auto_renewal_disabled':
      return $gettext('Turn on automatic renewal')
    default:
      return $gettext('Fix')
  }
}

export interface GuidedAction {
  label: string
  to: RouteLocationRaw
}

/** Where a guided finding is fixed, undefined when there is no such place. */
export function guidedAction(finding: Pick<CertAdvisoryFinding, 'rule_id' | 'cert_id' | 'details'>): GuidedAction | undefined {
  switch (finding.rule_id) {
    case 'ca_discontinued':
      return finding.cert_id
        ? {
            label: $gettext('Change ACME user'),
            to: `/certificates/${finding.cert_id}`,
          }
        : undefined
    case 'validation_unavailable':
      return finding.details?.reason === 'dns_provider_unavailable'
        ? {
            label: $gettext('Open plugins'),
            to: '/system/plugins',
          }
        : {
            label: $gettext('Open DNS credentials'),
            to: '/dns/credentials',
          }
    case 'renewal_interval_too_long':
    case 'renew_after_issuance_too_short':
      return {
        label: $gettext('Open certificate settings'),
        to: {
          path: '/preference',
          query: { tab: 'cert' },
        },
      }
    default:
      return undefined
  }
}

/**
 * Options to issue a certificate again with OCSP Must Staple turned off. The
 * fix asks for a new certificate only, so automatic renewal that is off or
 * paused stays that way. Where the request goes is decided for every issuance
 * over an existing record alike, see recordIssueOptions.
 */
export function reissueOptions(cert: Cert): AutoCertOptions {
  return {
    ...recordIssueOptions(cert),
    must_staple: false,
    keep_renewal_state: true,
  }
}

// ---- Editor refresh --------------------------------------------------------

/** The fields of the editor form a fix or a reissue changes on the server. */
export type AdvisoryEditableFields = Pick<Cert, 'must_staple' | 'ssl_certificate' | 'ssl_certificate_key'>

export interface AdvisoryRefresh {
  /** What the editor takes over from the server. */
  data: Partial<Cert>
  /** The stored values of the form fields, which unsaved edits are compared with. */
  baseline: AdvisoryEditableFields
}

function hasUnsavedEdit(saved: unknown, shown: unknown) {
  return collectChangedPaths(saved, shown).length > 0
}

/**
 * What the certificate editor takes over after an advisory was fixed, ignored
 * or the certificate reissued. `saved` holds the values of the form fields as
 * they were last loaded or saved.
 *
 * The status of the certificate always follows the server. A form field
 * follows it only while it has no unsaved edit, so a pasted certificate or key
 * is never replaced by what the server stores. The certificate and its key
 * are kept or taken over together: they only work as a pair.
 */
export function advisoryRefresh(
  shown: Partial<AdvisoryEditableFields>,
  saved: Partial<Record<keyof AdvisoryEditableFields, unknown>>,
  fresh: Cert,
): AdvisoryRefresh {
  const data: Partial<Cert> = {
    advisories: fresh.advisories,
    auto_cert: fresh.auto_cert,
    state: fresh.state,
    days_left: fresh.days_left,
    renew_at: fresh.renew_at,
    certificate_info: fresh.certificate_info,
  }
  if (!hasUnsavedEdit(saved.must_staple, shown.must_staple))
    data.must_staple = fresh.must_staple

  const filesEdited = hasUnsavedEdit(saved.ssl_certificate, shown.ssl_certificate)
    || hasUnsavedEdit(saved.ssl_certificate_key, shown.ssl_certificate_key)
  if (!filesEdited) {
    // A reissue replaces the files.
    data.ssl_certificate = fresh.ssl_certificate
    data.ssl_certificate_key = fresh.ssl_certificate_key
  }

  return {
    data,
    baseline: {
      must_staple: fresh.must_staple,
      ssl_certificate: fresh.ssl_certificate,
      ssl_certificate_key: fresh.ssl_certificate_key,
    },
  }
}

// ---- Ignores ---------------------------------------------------------------

/**
 * - `finding`: this advisory for this certificate;
 * - `certificate`: every advisory for this certificate;
 * - `rule`: this advisory for every certificate.
 */
export type AdvisoryIgnoreScope = 'finding' | 'certificate' | 'rule'

/** The scopes a finding can be ignored with; a node finding only rule-wide. */
export function ignoreScopesFor(finding: Pick<CertAdvisoryFinding, 'cert_id'>): AdvisoryIgnoreScope[] {
  return finding.cert_id
    ? ['finding', 'certificate', 'rule']
    : ['rule']
}

export function ignoreScopeLabel(scope: AdvisoryIgnoreScope): string {
  switch (scope) {
    case 'finding':
      return $gettext('This advisory for this certificate')
    case 'certificate':
      return $gettext('Every advisory for this certificate')
    default:
      return $gettext('This advisory for all certificates')
  }
}

export function ignorePayload(
  finding: Pick<CertAdvisoryFinding, 'cert_id' | 'rule_id'>,
  scope: AdvisoryIgnoreScope,
  reason = '',
): CertAdvisoryIgnorePayload {
  const trimmed = reason.trim()
  switch (scope) {
    case 'certificate':
      return { cert_id: finding.cert_id, rule_id: CERT_ADVISORY_RULE_ALL, reason: trimmed }
    case 'rule':
      return { cert_id: 0, rule_id: finding.rule_id, reason: trimmed }
    default:
      return { cert_id: finding.cert_id, rule_id: finding.rule_id, reason: trimmed }
  }
}

export function ignoreScopeOf(ignore: Pick<CertAdvisoryIgnore, 'cert_id' | 'rule_id'>): AdvisoryIgnoreScope {
  if (!ignore.cert_id)
    return 'rule'
  return ignore.rule_id === CERT_ADVISORY_RULE_ALL
    ? 'certificate'
    : 'finding'
}

export interface IgnoredEntry {
  ignore: CertAdvisoryIgnore
  scope: AdvisoryIgnoreScope
  /** Name of the certificate of a certificate scoped ignore. */
  certName: string
  /** Findings the ignore covers right now. */
  findings: CertAdvisoryFinding[]
}

/** The ignores with the findings each covers, newest first. */
export function ignoredEntries(ignores: CertAdvisoryIgnore[], findings: CertAdvisoryFinding[]): IgnoredEntry[] {
  return [...ignores]
    .sort((a, b) => (b.created_at || '').localeCompare(a.created_at || '') || b.id - a.id)
    .map(ignore => {
      const covered = findings.filter(f => f.ignored && f.ignore_id === ignore.id)
      const certName = ignore.cert_id
        ? findings.find(f => f.cert_id === ignore.cert_id && f.cert_name)?.cert_name || `#${ignore.cert_id}`
        : ''
      return {
        ignore,
        scope: ignoreScopeOf(ignore),
        certName,
        findings: covered,
      }
    })
}
