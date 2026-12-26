import { brand } from '../../shared/brand.generated';
import { ConnectorOperatorError, type ConnectorAccount, type ConnectorLifecycleInput, type ConnectorSetupView } from '../../shared/api/client';

export const workerLabel: Record<ConnectorAccount['worker_status'], string> = {
  listener_off: 'Listener is off',
  disabled: 'Connection disabled',
  awaiting_announcement: 'Awaiting worker announcement',
  manifest_received: 'Manifest received',
};

export const authorizationLabel: Record<ConnectorSetupView['authorization'], string> = {
  unmanaged: 'Managed outside Settings',
  unlinked: 'Not linked',
  linked: 'Linked',
  expired: 'Authorization expired',
  reconnect_required: 'Reconnect required',
  revoked: 'Authorization revoked',
};

export const actionLabel: Record<ConnectorLifecycleInput['action'], string> = {
  disable: 'Disable', enable: 'Enable', disconnect: 'Disconnect',
  remove_app: 'Remove app', uninstall: 'Uninstall', purge: 'Purge local state',
};

export function connectorError(error: unknown): string {
  if (!(error instanceof ConnectorOperatorError)) return 'The connector API could not be reached. Try again.';
  switch (error.code) {
    case 'mobile_access_required':
    case 'mobile_access_expired': return 'Mobile approval expired or was revoked. Request access again.';
    case 'mobile_access_busy': return 'Another mobile request is pending or approved. Open Connectors on the host to revoke it.';
    case 'mobile_access_stale': return 'This request changed or expired. Refresh mobile access.';
    case 'mobile_access_unavailable': return 'Mobile access is unavailable on this daemon.';
    case 'connector_ux_invalid': return `Invalid connector metadata${error.path ? ` at ${error.path}` : ''}.`;
    case 'connector_ux_unsupported': return 'This connector uses an unsupported presentation version.';
    case 'connector_guide_required': return 'This package requires a README.md usage guide.';
    case 'connector_guide_invalid': return 'The package README.md is invalid or exceeds 32 KiB.';
    case 'connector_resume_identity_required': return 'Register the agent’s ward and save its agent definition before enabling automatic startup, or uncheck automatic startup for a one-time start.';
    case 'connector_integrity_failed': return 'The installed files changed since import. Review and install a trusted copy before enabling.';
    case 'connector_activation_failed': return 'The worker could not start. Check that its declared runtime is installed and try again.';
    case 'connector_activation_blocked': return 'This connector cannot be enabled in its current state. Refresh its status.';
    case 'connector_archive_too_large': return 'Choose a ZIP file no larger than 18 MiB.';
    case 'connector_archive_invalid': return 'Use a valid ZIP with connector.json and the declared entrypoint inside it. Unpacked files must total 16 MiB or less.';
    case 'connector_git_unavailable': return `${brand.name} could not read that Git repository. Check the URL and repository access.`;
    case 'connector_package_invalid': return 'Use an HTTPS Git URL for a repository with a valid connector.json file.';
    case 'connector_import_conflict': return 'This connector ID already exists, or the review expired.';
    case 'token_required': return 'Set server.api_token in the daemon configuration to manage connectors.';
    case 'loopback_required': return `Open Connectors on the local ${brand.name} daemon to manage connectors.`;
    case 'stale_preview': return 'Connector state changed. Review a new preview before applying.';
    case 'stale_authorization': return 'This setup revision or authorization has expired. Reload setup and try again.';
    case 'account_already_linked': return 'This provider account is already linked to another connection.';
    case 'credential_unavailable': return 'The required credential or platform keyring is unavailable.';
    case 'provider_unavailable': return 'The synthetic provider could not complete authorization.';
    case 'account_mismatch_or_disabled': return 'The connection is disabled or the provider account did not match.';
    case 'operation_blocked': return 'The daemon blocked this operation. Review a new preview.';
    case 'operation_conflict': return 'This operation ID is already bound to a different preview.';
  }
  if (error.status === 401) return 'Enter the current operator token.';
  if (error.status === 404) return 'The connector record could not be found.';
  if (error.status === 400) return 'Check the field values and try again.';
  return 'The connector operation could not be completed. Try again.';
}

export function loopbackAuthorizationURL(value: string): string | undefined {
  try {
    const url = new URL(value);
    if (
      url.protocol === 'http:' && !url.username && !url.password && !url.hash &&
      (/^127(?:\.[0-9]{1,3}){3}$/.test(url.hostname) || url.hostname === '[::1]')
    ) return url.href;
  } catch {
    // The server only issues literal loopback URLs for the synthetic provider.
  }
}

export function activationBlocker(reason?: string): string {
  switch (reason) {
    case 'setup_required': return 'Complete this connector’s setup before starting its worker.';
    case 'operator_managed': return 'This connector requires an operator-managed worker.';
    case 'platform_unsupported': return 'Managed startup is unavailable on this platform.';
    case 'listener_unavailable': return 'The connector worker listener is unavailable.';
    case 'runtime_unavailable': return 'Install the declared runtime before starting this connector.';
    default: return 'This connector needs additional setup or an operator-managed worker before it can start.';
  }
}
export function connectionState(account: ConnectorAccount, appSetup?: string): string {
  if (account.retired) return 'Disconnected';
  if (account.app_paused) return 'Paused';
  if (account.configuration_status === 'incomplete' || appSetup === 'incomplete') return 'Setup required';
  if (account.resume?.state === 'attention_required') return 'Attention required';
  if (account.resume?.state === 'retry_wait') return 'Recovering';
  if (account.resume?.state === 'starting') return 'Starting';
  if (account.resume?.state === 'temporary') return 'Temporary';
  if (account.resume?.desired_enabled && !account.enabled) return 'Stopped';
  if (!account.enabled) return 'Disabled';
  if (account.authorization && !['linked','unmanaged'].includes(account.authorization)) return 'Link account';
  if (account.worker_status === 'listener_off') return 'Listener off';
  if (account.worker_status === 'awaiting_announcement' && account.configuration_status) return 'Waiting for worker';
  return 'Enabled';
}

export const resumeStateLabel: Record<NonNullable<ConnectorAccount['resume']>['state'], string> = {
  stopped: 'Stopped', starting: 'Starting', ready: 'Ready', stopping: 'Stopping',
  retry_wait: 'Recovering', attention_required: 'Attention required', temporary: 'Running temporarily', paused: 'Paused',
};

export function resumeReason(reason?: string): string {
  switch (reason) {
    case 'approval_unavailable': case 'package_changed': return 'Review the package, runtime and assigned agent before starting again.';
    case 'agent_unavailable': return 'The approved agent is no longer available. Choose an eligible agent.';
    case 'previous_worker_owned': return 'Waiting for the previous worker to release its launch.';
    case 'lifecycle_blocked': return 'A lifecycle restriction or unsettled action prevents startup.';
    case 'listener_off': return 'The connector listener is unavailable.';
    case 'worker_interrupted': return 'The previous worker was interrupted.';
    case 'worker_state_unconfirmed': return 'Worker state is being recovered. Refresh or retry startup.';
    case 'worker_start_failed': return 'The worker could not start or stopped unexpectedly.';
    default: return '';
  }
}
