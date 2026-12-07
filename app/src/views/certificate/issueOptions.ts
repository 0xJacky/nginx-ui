import type { AutoCertOptions } from '@/api/auto_cert'
import type { Cert } from '@/api/cert'

/**
 * Options to issue the certificate of an existing record again. "Renew now"
 * in the editor and "Retry" in the list send them as they are, and the
 * reissue of the migration guide starts from them, so the three always reach
 * the same instance and the same record.
 *
 * A record is issued again by the instance it was read from (this instance,
 * or the node selected in the node switcher), the way that instance issued
 * it. Its DNS credential, its ACME account and its node id are ids of that
 * instance and mean something else anywhere else.
 *
 * - A certificate that instance issued for one of its nodes names the node
 *   and the configuration there. The instance validates again and sends the
 *   certificate to its node.
 * - Any other record was issued by that instance for itself, so it validates
 *   again itself. While a node is selected, a new DNS-01 certificate is
 *   validated on the main node by default. That default is for new
 *   certificates: applied here it would make the main node issue a second
 *   certificate with its own credentials and take the renewal over from the
 *   record of the node, hence `verify_on: 'node'`. A certificate the main
 *   node validates for a node is a record of the main node, of the kind
 *   above. The copy the node receives is a synced certificate, which offers
 *   neither a renewal nor a retry, and no record says that another instance
 *   validated it.
 */
export function recordIssueOptions(cert: Cert): AutoCertOptions {
  const isDelegated = !!cert.delegated_node_id
  return {
    name: isDelegated
      ? cert.delegated_config_name || cert.name
      : cert.filename || cert.name,
    delegated_node_id: cert.delegated_node_id || undefined,
    verify_on: isDelegated
      ? undefined
      : 'node',
    domains: cert.domains,
    key_type: cert.key_type,
    challenge_method: cert.challenge_method,
    profile: cert.profile,
    dns_credential_id: cert.dns_credential_id,
    acme_user_id: cert.acme_user_id,
    must_staple: cert.must_staple,
    challenge_config: cert.challenge_config,
    enable_common_name: cert.enable_common_name,
    revoke_old: cert.revoke_old,
  }
}
