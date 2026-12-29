import { test } from 'node:test';
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { writeFile } from 'node:fs/promises';
import { PlayClient, api } from '../dist/transport.js';
import { uploadFile, chunkSize } from '../dist/upload.js';
import { fingerprint, sha256 } from '../dist/files.js';
import { withEdit } from '../dist/edit.js';
import { csvSummary } from '../dist/direct.js';
import { workspace } from './helpers.mjs';

const path = api + '/com.example.test/edits/987/bundles';
const session = 'https://androidpublisher.googleapis.com/upload' + path + '?upload_id=super-private';
const response = (status, data = {}, headers = {}) =>
  new Response(JSON.stringify(data), { status, headers });
const fake = (fetch, backoff = async () => {}) =>
  new PlayClient(async () => ({ authorization: 'Bearer private' }), undefined, fetch, backoff);
async function largeFile(t) {
  const dir = await workspace(t);
  const data = Buffer.alloc(chunkSize + 65539);
  for (let n = 0; n < data.length; n += 17) data[n] = n % 251;
  await writeFile(join(dir, 'large'), data);
  const info = await fingerprint(dir, 'large', data.length);
  return { dir, info, data };
}
test('resumable upload uses confirmed offsets after timeout, partial writes and ambiguous final reply', async (t) => {
  const { dir, info, data } = await largeFile(t);
  const requests = [];
  const server = [];
  let calls = 0;
  const client = fake(async (url, req) => {
    const headers = req.headers;
    requests.push({
      url: String(url),
      method: req.method,
      range: headers['content-range'],
      size: req.body?.length,
    });
    calls++;
    switch (calls) {
      case 1:
        return response(200, {}, { location: session });
      case 2:
        server.push(req.body.slice(0, 42));
        throw new Error('socket timed out');
      case 3:
        return response(503);
      case 4:
        return response(308, {}, { Range: 'bytes=0-41' });
      case 5:
        server.push(req.body.slice(0, chunkSize - 42));
        return response(308, {}, { Range: '0-' + (chunkSize - 1) });
      case 6:
        server.push(req.body);
        return response(500);
      case 7:
        return response(201, { versionCode: 99, sha256: sha256(Buffer.concat(server)) });
      default:
        throw new Error('unexpected call');
    }
  });
  const result = await uploadFile(client, path, dir, info);
  assert.deepEqual(result, { versionCode: 99, sha256: info.sha256 });
  assert.deepEqual(Buffer.concat(server), data);
  assert.equal(
    requests[0].url,
    'https://androidpublisher.googleapis.com/upload' + path + '?uploadType=resumable',
  );
  assert.equal(requests[0].method, 'POST');
  assert.ok(requests.slice(1).every((x) => x.url === session && x.method === 'PUT'));
  assert.deepEqual(
    requests.slice(1).map((x) => x.range),
    [
      `bytes 0-${chunkSize - 1}/${info.size}`,
      `bytes */${info.size}`,
      `bytes */${info.size}`,
      `bytes 42-${chunkSize + 41}/${info.size}`,
      `bytes ${chunkSize}-${info.size - 1}/${info.size}`,
      `bytes */${info.size}`,
    ],
  );
  assert.equal(requests[2].size, 0);
});

test('resumable transfer rejects an untrusted upload session without leaking credentials', async (t) => {
  const { dir, info } = await largeFile(t);
  for (const location of [
    'http://androidpublisher.googleapis.com/upload' + path,
    'https://example.com/upload' + path,
    'https://androidpublisher.googleapis.com.example.org/upload' + path,
    'https://iam.googleapis.com/v1/secret',
    'https://a:b@www.googleapis.com/upload' + path,
  ]) {
    let calls = 0;
    const client = fake(async () => {
      calls++;
      return response(200, {}, { location });
    });
    await assert.rejects(uploadFile(client, path, dir, info), { code: 'UNTRUSTED_ENDPOINT' });
    assert.equal(calls, 1);
  }
});

test('unexpected Range, stalled upload, changed file and failed final chunk never report success', async (t) => {
  const { dir, info, data } = await largeFile(t);
  for (const [range, code] of [
    ['bytes=2-8', 'INVALID_RESPONSE'],
    ['bytes=0-99999999', 'INVALID_RESPONSE'],
    [null, 'UPLOAD_STALLED'],
  ]) {
    let count = 0;
    const client = fake(async () => {
      if (++count === 1) return response(200, {}, { location: session });
      return response(308, {}, range ? { Range: range } : {});
    });
    await assert.rejects(uploadFile(client, path, dir, info), { code });
    assert.ok(count <= 6);
  }
  data[chunkSize + 1] = 42;
  await writeFile(join(dir, 'large'), data);
  let calls = 0;
  const client = fake(async () =>
    ++calls === 1
      ? response(200, {}, { location: session })
      : response(308, {}, { range: 'bytes=0-' + (chunkSize - 1) }),
  );
  await assert.rejects(uploadFile(client, path, dir, info), { code: 'HASH_MISMATCH' });
  assert.equal(calls, 2);
});

