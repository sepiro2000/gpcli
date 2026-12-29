import { test } from 'node:test';
import assert from 'node:assert/strict';
import { setup, requiredPermissions } from '../dist/setup.js';
import { CliError } from '../dist/errors.js';
import { app, base, cli } from './helpers.mjs';
import { verifyRequest } from './contract.mjs';

const opts = {
  developerId: '1234567890123456789',
  email: 'gpcli-agent@my-project.iam.gserviceaccount.com',
};
const manifest = {
  ...base,
  listings: { 'ko-KR': { title: '산책' } },
  release: { track: 'internal', status: 'draft', versionCodes: ['5'] },
};
const userPath = '/androidpublisher/v3/developers/' + opts.developerId + '/users';
const grantName = 'developers/' + opts.developerId + '/users/' + opts.email + '/grants/' + app;

test('dry-run computes narrowly scoped permissions and pins the exact app, email and services', async () => {
  const play = { json: () => assert.fail('no remote access in dry run') };
  const preview = await setup(play, manifest, { ...opts, dryRun: true });
  assert.deepEqual(preview.permissions, [
    'CAN_MANAGE_PUBLIC_LISTING',
    'CAN_MANAGE_TRACK_APKS',
    'CAN_VIEW_NON_FINANCIAL_DATA',
  ]);
  assert.ok(!preview.cloud);
  const args = [
    'setup',
    '-m',
    '-',
    '--developer-id',
    opts.developerId,
    '--service-account',
    opts.email,
    '--dry-run',
  ];
  assert.equal((await cli(args, { stdin: JSON.stringify(manifest) })).planId, preview.planId);
  const confirm = { ...opts, expect: preview.planId, confirm: app };
  for (const key of [
    { cloud: true },
    { dataSafety: true },
    { email: 'another-sa@my-project.iam.gserviceaccount.com' },
  ]) {
    await assert.rejects(setup(play, manifest, { ...confirm, ...key }), { code: 'PLAN_CHANGED' });
  }
  await assert.rejects(setup(play, manifest, opts), { code: 'CONFIRM_PACKAGE' });
  await assert.rejects(setup(play, manifest, { ...opts, confirm: app }), /--expect/);
  await assert.rejects(
    setup(play, manifest, { ...opts, email: 'not-a-service-account@example.org', dryRun: true }),
    /service account/,
  );
  const production = { ...manifest, release: { ...manifest.release, track: 'wear:production' } };
  const plan = await setup(play, production, { ...opts, dryRun: true });
  assert.ok(plan.permissions.includes('CAN_MANAGE_PUBLIC_APKS'));
  await assert.rejects(setup(play, production, { ...confirm, expect: plan.planId }), {
    code: 'PRODUCTION_GUARD',
  });
  const roles = requiredPermissions(
    { ...manifest, testing: { beta: { googleGroups: ['hello@example.org'] } } },
    true,
  );
  assert.ok(roles.includes('CAN_MANAGE_TRACK_USERS'));
  assert.ok(roles.includes('CAN_MANAGE_APP_CONTENT'));
  assert.ok(!roles.includes('CAN_MANAGE_PERMISSIONS'));
});

