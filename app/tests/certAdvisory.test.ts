import type { Cert } from '../src/api/cert'
import type { CertAdvisoryFinding, CertAdvisoryIgnore, CertAdvisoryRule } from '../src/api/cert_advisory'
import { describe, expect, test } from 'bun:test'

function interpolate(message: string, args?: Record<string, unknown>) {
  return message.replace(/%\{(\w+)\}/g, (_, key: string) => String(args?.[key] ?? `%{${key}}`))
}
Object.assign(globalThis, {
  $gettext: interpolate,
  $ngettext: (singular: string, plural: string, count: number, args?: Record<string, unknown>) =>
    interpolate(count === 1
      ? singular
      : plural, args),
})

const {
  advisoryDocsUrl,
  advisoryRefresh,
  advisoryTitle,
  advisoryTodo,
  advisoryWhy,
  findingStateLabel,
  findingTextParams,
  formatAdvisoryDate,
  groupFindings,
  guidedAction,
  ignoredEntries,
  ignorePayload,
  ignoreScopeLabel,
  ignoreScopeOf,
  ignoreScopesFor,
  reissueOptions,
  worstSeverity,
} = await import('../src/views/certificate/certAdvisory')

// The rules as GET /cert_advisories lists them.
const rules: CertAdvisoryRule[] = [
  {
    id: 'must_staple_unsupported',
    scope: 'certificate',
    severity: 'error',
    fix: 'auto',
    effective_from: '2025-05-07T00:00:00Z',
    stages: [],
  },
  {
    id: 'ca_discontinued',
    scope: 'certificate',
    severity: 'error',
    fix: 'guided',
    effective_from: '2025-10-31T00:00:00Z',
    stages: [],
  },
  {
    id: 'auto_renewal_disabled',
    scope: 'certificate',
    severity: 'warning',
    fix: 'auto',
    effective_from: null,
    stages: [],
  },
  {
    id: 'client_auth_eku_removed',
    scope: 'certificate',
    severity: 'warning',
    fix: 'manual',
    effective_from: '2025-10-14T00:00:00Z',
    stages: [],
  },
  {
    id: 'validation_unavailable',
    scope: 'certificate',
    severity: 'warning',
    fix: 'guided',
    effective_from: null,
    stages: [],
  },
  {
    id: 'renewal_interval_too_long',
    scope: 'node',
    severity: 'warning',
    fix: 'guided',
    effective_from: '2027-02-10T00:00:00Z',
    stages: [],
  },
  {
    id: 'renew_after_issuance_too_short',
    scope: 'node',
    severity: 'warning',
    fix: 'guided',
    effective_from: null,
    stages: [],
  },
]

function finding(overrides: Partial<CertAdvisoryFinding>): CertAdvisoryFinding {
  return {
    cert_id: 1,
    cert_name: 'a.example.com',
    rule_id: 'auto_renewal_disabled',
    severity: 'warning',
    state: 'active',
    effective_from: null,
    fix: 'auto',
    ignored: false,
    ignore_id: 0,
    details: {},
    ...overrides,
  }
}

