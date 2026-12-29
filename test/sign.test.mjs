import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createWriteStream } from 'node:fs';
import { readdir, readFile, writeFile } from 'node:fs/promises';
import { execFile } from 'node:child_process';
import { join } from 'node:path';
import { pipeline } from 'node:stream/promises';
import { promisify } from 'node:util';
import { ZipFile } from 'yazl';
import { openPromise } from 'yauzl';
import { app, cli, fixture, workspace } from './helpers.mjs';
import { sha256 } from '../dist/files.js';

async function unsigned(dir, ext) {
  const zip = await openPromise(fixture('test.' + ext), { autoClose: false });
  const path = join(dir, 'unsigned.' + ext);
  const output = new ZipFile();
  const writing = pipeline(output.outputStream, createWriteStream(path));
  try {
    for await (const entry of zip.eachEntry()) {
      if (entry.fileName.startsWith('META-INF/') || entry.fileName.endsWith('/')) continue;
      const stream = await zip.openReadStreamPromise(entry);
      const chunks = [];
      for await (const part of stream) chunks.push(part);
      output.addBuffer(Buffer.concat(chunks), entry.fileName, {
        compress: entry.compressionMethod !== 0,
      });
    }
  } finally {
    output.end();
    zip.close();
  }
  await writing;
  return path;
}
function parameters(input, output) {
  return [
    'sign',
    '--artifact',
    input,
    '--out',
    output,
    '--package',
    app,
    '--keystore',
    'keys for local test.jks',
    '--alias',
    'gpcli',
  ];
}

test('sign checks the input, output, secret and expected digest without invoking a JDK', async (t) => {
  const cwd = await workspace(t);
  const src = await unsigned(cwd, 'aab');
  const cmd = parameters(src, 'new.aab');
  const env = { GPCLI_STORE_PASSWORD: '', JAVA_HOME: join(cwd, 'no-java') };
  await writeFile(join(cwd, 'keys for local test.jks'), 'empty');
  const missing = await cli(cmd, { cwd, code: 2, env });
  assert.match(missing.message, /GPCLI_STORE_PASSWORD/);
  const drift = await cli([...cmd, '--expect', '00'.repeat(32)], { cwd, code: 4, env });
  assert.equal(drift.code, 'HASH_MISMATCH');
  const alreadySigned = await cli(parameters(fixture('test.aab'), 'new.aab'), { cwd, code: 2, env });
  assert.match(alreadySigned.message, /already signed/);
  const tool = await cli(cmd, { cwd, code: 2, env: { ...env, GPCLI_STORE_PASSWORD: 'not-a-password' } });
  assert.equal(tool.code, 'SIGNING_TOOL_MISSING');
  const overwrite = await cli(parameters(src, src), { cwd, code: 4 });
  assert.equal(overwrite.code, 'FILE_EXISTS');
  assert.deepEqual((await readdir(cwd)).sort(), ['keys for local test.jks', 'unsigned.aab']);
});

if (process.env.GPCLI_TEST_SIGNING === '1') {
  test('JDK and Android Build Tools sign and verify real Android archives locally', async (t) => {
    const cwd = await workspace(t);
    const env = { GPCLI_STORE_PASSWORD: 'only a test! $()@#', GPCLI_KEY_PASSWORD: 'other test key %!&' };
    const keytool = process.env.JAVA_HOME ? join(process.env.JAVA_HOME, 'bin', 'keytool') : 'keytool';
    await promisify(execFile)(
      keytool,
      [
        '-genkeypair',
        '-alias',
        'gpcli',
        '-dname',
        'CN=Disposable Key',
        '-keystore',
        'keys for local test.jks',
        '-storetype',
        'JKS',
        '-storepass:env',
        'GPCLI_STORE_PASSWORD',
        '-keypass:env',
        'GPCLI_KEY_PASSWORD',
        '-keyalg',
        'RSA',
        '-validity',
        '2',
      ],
      { cwd, env: { ...process.env, ...env } },
    );
    for (const ext of ['aab', 'apk']) {
      const src = await unsigned(cwd, ext);
      const path = join(cwd, 'signed app.' + ext);
      const hash = sha256(await readFile(src));
      const args = [...parameters(src, path), '--expect', hash];
      const failed = await cli(args, {
        cwd,
        code: 2,
        env: { ...env, GPCLI_STORE_PASSWORD: 'wrong-store-secret' },
      });
      assert.equal(failed.code, 'SIGNING_FAILED');
      assert.doesNotMatch(JSON.stringify(failed), /wrong-store-secret|other test key/);
      await assert.rejects(readFile(path), { code: 'ENOENT' });
      const signed = await cli(args, { cwd, env });
      assert.equal(signed.packageName, app);
      assert.equal(signed.verifiedBy, ext === 'aab' ? 'jarsigner' : 'apksigner');
      assert.equal(signed.sourceSha256, hash);
      assert.equal(signed.sha256, sha256(await readFile(path)));
      assert.equal(sha256(await readFile(src)), hash);
      assert.equal((await cli(args, { cwd, code: 4, env })).code, 'FILE_EXISTS');
      assert.equal(sha256(await readFile(path)), signed.sha256);
      assert.ok(!(await readdir(cwd)).some((p) => p.startsWith('.gpcli-sign-') || p.endsWith('.idsig')));
    }
  });
}
