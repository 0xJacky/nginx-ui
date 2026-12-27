// Auto-generated notification texts
// Extracted from Go source code notification function calls
/* eslint-disable ts/no-explicit-any */

const notifications: Record<string, { title: () => string, content: (args: any) => string }> = {

  // general module notifications
  'Password File Usage Unknown': {
    title: () => $gettext('Password File Usage Unknown'),
    content: (args: any) => $gettext('Some configuration files could not be read, so nodes that use password file %{file} may not have received its latest change: %{error}', args),
  },
  'Reload Remote Nginx Error': {
    title: () => $gettext('Reload Remote Nginx Error'),
    content: (args: any) => $gettext('Reload Nginx on %{node} failed, response: %{resp}', args),
  },
  'Reload Remote Nginx Success': {
    title: () => $gettext('Reload Remote Nginx Success'),
    content: (args: any) => $gettext('Reload Nginx on %{node} successfully', args),
  },
  'Restart Remote Nginx Error': {
    title: () => $gettext('Restart Remote Nginx Error'),
    content: (args: any) => $gettext('Restart Nginx on %{node} failed, response: %{resp}', args),
  },
  'Restart Remote Nginx Success': {
    title: () => $gettext('Restart Remote Nginx Success'),
    content: (args: any) => $gettext('Restart Nginx on %{node} successfully', args),
  },
  'Access List Reload Failed': {
    title: () => $gettext('Access List Reload Failed'),
    content: (args: any) => $gettext('Access lists %{lists} are stored but not applied, because Nginx could not be reloaded: %{error}', args),
  },
  'Auto Backup Configuration Error': {
    title: () => $gettext('Auto Backup Configuration Error'),
    content: (args: any) => $gettext('Storage configuration validation failed for backup task %{backup_name}, error: %{error}', args),
  },
  'Auto Backup Failed': {
    title: () => $gettext('Auto Backup Failed'),
    content: (args: any) => $gettext('Backup task %{backup_name} failed to execute, error: %{error}', args),
  },
  'Auto Backup Storage Failed': {
    title: () => $gettext('Auto Backup Storage Failed'),
    content: (args: any) => $gettext('Backup task %{backup_name} failed during storage upload, error: %{error}', args),
  },
  'Auto Backup Completed': {
    title: () => $gettext('Auto Backup Completed'),
    content: (args: any) => $gettext('Backup task %{backup_name} completed successfully, file: %{file_path}', args),
  },
  'Auto Backup Retention Skipped': {
    title: () => $gettext('Auto Backup Retention Skipped'),
    content: (args: any) => $gettext('Old backups of task %{backup_name} were not deleted because task %{conflict_names} writes backups with the same file names to the same storage location. Rename one of the tasks or change its storage path.', args),
  },
  'Renew Certificate Success': {
    title: () => $gettext('Renew Certificate Success'),
    content: (args: any) => $gettext('Certificate %{name} renewed successfully', args),
  },
  'Renew Certificate Error': {
    title: () => $gettext('Renew Certificate Error'),
    content: (args: any) => $gettext('Certificate %{name} renewal failed: %{error}', args),
  },
  'DNS-01 plugin unavailable': {
    title: () => $gettext('DNS-01 plugin unavailable'),
    content: (args: any) => $gettext('Certificate %{name} cannot be renewed because no enabled plugin provides the DNS-01 challenge', args),
  },
  'Certificate Expired': {
    title: () => $gettext('Certificate Expired'),
    content: (args: any) => $gettext('Certificate %{name} has expired', args),
  },
  'Certificate Expiration Notice': {
    title: () => $gettext('Certificate Expiration Notice'),
    content: (args: any) => $gettext('Certificate %{name} will expire in 1 day', args),
  },
  'Certificate Expiration Notice_1': {
    title: () => $gettext('Certificate Expiration Notice'),
    content: (args: any) => $gettext('Certificate %{name} will expire in %{days} days', args),
  },
  'Certificate Expiring Soon': {
    title: () => $gettext('Certificate Expiring Soon'),
    content: (args: any) => $gettext('Certificate %{name} will expire in 1 day', args),
  },
  'Certificate Expiring Soon_1': {
    title: () => $gettext('Certificate Expiring Soon'),
    content: (args: any) => $gettext('Certificate %{name} will expire in %{days} days', args),
  },
  'Deploy Certificate Error': {
    title: () => $gettext('Deploy Certificate Error'),
    content: (args: any) => $gettext('Failed to deploy certificate %{cert_name} to %{target_name}: %{error}', args),
  },
  'Certificate Relocated': {
    title: () => $gettext('Certificate Relocated'),
    content: (args: any) => $gettext('Certificate %{name} is now stored in %{path}, point the sites that load %{previous_path} to it', args),
  },
  'Old Certificate Not Revoked': {
    title: () => $gettext('Old Certificate Not Revoked'),
    content: (args: any) => $gettext('The new certificate %{name} was issued, but the old one could not be revoked and may stay valid until it expires: %{error}', args),
  },
  'Sync Certificate Error': {
    title: () => $gettext('Sync Certificate Error'),
    content: (args: any) => $gettext('Sync Certificate %{cert_name} to %{node_name} failed', args),
  },
  'Sync Certificate Success': {
    title: () => $gettext('Sync Certificate Success'),
    content: (args: any) => $gettext('Sync Certificate %{cert_name} to %{node_name} successfully', args),
  },
  'Certificate Cannot Renew': {
    title: () => $gettext('Certificate Cannot Renew'),
    content: (args: any) => $gettext('Certificate %{name} requests OCSP Must-Staple, which Let\'s Encrypt no longer issues', args),
  },
  'Certificate Authority Discontinued': {
    title: () => $gettext('Certificate Authority Discontinued'),
    content: (args: any) => $gettext('Certificate %{name} uses Buypass, which no longer issues certificates', args),
  },
  'Certificate Auto Renewal Disabled': {
    title: () => $gettext('Certificate Auto Renewal Disabled'),
    content: (args: any) => $gettext('Automatic renewal of certificate %{name} is turned off', args),
  },
  'Client Certificate Usage Removed': {
    title: () => $gettext('Client Certificate Usage Removed'),
    content: (args: any) => $gettext('Certificate %{name} is an upstream client certificate, but its CA no longer issues client authentication', args),
  },
  'Certificate Validation Unavailable': {
    title: () => $gettext('Certificate Validation Unavailable'),
    content: (args: any) => $gettext('No enabled plugin provides the DNS provider %{provider} of certificate %{name}', args),
  },
  'Certificate Validation Unavailable_1': {
    title: () => $gettext('Certificate Validation Unavailable'),
    content: (args: any) => $gettext('The DNS credential of certificate %{name} is missing', args),
  },
  'Certificate Renewal Interval Too Long': {
    title: () => $gettext('Certificate Renewal Interval Too Long'),
    content: (args: any) => $gettext('The renewal interval of %{days} days is too long for the %{validity} day certificates Let\'s Encrypt issues from %{date}', args),
  },
  'Certificate Renewal Too Frequent': {
    title: () => $gettext('Certificate Renewal Too Frequent'),
    content: (args: any) => $gettext('Certificates renew %{days} days after they were issued, which can run into the Let\'s Encrypt rate limits', args),
  },
  'Sync Password File Success': {
    title: () => $gettext('Sync Password File Success'),
    content: (args: any) => $gettext('Password file %{file} is up to date on %{node} again', args),
  },
  'Sync Password File Error': {
    title: () => $gettext('Sync Password File Error'),
    content: (args: any) => $gettext('Password file %{file} could not be updated on %{node}. Removed users and old passwords may still work there until a retry succeeds: %{error}', args),
  },
  'Sync Config Error': {
    title: () => $gettext('Sync Config Error'),
    content: (args: any) => $gettext('Sync config %{config_name} to %{node_name} failed', args),
  },
  'Sync Config Error_1': {
    title: () => $gettext('Sync Config Error'),
    content: (args: any) => $gettext('User %{user_name} failed to sync config %{config_name} to %{node_name}', args),
  },
  'Sync Config Success': {
    title: () => $gettext('Sync Config Success'),
    content: (args: any) => $gettext('Sync config %{config_name} to %{node_name} successfully', args),
  },
  'Sync Config Success_1': {
    title: () => $gettext('Sync Config Success'),
    content: (args: any) => $gettext('User %{user_name} synced config %{config_name} to %{node_name} successfully', args),
  },
  'Rename Remote Config Error': {
    title: () => $gettext('Rename Remote Config Error'),
    content: (args: any) => $gettext('Rename %{orig_path} to %{new_path} on %{node_name} failed', args),
  },
  'Rename Remote Config Success': {
    title: () => $gettext('Rename Remote Config Success'),
    content: (args: any) => $gettext('Rename %{orig_path} to %{new_path} on %{node_name} successfully', args),
  },
  'Delete Remote Config Error': {
    title: () => $gettext('Delete Remote Config Error'),
    content: (args: any) => $gettext('Delete %{path} on %{node_name} failed', args),
  },
  'Delete Remote Config Success': {
    title: () => $gettext('Delete Remote Config Success'),
    content: (args: any) => $gettext('Delete %{path} on %{node_name} successfully', args),
  },
  'Auto Sync Namespace Error': {
    title: () => $gettext('Auto Sync Namespace Error'),
    content: (args: any) => $gettext('Auto sync of namespace %{namespace} finished with %{failed} failed items', args),
  },
  'External Notification Test': {
    title: () => $gettext('External Notification Test'),
    content: (args: any) => $gettext('This is a test message sent at %{timestamp} from Nginx UI.', args),
  },
  'DNS-01 plugin unavailable_1': {
    title: () => $gettext('DNS-01 plugin unavailable'),
    content: (args: any) => $gettext('Certificates using the DNS-01 challenge cannot be renewed until the DNS-01 plugin is installed.', args),
  },
  'Plugins updated automatically': {
    title: () => $gettext('Plugins updated automatically'),
    content: (args: any) => $gettext('Updated automatically: %{plugins}', args),
  },
  'Plugin updates available': {
    title: () => $gettext('Plugin updates available'),
    content: (args: any) => $gettext('Updates are available for %{plugins}', args),
  },
  'Certificate Paths Migrated': {
    title: () => $gettext('Certificate Paths Migrated'),
    content: (args: any) => $gettext('Automatically migrated certificate paths for %{sites} sites', args),
  },
  'Certificate Configuration Mismatch': {
    title: () => $gettext('Certificate Configuration Mismatch'),
    content: (args: any) => $gettext('Site %{site} is not using the certificate path managed by Nginx UI', args),
  },
  'Certificate Path Migration Failed': {
    title: () => $gettext('Certificate Path Migration Failed'),
    content: (args: any) => $gettext('Automatic certificate path migration failed for site %{site}: %{error}', args),
  },
  'Delete Remote Site Error': {
    title: () => $gettext('Delete Remote Site Error'),
    content: (args: any) => $gettext('Delete site %{name} from %{node} failed', args),
  },
  'Delete Remote Site Success': {
    title: () => $gettext('Delete Remote Site Success'),
    content: (args: any) => $gettext('Delete site %{name} from %{node} successfully', args),
  },
  'Disable Remote Site Error': {
    title: () => $gettext('Disable Remote Site Error'),
    content: (args: any) => $gettext('Disable site %{name} from %{node} failed', args),
  },
  'Disable Remote Site Success': {
    title: () => $gettext('Disable Remote Site Success'),
    content: (args: any) => $gettext('Disable site %{name} from %{node} successfully', args),
  },
  'Enable Remote Site Error': {
    title: () => $gettext('Enable Remote Site Error'),
    content: (args: any) => $gettext('Enable site %{name} on %{node} failed', args),
  },
  'Enable Remote Site Success': {
    title: () => $gettext('Enable Remote Site Success'),
    content: (args: any) => $gettext('Enable site %{name} on %{node} successfully', args),
  },
  'Enable Remote Site Maintenance Error': {
    title: () => $gettext('Enable Remote Site Maintenance Error'),
    content: (args: any) => $gettext('Enable site %{name} maintenance on %{node} failed', args),
  },
  'Enable Remote Site Maintenance Success': {
    title: () => $gettext('Enable Remote Site Maintenance Success'),
    content: (args: any) => $gettext('Enable site %{name} maintenance on %{node} successfully', args),
  },
  'Disable Remote Site Maintenance Error': {
    title: () => $gettext('Disable Remote Site Maintenance Error'),
    content: (args: any) => $gettext('Disable site %{name} maintenance on %{node} failed', args),
  },
  'Disable Remote Site Maintenance Success': {
    title: () => $gettext('Disable Remote Site Maintenance Success'),
    content: (args: any) => $gettext('Disable site %{name} maintenance on %{node} successfully', args),
  },
  'Rename Remote Site Error': {
    title: () => $gettext('Rename Remote Site Error'),
    content: (args: any) => $gettext('Rename site %{name} to %{new_name} on %{node} failed', args),
  },
  'Rename Remote Site Success': {
    title: () => $gettext('Rename Remote Site Success'),
    content: (args: any) => $gettext('Rename site %{name} to %{new_name} on %{node} successfully', args),
  },
  'Save Remote Site Error': {
    title: () => $gettext('Save Remote Site Error'),
    content: (args: any) => $gettext('Save site %{name} to %{node} failed', args),
  },
  'Save Remote Site Success': {
    title: () => $gettext('Save Remote Site Success'),
    content: (args: any) => $gettext('Site %{name} is saved to %{node} and applied', args),
  },
  'Remote Site Reload Pending': {
    title: () => $gettext('Remote Site Reload Pending'),
    content: (args: any) => $gettext('Site %{name} is saved to %{node} but not live yet, reload Nginx on the node to apply it', args),
  },
  'Save Remote Site Success_1': {
    title: () => $gettext('Save Remote Site Success'),
    content: (args: any) => $gettext('Save site %{name} to %{node} successfully', args),
  },
  'Site Health Check Failed': {
    title: () => $gettext('Site Health Check Failed'),
    content: (args: any) => $gettext('Site %{site} on node %{node} failed its health check for %{failure_count} consecutive attempts: %{error}', args),
  },
  'Site Health Check Recovered': {
    title: () => $gettext('Site Health Check Recovered'),
    content: (args: any) => $gettext('Site %{site} on node %{node} recovered. Target: %{target}', args),
  },
  'Delete Remote Stream Error': {
    title: () => $gettext('Delete Remote Stream Error'),
    content: (args: any) => $gettext('Delete stream %{name} from %{node} failed', args),
  },
  'Delete Remote Stream Success': {
    title: () => $gettext('Delete Remote Stream Success'),
    content: (args: any) => $gettext('Delete stream %{name} from %{node} successfully', args),
  },
  'Disable Remote Stream Error': {
    title: () => $gettext('Disable Remote Stream Error'),
    content: (args: any) => $gettext('Disable stream %{name} from %{node} failed', args),
  },
  'Disable Remote Stream Success': {
    title: () => $gettext('Disable Remote Stream Success'),
    content: (args: any) => $gettext('Disable stream %{name} from %{node} successfully', args),
  },
  'Enable Remote Stream Error': {
    title: () => $gettext('Enable Remote Stream Error'),
    content: (args: any) => $gettext('Enable stream %{name} on %{node} failed', args),
  },
  'Enable Remote Stream Success': {
    title: () => $gettext('Enable Remote Stream Success'),
    content: (args: any) => $gettext('Enable stream %{name} on %{node} successfully', args),
  },
  'Rename Remote Stream Error': {
    title: () => $gettext('Rename Remote Stream Error'),
    content: (args: any) => $gettext('Rename stream %{name} to %{new_name} on %{node} failed', args),
  },
  'Rename Remote Stream Success': {
    title: () => $gettext('Rename Remote Stream Success'),
    content: (args: any) => $gettext('Rename stream %{name} to %{new_name} on %{node} successfully', args),
  },
  'Save Remote Stream Error': {
    title: () => $gettext('Save Remote Stream Error'),
    content: (args: any) => $gettext('Save stream %{name} to %{node} failed', args),
  },
  'Save Remote Stream Success': {
    title: () => $gettext('Save Remote Stream Success'),
    content: (args: any) => $gettext('Stream %{name} is saved to %{node} and applied', args),
  },
  'Remote Stream Reload Pending': {
    title: () => $gettext('Remote Stream Reload Pending'),
    content: (args: any) => $gettext('Stream %{name} is saved to %{node} but not live yet, reload Nginx on the node to apply it', args),
  },
  'Save Remote Stream Success_1': {
    title: () => $gettext('Save Remote Stream Success'),
    content: (args: any) => $gettext('Save stream %{name} to %{node} successfully', args),
  },
  'Convert Remote Upstream Error': {
    title: () => $gettext('Convert Remote Upstream Error'),
    content: (args: any) => $gettext('Convert upstream %{upstream} of site %{site} on %{node} failed', args),
  },
  'Convert Remote Upstream Success': {
    title: () => $gettext('Convert Remote Upstream Success'),
    content: (args: any) => $gettext('Convert upstream %{upstream} of site %{site} on %{node} successfully', args),
  },
  'All Recovery Codes Have Been Used': {
    title: () => $gettext('All Recovery Codes Have Been Used'),
    content: (args: any) => $gettext('Please generate new recovery codes in the preferences immediately to prevent lockout.', args),
  },
}

export default notifications
