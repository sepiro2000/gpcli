import { setTimeout as sleep } from 'node:timers/promises';
import { check, CliError, asError, conflict, EXIT } from './errors.js';
import { digest, pin } from './files.js';
import { confirmPackage } from './publish.js';
import { production, type Manifest } from './schema.js';
import { PlayClient, segment, uncertain } from './transport.js';

export function requiredPermissions(manifest: Manifest, includeDataSafety: boolean) {
  const permissions = ['CAN_VIEW_NON_FINANCIAL_DATA'];
  if (manifest.details || manifest.listings) permissions.push('CAN_MANAGE_PUBLIC_LISTING');
  if (manifest.testing) permissions.push('CAN_MANAGE_TRACK_USERS');
  if (manifest.release)
    permissions.push(
      production(manifest.release.track) ? 'CAN_MANAGE_PUBLIC_APKS' : 'CAN_MANAGE_TRACK_APKS',
    );
  if (includeDataSafety) permissions.push('CAN_MANAGE_APP_CONTENT');
  return permissions.sort();
}

const services = ['androidpublisher.googleapis.com', 'iam.googleapis.com'];
const serviceUsage = 'https://serviceusage.googleapis.com/v1';
const iam = 'https://iam.googleapis.com/v1';
type Operation = { done?: boolean; name?: string; error?: unknown };
type ServiceAccount = { email?: string; disabled?: boolean };
type Grant = { name: string; packageName: string; appLevelPermissions?: string[] };
type User = { email: string; accessState?: string; partial?: boolean; grants?: Grant[] };

async function enable(client: PlayClient, number: string, service: string) {
  const url = `${serviceUsage}/projects/${number}/services/${service}`;
  const current = await client.json<{ state: string }>('GET', url);
  if (current.state === 'ENABLED') return false;
  if (current.state !== 'DISABLED')
    conflict('SERVICE_STATE', 'Unexpected Cloud API state.', undefined, { service });
  let operation = await client
    .json<Operation>('POST', url + ':enable', {})
    .catch((e) => uncertain(e, 'Cloud API enablement'));
  for (let attempt = 0; !operation.done; attempt++) {
    if (
      !operation.name ||
      !/^operations\/[a-zA-Z0-9][a-zA-Z0-9_.:~-]*$/.test(operation.name) ||
      attempt >= 45
    ) {
      throw new CliError(
        'OUTCOME_UNKNOWN',
        'Could not confirm Cloud API activation.',
        EXIT.uncertain,
        'Check the Cloud project and service state before retrying.',
        { service },
      );
    }
    await sleep(2000);
    operation = await client.json<Operation>('GET', serviceUsage + '/' + operation.name);
  }
  if (operation.error)
    throw new CliError(
      'CLOUD_SERVICE',
      'Cloud API activation failed.',
      EXIT.api,
      'Check Service Usage permissions and the project’s API restrictions.',
      { service },
    );
  return true;
}

async function provision(
  client: PlayClient,
  email: string,
  projectId: string,
  accountId: string,
  changes: string[],
) {
  const project = await client.json<{ projectId: string; projectNumber: string }>(
    'GET',
    'https://cloudresourcemanager.googleapis.com/v1/projects/' + projectId,
  );
  if (project.projectId !== projectId || !/^\d+$/.test(project.projectNumber))
    conflict('PROJECT_MISMATCH', 'Could not verify the intended Cloud project.');
  for (const service of services) {
    if (await enable(client, project.projectNumber, service)) changes.push('enabled ' + service);
  }
  const url = `${iam}/projects/${projectId}/serviceAccounts`;
  let account: ServiceAccount;
  try {
    account = await client.json<ServiceAccount>('GET', url + '/' + segment(email));
  } catch (e) {
    if (!(e instanceof CliError && e.code === 'NOT_FOUND')) throw e;
    account = await client
      .json<ServiceAccount>('POST', url, {
        accountId,
        serviceAccount: { displayName: 'Google Play publisher' },
      })
      .catch((err) => uncertain(err, 'service account creation'));
    changes.push('created service account');
  }
  if (account.email !== email || account.disabled)
    conflict('ACCOUNT_MISMATCH', 'Missing, disabled or unexpected service account.');
}

// List access is only used in setup. Never return other users, financial
// permissions, or developer-wide account data in the output.
async function findUser(client: PlayClient, usersPath: string, email: string) {
  let pageToken: string | undefined;
  const seen = new Set<string>();
  do {
    const page: { users?: User[]; nextPageToken?: string } = await client.json(
      'GET',
      usersPath,
      undefined,
      pageToken ? { pageToken } : {},
    );
    const user = page.users?.find((u) => u.email?.toLowerCase() === email);
    if (user) return user;
    pageToken = page.nextPageToken;
    if (pageToken) {
      if (seen.has(pageToken)) conflict('INVALID_PAGE', 'Repeated Play user list pagination token.');
      seen.add(pageToken);
    }
  } while (pageToken);
}

