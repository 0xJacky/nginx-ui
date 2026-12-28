import type { CertificateUsage } from '@/api/cert'
import { http } from '@uozi-admin/request'

/** Advisories the backend knows about. Stored in ignores, so they are stable. */
export type CertAdvisoryRuleId
  = | 'must_staple_unsupported'
    | 'ca_discontinued'
    | 'auto_renewal_disabled'
    | 'client_auth_eku_removed'
    | 'validation_unavailable'
    | 'renewal_interval_too_long'
    | 'renew_after_issuance_too_short'

/** Rule id of an ignore that covers every advisory of one certificate. */
export const CERT_ADVISORY_RULE_ALL = '*'

export type CertAdvisorySeverity = 'error' | 'warning'

/**
 * How a finding is resolved: `auto` by the fix endpoint, `guided` by a change
 * the user makes elsewhere in Nginx UI, `manual` outside Nginx UI.
 */
export type CertAdvisoryFix = 'auto' | 'guided' | 'manual'

/** `certificate` rules report per certificate, `node` rules with cert id 0. */
export type CertAdvisoryScope = 'certificate' | 'node'

/** `upcoming` until the change takes effect. */
export type CertAdvisoryState = 'active' | 'upcoming'

/** Certificate authorities the rules know about. */
export type CertAdvisoryCA = 'letsencrypt' | 'zerossl' | 'google_trust_services' | 'buypass' | 'other'

export interface CertAdvisoryStage {
  validity_days: number
  effective_from: string
}

export interface CertAdvisoryCAChange {
  ca: CertAdvisoryCA
  effective_from: string
}

export interface CertAdvisoryRule {
  id: CertAdvisoryRuleId
  scope: CertAdvisoryScope
  severity: CertAdvisorySeverity
  fix: CertAdvisoryFix
  /** Null for rules that do not depend on a date. */
  effective_from: string | null
  stages: CertAdvisoryStage[]
  /** Dates of the change per certificate authority when they differ. */
  cas?: CertAdvisoryCAChange[]
}

/** Details of a finding; which keys are set depends on the rule. */
export interface CertAdvisoryDetails {
  /** must_staple_unsupported, ca_discontinued, client_auth_eku_removed */
  ca?: CertAdvisoryCA
  ca_dir?: string
  /** client_auth_eku_removed: configurations that use the certificate as a client certificate. */
  used_by?: CertificateUsage[]
  /** client_auth_eku_removed: null when the current certificate could not be read. */
  leaf_has_client_auth?: boolean | null
  /** validation_unavailable */
  reason?: 'dns_credential_missing' | 'dns_provider_unavailable'
  challenge_method?: string
  dns_credential_id?: number
  provider_code?: string
  /** renewal_interval_too_long */
  threshold_days?: number
  max_threshold_days?: number
  validity_days?: number
  stage_date?: string
  /** renew_after_issuance_too_short */
  renew_after_days?: number
  min_renew_after_days?: number
  /** Rules about the node: the certificates it concerns. */
  cert_ids?: number[]
}

/** One rule that applies to one certificate, or to the node when cert_id is 0. */
export interface CertAdvisoryFinding {
  cert_id: number
  cert_name: string
  rule_id: CertAdvisoryRuleId
  severity: CertAdvisorySeverity
  state: CertAdvisoryState
  effective_from: string | null
  fix: CertAdvisoryFix
  ignored: boolean
  /** The ignore covering the finding, 0 when none does. */
  ignore_id: number
  details: CertAdvisoryDetails
}

/**
 * Silences advisories until removed:
 * - cert_id and rule_id: one rule of one certificate;
 * - cert_id and rule_id "*": every rule of that certificate;
 * - cert_id 0 and rule_id: that rule for every certificate.
 */
export interface CertAdvisoryIgnore {
  id: number
  cert_id: number
  rule_id: CertAdvisoryRuleId | typeof CERT_ADVISORY_RULE_ALL
  reason: string
  user_id: number
  created_at: string
}

export interface CertAdvisoryCounts {
  /** Findings no ignore covers. */
  needs_action: number
  /** Findings an ignore covers. */
  ignored: number
}

export interface CertAdvisoriesResponse {
  rules: CertAdvisoryRule[]
  findings: CertAdvisoryFinding[]
  ignores: CertAdvisoryIgnore[]
  counts: CertAdvisoryCounts
}

export interface CertAdvisoryIgnorePayload {
  cert_id: number
  rule_id: CertAdvisoryIgnore['rule_id']
  reason: string
}

export interface CertAdvisoryFixResult {
  /** The certificate has to be issued again for the fix to take effect. */
  reissue_required: boolean
}

const certAdvisory = {
  /** Ignored findings are only listed with includeIgnored, the counts always cover both. */
  get_list(includeIgnored = false): Promise<CertAdvisoriesResponse> {
    return http.get('/cert_advisories', {
      params: includeIgnored
        ? { include_ignored: true }
        : undefined,
    })
  },
  add_ignore(payload: CertAdvisoryIgnorePayload): Promise<CertAdvisoryIgnore> {
    return http.post('/cert_advisories/ignores', payload)
  },
  remove_ignore(id: number): Promise<void> {
    return http.delete(`/cert_advisories/ignores/${id}`)
  },
  /** Applies the automatic fix of an advisory the certificate currently has. */
  fix(certId: number, ruleId: CertAdvisoryRuleId): Promise<CertAdvisoryFixResult> {
    return http.post(`/certs/${certId}/advisories/${ruleId}/fix`)
  },
}

export default certAdvisory