describe('grouping', () => {
  test('groups by rule, errors first, ignored findings left out', () => {
    const groups = groupFindings([
      finding({
        cert_id: 0,
        cert_name: '',
        rule_id: 'renewal_interval_too_long',
        state: 'upcoming',
        fix: 'guided',
      }),
      finding({ cert_id: 2, cert_name: 'b.example.com' }),
      finding({ cert_id: 1, cert_name: 'a.example.com' }),
      finding({ cert_id: 3, rule_id: 'must_staple_unsupported', severity: 'error' }),
      finding({
        cert_id: 4,
        rule_id: 'client_auth_eku_removed',
        ignored: true,
        ignore_id: 7,
      }),
    ], rules)

    expect(groups.map(group => group.ruleId)).toEqual([
      'must_staple_unsupported',
      'auto_renewal_disabled',
      'renewal_interval_too_long',
    ])
    expect(groups[0].rule?.fix).toBe('auto')
    expect(groups[1].findings.map(f => f.cert_name)).toEqual(['a.example.com', 'b.example.com'])
  })

  test('a rule that already applies comes before one that is upcoming', () => {
    const groups = groupFindings([
      finding({ rule_id: 'client_auth_eku_removed', state: 'upcoming' }),
      finding({ rule_id: 'validation_unavailable', state: 'active' }),
    ], rules)
    expect(groups.map(group => group.ruleId)).toEqual(['validation_unavailable', 'client_auth_eku_removed'])
  })

  test('active findings come first inside a group', () => {
    const [group] = groupFindings([
      finding({
        cert_id: 1,
        cert_name: 'a',
        rule_id: 'client_auth_eku_removed',
        state: 'upcoming',
      }),
      finding({
        cert_id: 2,
        cert_name: 'b',
        rule_id: 'client_auth_eku_removed',
        state: 'active',
      }),
    ], rules)
    expect(group.findings.map(f => f.cert_name)).toEqual(['b', 'a'])
  })

  test('the worst severity wins', () => {
    expect(worstSeverity([])).toBeUndefined()
    expect(worstSeverity([
      { severity: 'warning' },
    ])).toBe('warning')
    expect(worstSeverity([
      { severity: 'warning' },
      { severity: 'error' },
    ])).toBe('error')
  })
})

describe('dates and links', () => {
  test('dates are formatted for the language and keep the UTC day', () => {
    expect(formatAdvisoryDate('2025-05-07T00:00:00Z', 'en')).toBe('May 7, 2025')
    expect(formatAdvisoryDate('2025-05-07T00:00:00Z', 'zh_CN')).toBe('2025年5月7日')
    expect(formatAdvisoryDate('2027-02-10', 'en')).toBe('Feb 10, 2027')
    expect(formatAdvisoryDate(null, 'en')).toBe('')
    expect(formatAdvisoryDate('soon', 'en')).toBe('soon')
  })

  test('docs links point to the section of the rule in the language of the UI', () => {
    expect(advisoryDocsUrl('must_staple_unsupported', 'en'))
      .toBe('https://nginxui.com/guide/cert-migration#must-staple-unsupported')
    expect(advisoryDocsUrl('renewal_interval_too_long', 'zh_CN'))
      .toBe('https://nginxui.com/zh_CN/guide/cert-migration#renewal-interval-too-long')
    expect(advisoryDocsUrl('ca_discontinued', 'zh_TW'))
      .toBe('https://nginxui.com/zh_TW/guide/cert-migration#ca-discontinued')
    expect(advisoryDocsUrl('ca_discontinued', 'ja_JP'))
      .toBe('https://nginxui.com/guide/cert-migration#ca-discontinued')
  })

  test('the state names the date', () => {
    expect(findingStateLabel({ state: 'active', effective_from: '2025-05-07T00:00:00Z' }, 'en')).toBe('Active since May 7, 2025')
    expect(findingStateLabel({ state: 'active', effective_from: null }, 'en')).toBe('Active')
    expect(findingStateLabel({ state: 'upcoming', effective_from: '2026-02-11T00:00:00Z' }, 'en')).toBe('Takes effect on Feb 11, 2026')
  })
})