test('optional Cloud setup enables only missing APIs, creates one identity and grants the selected app', async () => {
  const calls = [];
  const cloud = {
    async json(method, path, body) {
      calls.push({ method, path, body });
      if (path.includes('cloudresourcemanager'))
        return { projectId: 'my-project', projectNumber: '123' };
      if (path.endsWith('/androidpublisher.googleapis.com')) return { state: 'DISABLED' };
      if (path.endsWith('/iam.googleapis.com')) return { state: 'ENABLED' };
      if (path.endsWith(':enable')) return { done: true };
      if (path.includes('/serviceAccounts/')) throw new CliError('NOT_FOUND', 'missing');
      if (path.endsWith('/serviceAccounts')) return { email: opts.email };
      assert.fail(path);
    },
  };
  const play = {
    async json(method, path, body, query) {
      calls.push({ method, path, body, query });
      verifyRequest({ method, path: decodeURIComponent(path), body, query });
      if (method === 'GET')
        return query.pageToken
          ? { users: [] }
          : { users: [{ email: 'other@example.org' }], nextPageToken: 'next' };
      if (path === userPath) return { ...body, accessState: 'INVITED' };
      if (path.endsWith('/grants')) return body;
      assert.fail(path);
    },
  };
  const plan = await setup(play, manifest, { ...opts, cloud: true, dryRun: true }, cloud);
  const result = await setup(
    play,
    manifest,
    { ...opts, cloud: true, expect: plan.planId, confirm: app },
    cloud,
  );
  assert.equal(result.state, 'configured');
  assert.equal(result.accessState, 'INVITED');
  assert.ok(!JSON.stringify(result).includes('other@example.org'));
  const writes = calls.filter((c) => c.method !== 'GET');
  assert.deepEqual(
    writes.map((c) => c.path),
    [
      'https://serviceusage.googleapis.com/v1/projects/123/services/androidpublisher.googleapis.com:enable',
      'https://iam.googleapis.com/v1/projects/my-project/serviceAccounts',
      userPath,
      userPath + '/' + encodeURIComponent(opts.email) + '/grants',
    ],
  );
  assert.equal(writes[1].body.accountId, 'gpcli-agent');
  assert.equal(writes[2].body.email, opts.email);
  assert.ok(!writes[2].body.developerAccountPermissions);
  assert.deepEqual(writes[3].body, {
    name: grantName,
    packageName: app,
    appLevelPermissions: plan.permissions,
  });
});

test('existing permissions are preserved. Repeated setup is a no-op and partial users are protected', async () => {
  let grant = { name: grantName, packageName: app, appLevelPermissions: ['CAN_REPLY_TO_REVIEWS'] };
  const user = { email: opts.email, grants: [grant], accessState: 'ACCESS_GRANTED' };
  let writes = 0;
  const play = {
    async json(method, path, body, query) {
      verifyRequest({ method, path: decodeURIComponent(path), body, query });
      if (method === 'GET') return { users: [user] };
      writes++;
      assert.equal(method, 'PATCH');
      assert.equal(query.updateMask, 'appLevelPermissions');
      assert.ok(path.endsWith('/grants/' + app));
      assert.ok(body.appLevelPermissions.includes('CAN_REPLY_TO_REVIEWS'));
      grant = body;
      user.grants = [body];
      return body;
    },
  };
  const preview = await setup(play, manifest, { ...opts, dryRun: true });
  const apply = { ...opts, confirm: app, expect: preview.planId };
  assert.equal((await setup(play, manifest, apply)).state, 'configured');
  assert.equal((await setup(play, manifest, apply)).state, 'unchanged');
  user.partial = true;
  await assert.rejects(setup(play, manifest, apply), { code: 'ACCOUNT_REVIEW_REQUIRED' });
  user.partial = false;
  for (const state of ['INVITATION_EXPIRED', 'ACCESS_EXPIRED', 'ACCESS_STATE_UNSPECIFIED', undefined]) {
    user.accessState = state;
    await assert.rejects(setup(play, manifest, apply), { code: 'ACCOUNT_REVIEW_REQUIRED' });
  }
  assert.equal(writes, 1);
});

test('project ID mismatch stops before creating a service account or changing permissions', async () => {
  const play = { json: () => assert.fail('no Play access') };
  const cloud = { json: async () => ({ projectId: 'wrong', projectNumber: '111' }) };
  const plan = await setup(play, manifest, { ...opts, dryRun: true, cloud: true }, cloud);
  await assert.rejects(
    setup(play, manifest, { ...opts, cloud: true, expect: plan.planId, confirm: app }, cloud),
    { code: 'PROJECT_MISMATCH' },
  );
});