test('only reads retry automatically and API errors redact sensitive values', async () => {
  let calls = 0;
  const client = fake(async () => (++calls < 4 ? response(503) : response(200, { id: '1' })));
  assert.deepEqual(await client.json('GET', path), { id: '1' });
  assert.equal(calls, 4);
  calls = 0;
  await assert.rejects(client.json('POST', path), { code: 'SERVICE_UNAVAILABLE' });
  assert.equal(calls, 1);
  const denied = fake(async () =>
    response(401, {
      error: { message: 'Bearer private upload_id=hidden access_token=hidden ya29.verySecret' },
    }),
  );
  await assert.rejects(denied.json('POST', path), (e) => {
    assert.equal(e.code, 'ACCESS_DENIED');
    assert.doesNotMatch(JSON.stringify(e), /private|hidden|verySecret/);
    return true;
  });
});

test('a concurrent edit is blocked and cleanup still runs on failure', async () => {
  const packageName = 'dev.gpcli.lock' + process.pid;
  const calls = [];
  const client = fake(async (url, init) => {
    calls.push(init.method);
    return init.method === 'POST' ? response(200, { id: '123' }) : response(404);
  });
  await assert.rejects(
    withEdit(client, packageName, async () => {
      await assert.rejects(
        withEdit(client, packageName, async () => {}),
        { code: 'EDIT_BUSY' },
      );
      throw new Error('test error');
    }),
    { code: 'INTERNAL' },
  );
  assert.deepEqual(calls, ['POST', 'DELETE']);
  await withEdit(client, packageName, async () => {});
  assert.deepEqual(calls, ['POST', 'DELETE', 'POST', 'DELETE']);
});

test('failed validation and failed cleanup preserve the original error', async () => {
  const client = fake(async (url, init) => {
    if (init.method === 'DELETE') return response(403);
    if (url.pathname.endsWith(':validate')) return response(400, { error: { message: 'rejected' } });
    return response(200, { id: '456' });
  });
  const pkg = 'dev.gpcli.cleanup' + process.pid;
  await assert.rejects(
    withEdit(client, pkg, (e) => e.validate()),
    (error) => {
      assert.equal(error.code, 'PLAY_REJECTED');
      assert.equal(error.details.cleanup, 'ACCESS_DENIED');
      assert.equal(error.details.editState, 'open');
      return true;
    },
  );
  await assert.rejects(
    withEdit(client, pkg, async () => {}),
    { code: 'CLEANUP_FAILED' },
  );
});

test('CSV checks accept quoted newlines and reject broken declarations before submission', () => {
  const header =
    'Question ID (machine readable),Response ID (machine readable),Response value,Answer requirement,Human-friendly question label\n';
  const yes = 'ID1,,TRUE,REQUIRED,"a, b\nc"\n';
  assert.equal(csvSummary(header + yes).rows, 1);
  for (const invalid of [
    '',
    yes,
    header,
    header + yes + yes,
    header + 'ID1,,yes,REQUIRED,label',
    header + yes + 'ID2,,,REQUIRED,label',
    header + 'ID1,A,TRUE,SINGLE_CHOICE,a\nID1,B,TRUE,SINGLE_CHOICE,b',
    header + 'ID1,A,,REQUIRED,"aaa\n',
  ])
    assert.throws(() => csvSummary(invalid));
});

test('unexpected edit IDs stop before commit or report an uncertain outcome without retry', async () => {
  for (const phase of ['validate', 'commit']) {
    const requests = [];
    const client = fake(async (url, req) => {
      requests.push(req.method + ' ' + url.pathname);
      return response(200, { id: url.pathname.endsWith(':' + phase) ? 'different' : '234' });
    });
    const pkg = 'dev.gpcli.inconsistent' + process.pid;
    await assert.rejects(
      withEdit(client, pkg, async (edit) => {
        await edit.validate();
        await edit.commit('submit');
      }),
      { code: phase === 'validate' ? 'INVALID_RESPONSE' : 'OUTCOME_UNKNOWN' },
    );
    assert.equal(requests.length, 3);
    assert.equal(requests.at(-1).startsWith('DELETE'), phase === 'validate');
    assert.equal(requests.at(-1).endsWith(':commit'), phase === 'commit');
  }
});