describe('texts', () => {
  test('every known rule has a title, a reason and a next step', () => {
    for (const rule of rules) {
      expect(advisoryTitle(rule.id)).not.toBe(rule.id)
      expect(advisoryWhy(rule.id)).not.toBe('')
      expect(advisoryTodo(rule.id)).not.toBe('')
    }
    expect(advisoryTitle('future_rule')).toBe('future_rule')
  })

  test('the renewal threshold advisory carries the numbers of the stage', () => {
    const params = findingTextParams(finding({
      cert_id: 0,
      rule_id: 'renewal_interval_too_long',
      effective_from: '2027-02-10T00:00:00Z',
      details: {
        threshold_days: 40,
        max_threshold_days: 32,
        validity_days: 64,
        stage_date: '2027-02-10',
        cert_ids: [1, 2],
      },
    }), 'en')
    expect(params).toEqual({ date: 'Feb 10, 2027', validityDays: 64, maxThresholdDays: 32 })
    expect(advisoryWhy('renewal_interval_too_long', params)).toContain('valid for 64 days')
    expect(advisoryTodo('renewal_interval_too_long', params)).toContain('32 days or less')
  })

  test('the renewal after issuance advisory carries the configured days', () => {
    const params = findingTextParams(finding({
      cert_id: 0,
      rule_id: 'renew_after_issuance_too_short',
      details: {
        renew_after_days: 3,
        min_renew_after_days: 7,
        cert_ids: [1],
      },
    }), 'en')
    expect(params).toEqual({ renewAfterDays: 3, minRenewAfterDays: 7 })
    expect(advisoryWhy('renew_after_issuance_too_short', params)).toContain('renew 3 days after')
    expect(advisoryTodo('renew_after_issuance_too_short', params)).toContain('7 days or more, or to 0')
  })
})

describe('actions', () => {
  test('guided findings lead to the page that fixes them', () => {
    expect(guidedAction(finding({ rule_id: 'ca_discontinued', cert_id: 5 }))?.to).toBe('/certificates/5')
    expect(guidedAction(finding({
      rule_id: 'validation_unavailable',
      details: { reason: 'dns_credential_missing' },
    }))?.to)
      .toBe('/dns/credentials')
    expect(guidedAction(finding({
      rule_id: 'validation_unavailable',
      details: { reason: 'dns_provider_unavailable' },
    }))?.to)
      .toBe('/system/plugins')
    expect(guidedAction(finding({ rule_id: 'renewal_interval_too_long', cert_id: 0 }))?.to)
      .toEqual({
        path: '/preference',
        query: { tab: 'cert' },
      })
    expect(guidedAction(finding({ rule_id: 'renew_after_issuance_too_short', cert_id: 0 }))?.to)
      .toEqual({
        path: '/preference',
        query: { tab: 'cert' },
      })
    expect(guidedAction(finding({ rule_id: 'client_auth_eku_removed' }))).toBeUndefined()
  })

  test('a reissue keeps the certificate settings but drops OCSP Must Staple', () => {
    const options = reissueOptions({
      name: 'a.example.com',
      filename: 'a.example.com',
      domains: ['a.example.com'],
      key_type: 'P256',
      challenge_method: 'dns01',
      dns_credential_id: 3,
      acme_user_id: 2,
      must_staple: true,
      revoke_old: true,
    } as Cert)
    expect(options.must_staple).toBe(false)
    expect(options.name).toBe('a.example.com')
    expect(options.dns_credential_id).toBe(3)
    expect(options.revoke_old).toBe(true)
    expect(options.delegated_node_id).toBeUndefined()

    const delegated = reissueOptions({
      name: 'b.example.com',
      filename: 'b_local',
      delegated_node_id: 4,
      delegated_config_name: 'b.conf',
      domains: ['b.example.com'],
    } as Cert)
    expect(delegated.name).toBe('b.conf')
    expect(delegated.delegated_node_id).toBe(4)
  })

  test('a reissue asks the server to keep the automatic renewal state', () => {
    // Renewal the user switched off, or paused with its site, must not come
    // back on because the certificate was issued again.
    for (const auto_cert of [-1, -2, 1]) {
      const options = reissueOptions({
        name: 'a.example.com',
        filename: 'a.example.com',
        domains: ['a.example.com'],
        auto_cert,
        must_staple: true,
      } as Cert)
      expect(options.keep_renewal_state).toBe(true)
      // The issue websocket sends the options as they are.
      expect(JSON.parse(JSON.stringify(options)).keep_renewal_state).toBe(true)
    }
  })

  test('a reissue runs where the certificate record is', () => {
    // With a node selected, the issue dialog sends a DNS-01 request to the
    // main node unless verify_on is 'node'. The main node would store a new
    // record for it, with automatic renewal on.
    const onNode = reissueOptions({
      name: 'a.example.com',
      filename: 'a.example.com',
      domains: ['a.example.com'],
      challenge_method: 'dns01',
      dns_credential_id: 3,
      auto_cert: -1,
      must_staple: true,
    } as Cert)
    expect(onNode.verify_on).toBe('node')
    expect(onNode.delegated_node_id).toBeUndefined()

    // A certificate the main node issued for a node is reissued by the main node.
    const delegated = reissueOptions({
      name: 'b.example.com',
      filename: 'node:4/b.conf',
      delegated_node_id: 4,
      delegated_config_name: 'b.conf',
      domains: ['b.example.com'],
      challenge_method: 'dns01',
    } as Cert)
    expect(delegated.verify_on).toBeUndefined()
    expect(delegated.delegated_node_id).toBe(4)
  })
})

