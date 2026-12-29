import { test } from 'node:test';
import { once } from 'node:events';
import { createServer } from 'node:http';
import assert from 'node:assert/strict';
import { verifyRequest } from '../contract.mjs';
import { cli, app, base } from '../helpers.mjs';

test('Cloud provisioning and Play setup isolate credentials and perform one additive grant', async (t) => {
  const email = 'gpcli-agent@my-project.iam.gserviceaccount.com';
  const dev = '1234567890123456789';
  const users = '/androidpublisher/v3/developers/' + dev + '/users';
  const failures = [],
    writes = [];
  let enabled = false,
    user,
    account;
  const server = createServer(async (req, res) => {
    try {
      const method = req.method,
        host = req.headers['x-test-host'];
      const url = new URL(req.url, 'http://localhost');
      const path = decodeURIComponent(url.pathname);
      const parts = [];
      for await (const bytes of req) parts.push(bytes);
      const body = parts.length ? JSON.parse(Buffer.concat(parts)) : undefined;
      if (method !== 'GET') writes.push(path);
      const send = (data, code = 200) => {
        res.writeHead(code, { 'content-type': 'application/json' });
        res.end(JSON.stringify(data));
      };
      if (host === 'androidpublisher.googleapis.com') {
        assert.equal(req.headers.authorization, 'Bearer mock-bearer-credential');
        const query = Object.fromEntries(url.searchParams);
        verifyRequest({ method, path, body, query });
        if (path === users && method === 'GET') return send(user ? { users: [user] } : {});
        if (path === users && method === 'POST') {
          assert.equal(body.email, email);
          user = { ...body, accessState: 'ACCESS_GRANTED', grants: [] };
          return send(user);
        }
        assert.equal(path, users + '/' + email + '/grants');
        assert.equal(method, 'POST');
        assert.equal(body.packageName, app);
        assert.deepEqual(body.appLevelPermissions, [
          'CAN_MANAGE_PUBLIC_LISTING',
          'CAN_VIEW_NON_FINANCIAL_DATA',
        ]);
        user.grants.push(body);
        return send(body);
      }
      assert.equal(req.headers.authorization, 'Bearer mock-cloud-credential');
      if (host === 'cloudresourcemanager.googleapis.com') {
        assert.equal(path, '/v1/projects/my-project');
        return send({ projectId: 'my-project', projectNumber: '123' });
      }
      if (host === 'serviceusage.googleapis.com') {
        if (path === '/v1/operations/acf.123-xyz') {
          enabled = true;
          return send({ done: true });
        }
        if (path.endsWith(':enable')) {
          assert.equal(path, '/v1/projects/123/services/androidpublisher.googleapis.com:enable');
          return send({ name: 'operations/acf.123-xyz' });
        }
        return send({ state: enabled || path.endsWith('iam.googleapis.com') ? 'ENABLED' : 'DISABLED' });
      }
      assert.equal(host, 'iam.googleapis.com');
      if (method === 'GET') {
        assert.equal(path, '/v1/projects/my-project/serviceAccounts/' + email);
        return account ? send(account) : send({ error: { message: 'missing' } }, 404);
      }
      assert.equal(path, '/v1/projects/my-project/serviceAccounts');
      assert.equal(body.accountId, 'gpcli-agent');
      account = { email };
      return send(account);
    } catch (e) {
      failures.push(e);
      res.writeHead(400);
      res.end();
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => {
    server.close();
    server.closeAllConnections();
    if (failures.length) throw failures[0];
  });
  const opts = {
    api: 'http://127.0.0.1:' + server.address().port,
    env: { GPCLI_CLOUD_ACCESS_TOKEN: 'mock-cloud-credential' },
    stdin: JSON.stringify({ ...base, listings: { 'ko-KR': { title: '산책 노트' } } }),
  };
  const args = [
    'setup',
    '--service-account',
    email,
    '--developer-id',
    dev,
    '--provision-cloud',
    '-m',
    '-',
  ];
  const plan = await cli([...args, '--dry-run'], opts);
  assert.equal(writes.length, 0);
  const apply = [...args, '--confirm', app, '--expect', plan.planId];
  const result = await cli(apply, opts);
  assert.equal(result.state, 'configured');
  assert.equal(result.accessState, 'ACCESS_GRANTED');
  const replay = await cli(apply, opts);
  assert.equal(replay.state, 'unchanged');
  assert.deepEqual(writes, [
    '/v1/projects/123/services/androidpublisher.googleapis.com:enable',
    '/v1/projects/my-project/serviceAccounts',
    users,
    users + '/' + email + '/grants',
  ]);
});
