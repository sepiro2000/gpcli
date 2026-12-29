import { test } from 'node:test';
import assert from 'node:assert/strict';
import { generateKeyPairSync } from 'node:crypto';
import { join } from 'node:path';
import { gaxios } from 'google-auth-library';
import { api, PlayClient, scope } from '../dist/transport.js';
import { app, workspace, json } from './helpers.mjs';

test('Google ADC loads an ephemeral service account, exchanges a scoped JWT and reuses its token', async (t) => {
  const before = { ...process.env };
  t.after(() => {
    for (const key of [
      'GPCLI_ACCESS_TOKEN',
      'GOOGLE_APPLICATION_CREDENTIALS',
      'GPCLI_CLOUD_ACCESS_TOKEN',
    ]) {
      if (before[key] === undefined) delete process.env[key];
      else process.env[key] = before[key];
    }
  });
  delete process.env.GPCLI_ACCESS_TOKEN;
  delete process.env.GPCLI_CLOUD_ACCESS_TOKEN;
  const dir = await workspace(t);
  const path = join(dir, 'adc.json');
  const { privateKey } = generateKeyPairSync('rsa', { modulusLength: 2048 });
  const client_email = 'gpcli-test@my-project.iam.gserviceaccount.com';
  await json(path, {
    type: 'service_account',
    client_email,
    project_id: 'my-project',
    private_key: privateKey.export({ type: 'pkcs8', format: 'pem' }),
  });
  process.env.GOOGLE_APPLICATION_CREDENTIALS = path;
  const calls = [];
  t.mock.method(gaxios.Gaxios.prototype, 'request', async (req) => {
    const claims = JSON.parse(Buffer.from(req.data.get('assertion').split('.')[1], 'base64url'));
    calls.push({ url: String(req.url), scope: claims.scope, issuer: claims.iss });
    return { data: { access_token: 'ephemeral-oauth-token', token_type: 'Bearer', expires_in: 3600 } };
  });
  const headers = [];
  const play = new PlayClient(undefined, undefined, async (_, init) => {
    headers.push(init.headers.authorization);
    return new Response('{}');
  });
  await play.checkAuth();
  await play.json('GET', api + '/' + app + '/tracks/internal/releases');
  await PlayClient.cloud().checkAuth();
  assert.deepEqual(headers, ['Bearer ephemeral-oauth-token']);
  assert.deepEqual(
    calls.map((c) => c.scope),
    [scope, 'https://www.googleapis.com/auth/cloud-platform'],
  );
  assert.ok(
    calls.every((c) => new URL(c.url).hostname === 'oauth2.googleapis.com' && c.issuer === client_email),
  );
});

test('cloud control and publisher hosts are isolated', async () => {
  const play = new PlayClient(async () => {
    throw new Error('should reject before credentials');
  });
  await assert.rejects(play.json('GET', 'https://iam.googleapis.com/v1/projects/unknown'), {
    code: 'UNTRUSTED_ENDPOINT',
  });
  await assert.rejects(PlayClient.cloud().json('GET', api + '/' + app + '/edits'), {
    code: 'UNTRUSTED_ENDPOINT',
  });
});