describe('editor refresh after an advisory changed', () => {
  // The record as the editor loaded it, and as the server returns it later.
  const loaded = {
    must_staple: true,
    ssl_certificate: 'CERT-1',
    ssl_certificate_key: 'KEY-1',
  }
  function serverCert(patch: Partial<Cert> = {}): Cert {
    return {
      id: 1,
      auto_cert: -1,
      state: 'manual',
      advisories: [],
      ...loaded,
      ...patch,
    } as unknown as Cert
  }

  test('an unsaved certificate and key survive an ignore', () => {
    // Pasted a certificate renewed elsewhere, then clicked Ignore before saving.
    const shown = { ...loaded, ssl_certificate: 'PASTED-CERT', ssl_certificate_key: 'PASTED-KEY' }
    const refresh = advisoryRefresh(shown, loaded, serverCert())

    expect('ssl_certificate' in refresh.data).toBe(false)
    expect('ssl_certificate_key' in refresh.data).toBe(false)
    const page = {
      ...shown,
      ...refresh.data,
    }
    expect(page.ssl_certificate).toBe('PASTED-CERT')
    expect(page.ssl_certificate_key).toBe('PASTED-KEY')
    // The save bar still lists the edits: the baseline is what the server stores.
    expect(refresh.baseline.ssl_certificate).toBe('CERT-1')
    expect(refresh.baseline.ssl_certificate_key).toBe('KEY-1')
    // The advisory state itself is taken over.
    expect(refresh.data.advisories).toEqual([])
    expect(refresh.data.auto_cert).toBe(-1)
  })

  test('an edited certificate keeps the key it was shown with', () => {
    const shown = { ...loaded, ssl_certificate: 'PASTED-CERT' }
    const refresh = advisoryRefresh(shown, loaded, serverCert({ ssl_certificate: 'CERT-2', ssl_certificate_key: 'KEY-2' }))

    const page = {
      ...shown,
      ...refresh.data,
    }
    expect(page.ssl_certificate).toBe('PASTED-CERT')
    expect(page.ssl_certificate_key).toBe('KEY-1')
    expect(refresh.baseline.ssl_certificate).toBe('CERT-2')
    expect(refresh.baseline.ssl_certificate_key).toBe('KEY-2')
  })

  test('untouched files follow a reissue', () => {
    const refresh = advisoryRefresh({ ...loaded }, loaded, serverCert({
      must_staple: false,
      ssl_certificate: 'CERT-2',
      ssl_certificate_key: 'KEY-2',
    }))

    expect(refresh.data.ssl_certificate).toBe('CERT-2')
    expect(refresh.data.ssl_certificate_key).toBe('KEY-2')
    expect(refresh.data.must_staple).toBe(false)
    expect(refresh.baseline).toEqual({ must_staple: false, ssl_certificate: 'CERT-2', ssl_certificate_key: 'KEY-2' })
  })

  test('files that were never loaded count as untouched', () => {
    const refresh = advisoryRefresh({ ssl_certificate: '' }, {}, serverCert())
    expect(refresh.data.ssl_certificate).toBe('CERT-1')
    expect(refresh.data.ssl_certificate_key).toBe('KEY-1')
  })

  test('a file the server no longer returns resets the page and the baseline', () => {
    // The certificate file became unreadable: the API leaves the field out.
    const refresh = advisoryRefresh({ ...loaded }, loaded, serverCert({ ssl_certificate: undefined }))
    expect('ssl_certificate' in refresh.data).toBe(true)
    expect(refresh.data.ssl_certificate).toBeUndefined()
    // The baseline carries the key, so the editor does not keep the old text
    // as saved and report an edit nobody made.
    expect('ssl_certificate' in refresh.baseline).toBe(true)
    expect({
      ...loaded,
      ...refresh.baseline,
    }.ssl_certificate).toBeUndefined()
  })

  test('an unsaved OCSP Must Staple switch is kept, an untouched one follows the fix', () => {
    const edited = advisoryRefresh({ ...loaded, must_staple: false }, loaded, serverCert({ must_staple: true }))
    expect('must_staple' in edited.data).toBe(false)
    expect(edited.baseline.must_staple).toBe(true)

    const untouched = advisoryRefresh({ ...loaded }, loaded, serverCert({ must_staple: false }))
    expect(untouched.data.must_staple).toBe(false)
    expect(untouched.baseline.must_staple).toBe(false)
  })
})