type Options = {
  developerId: string;
  email: string;
  cloud?: boolean;
  dataSafety?: boolean;
  dryRun?: boolean;
  confirm?: string;
  expect?: string;
  allowProduction?: boolean;
};

export async function setup(play: PlayClient, manifest: Manifest, opts: Options, cloud?: PlayClient) {
  const { email, developerId } = opts;
  check(/^\d{1,25}$/.test(developerId), 'Use the numeric Google Play developer ID.', 'developer-id');
  const parts =
    /^([a-z][a-z0-9-]{4,28}[a-z0-9])@([a-z][a-z0-9-]{4,28}[a-z0-9])\.iam\.gserviceaccount\.com$/.exec(
      email,
    );
  check(parts, 'Use a user-managed Google service account email.', 'service-account');
  const { packageName } = manifest;
  const permissions = requiredPermissions(manifest, !!opts.dataSafety);
  const target = {
    packageName,
    developerId,
    email,
    permissions,
    cloud: opts.cloud ? { projectId: parts[2]!, services } : undefined,
  };
  const planId = digest({ operation: 'setup', ...target });
  const needsProduction = permissions.includes('CAN_MANAGE_PUBLIC_APKS');
  const changes: string[] = [];
  pin(planId, opts.expect);
  if (opts.dryRun)
    return {
      ...target,
      planId,
      state: 'previewed',
      requires: [
        '--confirm ' + packageName,
        '--expect ' + planId,
        ...(needsProduction ? ['--allow-production'] : []),
      ],
      warnings: [
        'Administrative operation outside edits. May invite this service account and extend its permissions. No keys or Cloud IAM grants are created.',
      ],
    };
  confirmPackage(packageName, opts.confirm);
  check(opts.expect, 'Review setup --dry-run first, then provide its planId via --expect.');
  if (needsProduction && !opts.allowProduction)
    conflict('PRODUCTION_GUARD', 'Granting production access requires --allow-production.');
  try {
    if (opts.cloud) await provision(cloud ?? PlayClient.cloud(), email, parts[2]!, parts[1]!, changes);
    const users = 'developers/' + developerId + '/users';
    const path = '/androidpublisher/v3/' + users;
    let user = await findUser(play, path, email);
    const name = users + '/' + email;
    if (!user) {
      user = await play
        .json<User>('POST', path, { name, email })
        .catch((e) => uncertain(e, 'Play service account invitation'));
      changes.push('invited service account');
    }
    if (
      user.email !== email ||
      user.partial ||
      !['ACCESS_GRANTED', 'INVITED'].includes(user.accessState ?? '')
    )
      conflict(
        'ACCOUNT_REVIEW_REQUIRED',
        'This Play user has an unconfirmed or expired invitation or access, is partially visible or does not match.',
        'Review the service account in Play Console before making permission changes.',
      );
    const existing = user.grants?.find((g) => g.packageName === packageName);
    const grantName = name + '/grants/' + packageName;
    if (existing && existing.name !== grantName)
      conflict('GRANT_MISMATCH', 'Unexpected package grant ID. Verify the app in Play Console.');
    const current = existing?.appLevelPermissions ?? [];
    const missing = permissions.filter((p) => !current.includes(p));
    if (missing.length && !current.includes('CAN_MANAGE_PERMISSIONS')) {
      const appLevelPermissions = [...new Set([...current, ...permissions])].sort();
      const grantPath = path + '/' + segment(email) + '/grants';
      const result = await play
        .json<Grant>(
          existing ? 'PATCH' : 'POST',
          existing ? grantPath + '/' + segment(packageName) : grantPath,
          { name: grantName, packageName, appLevelPermissions },
          existing ? { updateMask: 'appLevelPermissions' } : {},
        )
        .catch((e) => uncertain(e, 'app permission update'));
      if (
        result?.packageName !== packageName ||
        !appLevelPermissions.every((p) => result.appLevelPermissions?.includes(p))
      ) {
        throw new CliError(
          'OUTCOME_UNKNOWN',
          'Play did not confirm the intended app grant.',
          EXIT.uncertain,
          'Verify access in Play Console before retrying.',
        );
      }
      changes.push(...missing.map((p) => 'granted ' + p));
    }
    return {
      ...target,
      planId,
      changes,
      state: changes.length ? 'configured' : 'unchanged',
      accessState: user.accessState,
      next: 'Use the publisher identity for normal commands. Verify propagation with doctor --online --manifest before publishing.',
    };
  } catch (e) {
    const error = asError(e);
    error.details = { ...error.details, completedSteps: changes };
    throw error;
  }
}