describe('ignores', () => {
  test('a node finding can only be ignored for every certificate', () => {
    expect(ignoreScopesFor({ cert_id: 1 })).toEqual(['finding', 'certificate', 'rule'])
    expect(ignoreScopesFor({ cert_id: 0 })).toEqual(['rule'])
  })

  test('each scope sends its own payload', () => {
    const target = { cert_id: 1, rule_id: 'must_staple_unsupported' as const }
    expect(ignorePayload(target, 'finding', '  by hand ')).toEqual({ cert_id: 1, rule_id: 'must_staple_unsupported', reason: 'by hand' })
    expect(ignorePayload(target, 'certificate')).toEqual({ cert_id: 1, rule_id: '*', reason: '' })
    expect(ignorePayload(target, 'rule')).toEqual({ cert_id: 0, rule_id: 'must_staple_unsupported', reason: '' })
  })

  test('the scope of a stored ignore follows its keys', () => {
    expect(ignoreScopeOf({ cert_id: 1, rule_id: 'auto_renewal_disabled' })).toBe('finding')
    expect(ignoreScopeOf({ cert_id: 1, rule_id: '*' })).toBe('certificate')
    expect(ignoreScopeOf({ cert_id: 0, rule_id: 'renewal_interval_too_long' })).toBe('rule')
    expect(ignoreScopeLabel('rule')).toBe('This advisory for all certificates')
  })

  test('ignored entries list the findings they hide, newest first', () => {
    const ignores: CertAdvisoryIgnore[] = [
      {
        id: 1,
        cert_id: 1,
        rule_id: 'auto_renewal_disabled',
        reason: 'renewed by hand',
        user_id: 9,
        created_at: '2026-12-01T10:00:00Z',
      },
      {
        id: 2,
        cert_id: 0,
        rule_id: 'renewal_interval_too_long',
        reason: '',
        user_id: 9,
        created_at: '2026-12-05T10:00:00Z',
      },
      {
        id: 3,
        cert_id: 8,
        rule_id: '*',
        reason: '',
        user_id: 9,
        created_at: '2026-11-01T10:00:00Z',
      },
    ]
    const entries = ignoredEntries(ignores, [
      finding({
        cert_id: 1,
        cert_name: 'a.example.com',
        ignored: true,
        ignore_id: 1,
      }),
      finding({
        cert_id: 0,
        cert_name: '',
        rule_id: 'renewal_interval_too_long',
        ignored: true,
        ignore_id: 2,
      }),
    ])
    expect(entries.map(entry => entry.ignore.id)).toEqual([2, 1, 3])
    expect(entries.map(entry => entry.scope)).toEqual(['rule', 'finding', 'certificate'])
    expect(entries[1].certName).toBe('a.example.com')
    expect(entries[1].findings).toHaveLength(1)
    // A certificate whose advisories all went away is still named.
    expect(entries[2].certName).toBe('#8')
    expect(entries[2].findings).toHaveLength(0)
  })
})
